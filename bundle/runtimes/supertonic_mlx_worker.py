"""Offline Supertonic 3 MLX worker; JSON lines in, base64 float32 PCM JSON lines out."""
import argparse
import base64
import json
import os
import re
import sys

_PROTOCOL_OUT = sys.stdout

VOICES = ('F1', 'F2', 'F3', 'F4', 'F5', 'M1', 'M2', 'M3', 'M4', 'M5')
LANGUAGES = (
    'en', 'ko', 'ja', 'ar', 'bg', 'cs', 'da', 'de',
    'el', 'es', 'et', 'fi', 'fr', 'hi', 'hr', 'hu',
    'id', 'it', 'lt', 'lv', 'nl', 'pl', 'pt', 'ro',
    'ru', 'sk', 'sl', 'sv', 'tr', 'uk', 'vi',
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
    voice = str(value or '').strip()
    if voice.lower().endswith('.json'):
        voice = voice[:-5]
    voice = voice.upper()
    return voice if voice in VOICES else 'F1'


def normalize_language(value):
    lang = str(value or '').strip().lower()
    if '-' in lang:
        lang = lang.split('-', 1)[0]
    if '_' in lang:
        lang = lang.split('_', 1)[0]
    return lang if lang in LANGUAGES else 'en'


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


def normalize_speed(value):
    try:
        speed = float(value)
    except (TypeError, ValueError):
        return 1.0
    if speed <= 0:
        return 1.0
    return max(0.7, min(2.0, speed))


def normalize_steps(value):
    try:
        steps = int(value)
    except (TypeError, ValueError):
        return 5
    if steps < 1:
        return 5
    return min(20, steps)


class _SpeedScaledDurationPredictor:
    """Wrap pipe.duration_predictor to apply Supertonic's native duration /= speed scaling."""

    def __init__(self, inner):
        self._inner = inner
        self.speed = 1.0

    def __call__(self, *args, **kwargs):
        dur = self._inner(*args, **kwargs)
        if self.speed != 1.0:
            dur = dur / self.speed
        return dur

    def __getattr__(self, name):
        return getattr(self._inner, name)


def synthesize_request(pipe, request):
    text = sanitize_speech_text(request.get('text'))
    if not text:
        raise ValueError('text is required')
    voice = normalize_voice(request.get('voice'))
    lang = normalize_language(request.get('lang'))
    seed = int(request.get('seed') or 99)
    speed = normalize_speed(request.get('speed', 1.0))
    steps = normalize_steps(request.get('steps', 5))

    dp = getattr(pipe, 'duration_predictor', None)
    if isinstance(dp, _SpeedScaledDurationPredictor):
        dp.speed = speed
    elif callable(dp) and speed != 1.0:
        wrapper = _SpeedScaledDurationPredictor(dp)
        wrapper.speed = speed
        pipe.duration_predictor = wrapper

    audio = pipe.generate(text, voice=voice, lang=lang, seed=seed, n_steps=steps)
    sample_rate = int(getattr(pipe, 'sample_rate', 44100) or 44100)
    pcm_b64, sample_count = encode_pcm_float32(audio)
    duration = float(sample_count) / float(sample_rate) if sample_rate > 0 else 0.0
    return {
        'pcmBase64': pcm_b64,
        'sampleRate': sample_rate,
        'samples': sample_count,
        'duration': duration,
        'voice': voice,
        'lang': lang,
        'speed': speed,
        'steps': steps,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--model', required=True)
    args = parser.parse_args()

    os.environ.setdefault('HF_HUB_OFFLINE', '1')
    os.environ.setdefault('TRANSFORMERS_OFFLINE', '1')

    from supertonic_3_mlx import Pipeline

    pipe = Pipeline.from_pretrained(args.model)
    pipe.duration_predictor = _SpeedScaledDurationPredictor(pipe.duration_predictor)
    send({
        'ready': True,
        'sampleRate': int(getattr(pipe, 'sample_rate', 44100) or 44100),
        'backend': 'mlx',
    })

    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            request = json.loads(line)
            send(synthesize_request(pipe, request))
        except Exception as exc:
            send({'error': str(exc)})


if __name__ == '__main__':
    isolate_protocol_output()
    try:
        main()
    except Exception as exc:
        send({'error': str(exc)})
        sys.exit(1)
