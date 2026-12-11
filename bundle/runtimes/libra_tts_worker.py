"""Offline Libra-TTS worker; JSON lines in, base64 float32 PCM JSON lines out."""
import argparse
import base64
import json
import os
import re
import sys

_PROTOCOL_OUT = sys.stdout

VOICES = ('nina', 'sofia', 'aliya', 'maya', 'omar', 'jon', 'bob', 'sam')
STYLES = (
    'warm', 'cheerful', 'excited', 'sad', 'frightened', 'calm',
    'serious', 'wry', 'tender', 'whispering', 'dramatic', 'documentary',
)
PACES = ('slow', 'fast')
LANGUAGES = (
    'ar', 'bn', 'de', 'en', 'es', 'fr', 'hi', 'id',
    'it', 'ja', 'ko', 'pa', 'pt', 'ru', 'ur', 'zh',
)

_EMOJI_RE = re.compile(
    '['
    '\U0001F1E6-\U0001F1FF'
    '\U0001F300-\U0001FAFF'
    '\U00002600-\U000027BF'
    '\U00002300-\U000023FF'
    '\U00002B00-\U00002BFF'
    '\U0000FE0E\U0000FE0F\U0000200D\U000020E3'
    '\U000E0020-\U000E007F'
    ']+',
    flags=re.UNICODE,
)
_LIST_PREFIX_RE = re.compile(r'^\s*(?:#{1,6}\s+|>\s*|[-*+•]\s+|\d+[.)]\s+)')
_TERMINAL_PUNCT_RE = re.compile(r'[.!?。！？,;:…]$')


def sanitize_speech_text(value):
    raw = _EMOJI_RE.sub(' ', str(value or ''))
    lines = []
    for raw_line in re.split(r'\r?\n+', raw):
        line = _LIST_PREFIX_RE.sub('', raw_line).strip()
        line = re.sub(r'\s+', ' ', line).strip()
        if not line:
            continue
        if not _TERMINAL_PUNCT_RE.search(line):
            line += '.'
        lines.append(line)
    return ' '.join(lines).strip()


def isolate_protocol_output():
    """Keep stdout exclusively for JSON protocol lines; redirect stray prints to stderr."""
    global _PROTOCOL_OUT
    proto_fd = os.dup(1)
    os.dup2(2, 1)
    _PROTOCOL_OUT = os.fdopen(proto_fd, 'w', buffering=1, encoding='utf-8')
    sys.stdout = sys.stderr


def send(payload):
    _PROTOCOL_OUT.write(json.dumps(payload, ensure_ascii=False) + '\n')
    _PROTOCOL_OUT.flush()


def normalize_voice(value):
    voice = str(value or '').strip().lower()
    return voice if voice in VOICES else 'nina'


def normalize_style_and_pace(style_value, pace_value):
    style = str(style_value or '').strip().lower()
    if style not in STYLES:
        style = None
    pace = str(pace_value or '').strip().lower()
    if pace not in PACES:
        pace = None
    # Libra-TTS requires a style when pace is specified.
    if pace is not None and style is None:
        style = 'calm'
    return style, pace


def normalize_language(value):
    lang = str(value or '').strip().lower()
    if not lang or lang == 'auto':
        return 'auto'
    base = lang.split('-')[0].split('_')[0]
    return base if base in LANGUAGES else 'auto'


def encode_pcm_float32(samples):
    import numpy as np
    arr = np.asarray(samples, dtype='<f4').reshape(-1)
    if arr.size == 0:
        return '', 0
    return base64.b64encode(arr.tobytes()).decode('ascii'), int(arr.size)


def synthesize_request(tts, request):
    text = sanitize_speech_text(request.get('text'))
    if not text:
        raise ValueError('text is required')
    voice = normalize_voice(request.get('voice'))
    style, pace = normalize_style_and_pace(request.get('style'), request.get('pace'))
    lang = normalize_language(request.get('lang'))
    seed = int(request.get('seed') or 0)
    gap = float(request.get('gap') if request.get('gap') is not None else 0.15)
    if gap < 0.0:
        gap = 0.0
    elif gap > 1.5:
        gap = 1.5

    audio = tts.synthesize(
        text,
        voice=voice,
        lang=lang,
        style=style,
        pace=pace,
        seed=seed,
        gap=gap,
    )
    sample_rate = int(getattr(tts, 'sample_rate', 24000) or 24000)
    pcm_b64, sample_count = encode_pcm_float32(audio)
    duration = float(sample_count) / float(sample_rate) if sample_rate > 0 else 0.0
    return {
        'pcmBase64': pcm_b64,
        'sampleRate': sample_rate,
        'samples': sample_count,
        'duration': duration,
        'voice': voice,
        'style': style or '',
        'pace': pace or 'normal',
        'lang': lang,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--model', required=True)
    parser.add_argument('--backend', default='auto')
    parser.add_argument('--threads', type=int, default=0)
    args = parser.parse_args()

    os.environ.setdefault('HF_HUB_OFFLINE', '1')
    os.environ.setdefault('TRANSFORMERS_OFFLINE', '1')

    from libra_tts import LibraTTS

    threads = args.threads if args.threads and args.threads > 0 else None
    tts = LibraTTS(model=args.model, backend=args.backend, threads=threads)
    send({
        'ready': True,
        'sampleRate': int(getattr(tts, 'sample_rate', 24000) or 24000),
        'backend': str(getattr(tts, 'backend_name', args.backend)),
    })

    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            request = json.loads(line)
            send(synthesize_request(tts, request))
        except Exception as exc:
            send({'error': str(exc)})


if __name__ == '__main__':
    isolate_protocol_output()
    try:
        main()
    except Exception as exc:
        send({'error': str(exc)})
        sys.exit(1)
