"""Offline Sherpa-ONNX Keyword Spotting (KWS) worker. JSON lines on stdin/stdout."""
import argparse
import base64
import glob
import json
import math
import os
import re
import sys
import tempfile

protocol_output = None


def isolate_protocol_output():
    """Reserve original stdout for JSON; route Python/native library logs to stderr."""
    global protocol_output
    sys.stdout.flush()
    protocol_output = os.fdopen(os.dup(sys.stdout.fileno()), 'w', encoding='utf-8', buffering=1)
    os.dup2(sys.stderr.fileno(), sys.stdout.fileno())


def finite_json(value):
    if isinstance(value, float) and not math.isfinite(value):
        return None
    if isinstance(value, dict):
        return {key: finite_json(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [finite_json(item) for item in value]
    return value


def send(value):
    print(
        json.dumps(finite_json(value), ensure_ascii=False, allow_nan=False),
        file=protocol_output if protocol_output is not None else sys.stdout,
        flush=True,
    )


def normalize_keyword(raw, lang='en'):
    """Return (display_label, normalized_phrase) for the target KWS model language."""
    label = re.sub(r'[/\r\n:@#]+', ' ', str(raw or '')).strip()
    if not label:
        return '', ''
    mode = str(lang or 'en').strip().lower()
    if mode == 'ko':
        cleaned = re.sub(r'[^가-힣A-Za-z0-9\s]+', ' ', label)
        cleaned = re.sub(r'\s+', ' ', cleaned).strip()
        if not cleaned or not re.search(r'[가-힣]', cleaned):
            return '', ''
        return label, cleaned
    if mode == 'zh-en':
        cleaned = re.sub(r"[^\u4e00-\u9fffA-Za-z'\s]+", ' ', label)
        cleaned = re.sub(r'\s+', ' ', cleaned).strip()
        if not cleaned:
            return '', ''
        return label, cleaned
    # Default: English GigaSpeech BPE model.
    cleaned = re.sub(r"[^A-Za-z'\s]+", ' ', label)
    cleaned = re.sub(r'\s+', ' ', cleaned).strip().upper()
    if not cleaned:
        return '', ''
    return label, cleaned


def normalize_english_keyword(raw):
    return normalize_keyword(raw, 'en')


def build_bpe_keywords_string(raw_keywords, tokenize_fn, score=1.5, threshold=0.25, lang='en'):
    """Convert raw keyword list into sherpa-onnx create_stream(keywords) string."""
    labels = []
    phrases = []
    seen = set()
    for item in raw_keywords or []:
        label, phrase = normalize_keyword(item, lang)
        if not phrase:
            continue
        dedup_key = phrase.lower()
        if dedup_key in seen:
            continue
        seen.add(dedup_key)
        labels.append(label)
        phrases.append(phrase)
    if not phrases:
        return '', []
    tokenized = tokenize_fn(phrases)
    entries = []
    accepted = []
    boost_part = f':{float(score):.2f}'
    threshold_part = f'#{float(threshold):.2f}'
    for label, tokens in zip(labels, tokenized):
        token_list = [str(tok).strip() for tok in (tokens or []) if str(tok).strip()]
        if not token_list:
            continue
        safe_label = label.replace(' ', '_')
        entries.append(f"{' '.join(token_list)} {boost_part} {threshold_part} @{safe_label}")
        accepted.append(label)
    return '/'.join(entries), accepted


def decode_pcm16(audio_b64):
    import numpy as np
    raw = base64.b64decode(audio_b64, validate=True)
    if not raw or len(raw) % 2 != 0:
        raise ValueError('PCM audio must be non-empty 16 kHz mono PCM16')
    return np.frombuffer(raw, dtype='<i2').astype(np.float32) / 32768.0


def resolve_model_files(model_dir):
    def pick_glob(*patterns):
        for pat in patterns:
            matches = sorted(glob.glob(os.path.join(model_dir, pat)))
            for path in matches:
                if os.path.isfile(path):
                    return path
        raise FileNotFoundError(f'Missing KWS model file in {model_dir}: {patterns[0]}')

    def pick_optional(name):
        path = os.path.join(model_dir, name)
        return path if os.path.isfile(path) else ''

    return {
        'encoder': pick_glob('encoder*.int8.onnx', 'encoder*.onnx'),
        'decoder': pick_glob('decoder*.onnx', 'decoder*.int8.onnx'),
        'joiner': pick_glob('joiner*.int8.onnx', 'joiner*.onnx'),
        'tokens': pick_glob('tokens.txt'),
        'bpe_model': pick_optional('bpe.model'),
        'en_phone': pick_optional('en.phone'),
    }


def load_en_phone_lexicon(path):
    lex = {}
    if not path or not os.path.isfile(path):
        return lex
    with open(path, 'r', encoding='utf-8') as f:
        for line in f:
            parts = line.strip().split()
            if len(parts) >= 2:
                lex.setdefault(parts[0].upper(), parts[1:])
    return lex


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--model', required=True)
    parser.add_argument('--lang', choices=['en', 'ko', 'zh-en'], default='en')
    args = parser.parse_args()

    import sherpa_onnx

    files = resolve_model_files(args.model)
    sp = None
    if files['bpe_model']:
        import sentencepiece as spm
        sp = spm.SentencePieceProcessor()
        sp.load(files['bpe_model'])

    valid_tokens = set()
    with open(files['tokens'], 'r', encoding='utf-8') as tf:
        for line in tf:
            parts = line.strip().split()
            if parts:
                valid_tokens.add(parts[0])
    en_lex = load_en_phone_lexicon(files['en_phone'])

    default_kw_file = os.path.join(args.model, '.empty_keywords.txt')
    if not os.path.isfile(default_kw_file):
        try:
            with open(default_kw_file, 'w', encoding='utf-8') as f:
                f.write('')
        except OSError:
            fd, default_kw_file = tempfile.mkstemp(prefix='dkst_kws_', suffix='.txt')
            os.close(fd)

    kws = sherpa_onnx.KeywordSpotter(
        tokens=files['tokens'],
        encoder=files['encoder'],
        decoder=files['decoder'],
        joiner=files['joiner'],
        num_threads=min(2, os.cpu_count() or 1),
        provider='cpu',
        keywords_file=default_kw_file,
        keywords_score=1.5,
        keywords_threshold=0.25,
    )

    def tokenize_phrases(phrases):
        if sp is not None and args.lang in ('en', 'ko'):
            out = []
            for phrase in phrases:
                pieces = [p for p in sp.encode_as_pieces(phrase) if p in valid_tokens]
                out.append(pieces)
            return out
        # Chinese + English phoneme/pinyin model (zh-en-3M)
        out = []
        for phrase in phrases:
            tokens = []
            for part in re.findall(r"[\u4e00-\u9fff]+|[A-Za-z']+", phrase):
                if re.match(r'^[\u4e00-\u9fff]+$', part):
                    res = sherpa_onnx.text2token(
                        texts=[part],
                        tokens=files['tokens'],
                        tokens_type='ppinyin',
                    )
                    if res and res[0]:
                        tokens.extend([t for t in res[0] if t in valid_tokens])
                else:
                    phones = en_lex.get(part.upper(), [])
                    tokens.extend([t for t in phones if t in valid_tokens])
            out.append(tokens)
        return out

    sessions = {}
    send({'ready': True, 'lang': args.lang})

    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            request = json.loads(line)
            op = str(request.get('op') or '').strip().lower()
            session_id = str(request.get('sessionId') or '').strip()

            if op == 'open':
                if not session_id:
                    send({'ok': False, 'error': 'sessionId is required'})
                    continue
                score = float(request.get('score') or 1.5)
                threshold = float(request.get('threshold') or 0.25)
                kw_string, accepted = build_bpe_keywords_string(
                    request.get('keywords') or [],
                    tokenize_phrases,
                    score=score,
                    threshold=threshold,
                    lang=args.lang,
                )
                if not kw_string:
                    hint = '한글 호출어(예: 이디스)' if args.lang == 'ko' else (
                        '중국어 또는 영문 호출어' if args.lang == 'zh-en' else '영문 호출어(예: Hey Jarvis)'
                    )
                    send({'ok': False, 'error': f'KWS({args.lang})에는 {hint}가 필요합니다'})
                    continue
                stream = kws.create_stream(keywords=kw_string)
                label_map = {label.replace(' ', '_'): label for label in accepted}
                sessions[session_id] = {'stream': stream, 'labels': label_map, 'keywords': accepted}
                send({'ok': True, 'keywords': accepted})
                continue

            if op == 'reset':
                entry = sessions.get(session_id)
                if entry is not None:
                    kws.reset_stream(entry['stream'])
                send({'ok': True})
                continue

            if op == 'close':
                sessions.pop(session_id, None)
                send({'ok': True})
                continue

            if op == 'audio':
                entry = sessions.get(session_id)
                if entry is None:
                    send({'ok': False, 'error': 'KWS session not found'})
                    continue
                samples = decode_pcm16(request.get('audio') or '')
                stream = entry['stream']
                stream.accept_waveform(16000, samples)
                detected = ''
                while kws.is_ready(stream):
                    kws.decode_stream(stream)
                    result = str(kws.get_result(stream) or '').strip()
                    if result:
                        detected = entry['labels'].get(result, result.replace('_', ' '))
                        kws.reset_stream(stream)
                        break
                send({'ok': True, 'detected': bool(detected), 'keyword': detected})
                continue

            send({'ok': False, 'error': f'unknown op: {op}'})
        except Exception as exc:
            send({'ok': False, 'error': str(exc)})


if __name__ == '__main__':
    isolate_protocol_output()
    try:
        main()
    except Exception as exc:
        send({'error': str(exc)})
        sys.exit(1)
