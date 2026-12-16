"""Offline Gradium Phonon 40M worker (ptts Rust/Python runtime); JSON lines in, base64 float32 PCM out."""
import argparse
import base64
import json
import os
import re
import sys

_PROTOCOL_OUT = sys.stdout

SUPPORTED_LANGS = ('ko', 'en', 'ja')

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

_KO_NATIVE_TENS = (
    '', '열', '스물', '서른', '마흔', '쉰', '예순', '일흔', '여든', '아흔',
)
_KO_NATIVE_ONES_MODIFIER = (
    '', '한', '두', '세', '네', '다섯', '여섯', '일곱', '여덟', '아홉',
)
_KO_SINO_DIGITS = (
    '', '일', '이', '삼', '사', '오', '육', '칠', '팔', '구',
)
_KO_TIME_RE = re.compile(
    r'(?<![0-9:])([0-1]?[0-9]|2[0-3]):([0-5][0-9])(?::([0-5][0-9]))?(?![0-9:])'
)
_KO_COUNTER_RE = re.compile(
    r'(?<![0-9.,])([1-9][0-9]?)\s?('
    r'시간|마리|켤레|송이|자루|가지|군데|조각|그릇|접시|봉지|상자|박스|포기|'
    r'개(?!월|국|년|소|사)|대(?![0-9])|번(?!지|가|호|선)|시(?!대|리즈)|'
    r'명|권|잔|병|벌|장|채|척|살|달|곳|줄|알|통|판|쪽'
    r')'
)
_KO_SILENT_SYMBOL_RE = re.compile(r'(?:[^\w\s.,?!]|_)+', flags=re.UNICODE)
_KO_SPACE_BEFORE_PUNCT_RE = re.compile(r'\s+([.,?!])')


def _korean_native_modifier(n):
    if n < 1 or n > 99:
        return None
    if n == 20:
        return '스무'
    return _KO_NATIVE_TENS[n // 10] + _KO_NATIVE_ONES_MODIFIER[n % 10]


def _korean_sino_number(n):
    if n == 0:
        return '영'
    t, o = n // 10, n % 10
    head = '십' if t == 1 else (_KO_SINO_DIGITS[t] + '십' if t > 1 else '')
    return head + _KO_SINO_DIGITS[o]


def normalize_korean_times(text):
    """Convert H:MM, HH:MM, H:MM:SS time expressions into spoken Korean."""
    raw = str(text or '')
    if not raw:
        return ''

    def _replace(match):
        hour = int(match.group(1))
        minute = int(match.group(2))
        sec_str = match.group(3)
        parts = []
        if hour == 0:
            parts.append('영 시')
        elif hour <= 12:
            parts.append(f'{_korean_native_modifier(hour)} 시')
        else:
            parts.append(f'{_korean_sino_number(hour)} 시')
        if minute > 0:
            parts.append(f'{_korean_sino_number(minute)} 분')
        if sec_str is not None:
            second = int(sec_str)
            if second > 0:
                parts.append(f'{_korean_sino_number(second)} 초')
        return ' '.join(parts)

    return _KO_TIME_RE.sub(_replace, raw)


def normalize_korean_counters(text):
    """Convert Korean native-counter expressions (1~99, 1~12 for 시) into Hangul determiner form."""
    raw = str(text or '')
    if not raw:
        return ''

    def _replace(match):
        num = int(match.group(1))
        unit = match.group(2)
        if unit == '시' and num > 12:
            return match.group(0)
        word = _korean_native_modifier(num)
        if not word:
            return match.group(0)
        return f'{word} {unit}'

    return _KO_COUNTER_RE.sub(_replace, raw)


def preprocess_korean_text(text):
    """Run Korean time, counter, special-character silencing, and whitespace normalization in order."""
    raw = str(text or '')
    if not raw:
        return ''
    # 1. Korean time conversion (before ':' is silenced)
    out = normalize_korean_times(raw)
    # 2. Korean native counter conversion (after time conversion)
    out = normalize_korean_counters(out)
    # 3. Silence undefined special characters
    out = _KO_SILENT_SYMBOL_RE.sub(' ', out)
    # 4. Normalize whitespace and punctuation spacing
    out = re.sub(r'\s+', ' ', out).strip()
    out = _KO_SPACE_BEFORE_PUNCT_RE.sub(r'\1', out)
    return out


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


def normalize_language(value):
    lang = str(value or '').strip().lower()
    if '-' in lang:
        lang = lang.split('-', 1)[0]
    if '_' in lang:
        lang = lang.split('_', 1)[0]
    return lang if lang in SUPPORTED_LANGS else 'en'


def speed_to_duration_delta(speed_value):
    """Map UI speed (0.7 slow .. 1.0 normal .. 2.0 fast) to Phonon duration_delta (-0.6 .. +0.6).

    In Phonon, negative duration_delta speaks faster and positive speaks slower.
    """
    try:
        speed = float(speed_value)
    except (TypeError, ValueError):
        return 0.0
    if speed <= 0:
        return 0.0
    speed = max(0.7, min(2.0, speed))
    if abs(speed - 1.0) < 0.02:
        return 0.0
    if speed > 1.0:
        # 1.0 -> 0.0, 2.0 -> -0.6
        return round(-0.6 * (speed - 1.0), 3)
    # 0.7 -> +0.5, 1.0 -> 0.0
    return round(0.5 * (1.0 - speed) / 0.3, 3)


def sanitize_speech_text(value, lang=None):
    raw = _EMOJI_RE.sub(' ', str(value or ''))
    is_ko = bool(lang and normalize_language(lang) == 'ko')
    lines = []
    for raw_line in re.split(r'\r?\n+', raw):
        line = _LIST_PREFIX_RE.sub('', raw_line).strip()
        if is_ko:
            line = preprocess_korean_text(line)
        else:
            line = re.sub(r'\s+', ' ', line).strip()
        if not line:
            continue
        if not _TERMINAL_PUNCT_RE.search(line):
            line += '.'
        lines.append(line)
    return ' '.join(lines).strip()


def encode_pcm_float32(samples):
    import numpy as np
    arr = np.asarray(samples, dtype='<f4').reshape(-1)
    if arr.size == 0:
        return '', 0
    return base64.b64encode(arr.tobytes()).decode('ascii'), int(arr.size)


def synthesize_request(get_engine, request):
    lang = normalize_language(request.get('lang'))
    text = sanitize_speech_text(request.get('text'), lang=lang)
    if not text:
        raise ValueError('text is required')
    model_dir = str(request.get('modelDir') or '').strip()
    if not model_dir:
        raise ValueError('modelDir is required')

    tts = get_engine(lang, model_dir)
    voice = str(request.get('voice') or 'default').strip() or 'default'
    delta = speed_to_duration_delta(request.get('speed', 1.0))

    def run_synth(engine, voice_arg):
        kwargs = {'voice': voice_arg}
        if delta != 0.0:
            kwargs['conditions'] = {'duration_delta': delta}
        try:
            return engine.synth(text, **kwargs)
        except TypeError:
            # Fallback if a checkpoint does not accept conditions on synth().
            kwargs.pop('conditions', None)
            return engine.synth(text, **kwargs)

    try:
        audio = run_synth(tts, voice)
    except Exception:
        # Voices catalog may have been updated on disk after worker startup; reload engine once.
        tts = get_engine(lang, model_dir, force_reload=True)
        audio = run_synth(tts, voice)

    sample_rate = int(getattr(tts, 'sample_rate', 24000) or 24000)
    pcm_b64, sample_count = encode_pcm_float32(audio)
    duration = float(sample_count) / float(sample_rate) if sample_rate > 0 else 0.0
    return {
        'pcmBase64': pcm_b64,
        'sampleRate': sample_rate,
        'samples': sample_count,
        'duration': duration,
        'voice': voice,
        'lang': lang,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--voices-dir', default='')
    parser.add_argument('--threads', type=int, default=4)
    args = parser.parse_args()

    os.environ.setdefault('HF_HUB_OFFLINE', '1')

    import ptts

    if args.threads and args.threads > 0 and hasattr(ptts, 'set_num_threads'):
        ptts.set_num_threads(args.threads)

    engines = {}

    def get_engine(lang, model_dir, force_reload=False):
        key = (lang, model_dir)
        if not force_reload:
            engine = engines.get(key)
            if engine is not None:
                return engine
        kwargs = {'lang': lang}
        if args.voices_dir and os.path.isdir(args.voices_dir):
            kwargs['voice_catalog'] = args.voices_dir
        engine = ptts.TTS(model_dir, **kwargs)
        engines[key] = engine
        return engine

    send({'ready': True, 'sampleRate': 24000, 'backend': 'cpu'})

    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            request = json.loads(line)
            send(synthesize_request(get_engine, request))
        except Exception as exc:
            send({'error': str(exc)})


if __name__ == '__main__':
    isolate_protocol_output()
    try:
        main()
    except Exception as exc:
        send({'error': str(exc)})
        sys.exit(1)
