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


def encode_pcm_float32(samples):
    import numpy as np
    arr = np.asarray(samples, dtype='<f4').reshape(-1)
    if arr.size == 0:
        return '', 0
    return base64.b64encode(arr.tobytes()).decode('ascii'), int(arr.size)


def synthesize_request(get_engine, request):
    text = sanitize_speech_text(request.get('text'))
    if not text:
        raise ValueError('text is required')
    lang = normalize_language(request.get('lang'))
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
