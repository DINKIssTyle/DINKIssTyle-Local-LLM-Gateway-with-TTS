"""Offline Cohere Transcribe 2.0 / 2.0 Nano worker; PCM snapshots in, JSON lines out.

Preview uses bounded re-decoding with the client's LocalAgreement, not a
claim of stateful microphone streaming. Whisper's acoustic VAD is shared;
Whisper decoder confidence thresholds are deliberately not used here.
"""
import argparse
import os
import sys
from whisper_worker import decode_audio, isolate_protocol_output, send, SpeechFilter, transcript_rejection

LANGUAGES = {
    'ar': 'Arabic',
    'de': 'German',
    'el': 'Greek',
    'en': 'English',
    'es': 'Spanish',
    'fr': 'French',
    'it': 'Italian',
    'ja': 'Japanese',
    'ko': 'Korean',
    'nl': 'Dutch',
    'pl': 'Polish',
    'pt': 'Portuguese',
    'vi': 'Vietnamese',
    'zh': 'Chinese',
}
LANGUAGE_NAMES = {name.lower(): code for code, name in LANGUAGES.items()}
TRANSCRIPT_MODES = ('clean', 'verbatim')


def language_code(value):
    if isinstance(value, (list, tuple)):
        value = next((part for part in value if part), '')
    value = str(value or '').strip().lower()
    if not value:
        return ''
    if value in LANGUAGE_NAMES:
        return LANGUAGE_NAMES[value]
    base = value.replace('_', '-').split('-')[0]
    return base if base in LANGUAGES else ''


def forced_language(value):
    raw = str(value or 'auto').strip().lower()
    if not raw or raw == 'auto':
        return None
    code = language_code(raw)
    if not code:
        raise ValueError('Unsupported Cohere Transcribe language: ' + str(value))
    return code


def normalized_transcript_mode(value):
    raw = str(value or 'clean').strip().lower()
    if not raw:
        return 'clean'
    if raw not in TRANSCRIPT_MODES:
        raise ValueError('Unsupported Cohere Transcribe transcriptMode: ' + str(value))
    return raw


def select_device_and_dtype(torch_mod):
    if torch_mod.cuda.is_available():
        bf16_ok = getattr(torch_mod.cuda, 'is_bf16_supported', lambda: False)()
        return 'cuda', (torch_mod.bfloat16 if bf16_ok else torch_mod.float16)
    mps = getattr(getattr(torch_mod, 'backends', None), 'mps', None)
    if mps is not None and mps.is_available():
        return 'mps', torch_mod.bfloat16
    return 'cpu', torch_mod.float32


def load_model(model_dir, torch_mod, auto_model_cls):
    device, dtype = select_device_and_dtype(torch_mod)
    candidates = [(device, dtype)]
    if device == 'mps':
        candidates.append(('mps', torch_mod.float16))
        candidates.append(('cpu', torch_mod.float32))
    last_exc = None
    for dev, dt in candidates:
        try:
            model = auto_model_cls.from_pretrained(model_dir, dtype=dt, local_files_only=True)
            model = model.to(dev)
            model.eval()
            return model
        except Exception as exc:
            last_exc = exc
    raise last_exc


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--model', required=True)
    args = parser.parse_args()
    import json
    import numpy as np
    import torch
    from transformers import AutoModelForSpeechSeq2Seq, AutoProcessor

    speech_filter = SpeechFilter(os.path.join(args.model, 'silero_vad.onnx'))
    processor = AutoProcessor.from_pretrained(args.model, local_files_only=True)
    model = load_model(args.model, torch, AutoModelForSpeechSeq2Seq)
    send({'ready': True})

    for line in sys.stdin:
        try:
            request = json.loads(line)
            language = forced_language(request.get('language'))
            transcript_mode = normalized_transcript_mode(request.get('transcriptMode'))
            audio = decode_audio(request)
            duration = len(audio) / 16000
            if float(np.sqrt(np.mean(audio * audio))) < 0.001:
                send({'text': '', 'duration': duration, 'language': language or ''})
                continue
            audio = speech_filter.apply(audio, request.get('speechFilter') or 'strict')
            if not len(audio):
                send({'text': '', 'duration': duration, 'rejected': True, 'reason': 'no-speech'})
                continue
            budget = min(640, max(64, int(duration * 20)))
            inputs = processor.apply_transcription_request(
                audio,
                language=language,
                transcript_mode=transcript_mode,
            )
            audio_chunk_index = inputs.get('audio_chunk_index')
            prompt_len = int(inputs['input_ids'].shape[-1]) if 'input_ids' in inputs else 0
            inputs = inputs.to(model.device, dtype=model.dtype)
            with torch.inference_mode():
                outputs = model.generate(**inputs, max_new_tokens=budget)
            decoded = processor.decode(
                outputs,
                skip_special_tokens=True,
                audio_chunk_index=audio_chunk_index,
            )
            if isinstance(decoded, (list, tuple)):
                text = str(decoded[0] if decoded else '').strip()
            else:
                text = str(decoded or '').strip()
            reason = transcript_rejection(text, **speech_filter.stats)
            generated_tokens = int(outputs.shape[-1]) - prompt_len if hasattr(outputs, 'shape') and len(outputs.shape) >= 2 else 0
            if generated_tokens >= budget:
                reason = reason or 'incomplete-decode'
            send({
                'text': '' if reason else text,
                'duration': duration,
                'language': language or '',
                'rejected': bool(reason),
                'reason': reason,
            })
        except Exception as exc:
            send({'error': str(exc)})


if __name__ == '__main__':
    isolate_protocol_output()
    try:
        main()
    except Exception as exc:
        send({'error': str(exc)})
        sys.exit(1)
