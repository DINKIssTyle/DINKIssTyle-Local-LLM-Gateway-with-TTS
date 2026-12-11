import base64
import struct
import unittest
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import supertonic_mlx_worker as worker


class FakeSupertonicMLXPipeline:
    def __init__(self):
        self.sample_rate = 44100
        self.calls = []
        self.duration_predictor = lambda *args, **kwargs: 2.0

    def generate(self, text, voice='F1', lang='en', seed=99, n_steps=5):
        scaled_dur = self.duration_predictor()
        self.calls.append({
            'text': text,
            'voice': voice,
            'lang': lang,
            'seed': seed,
            'n_steps': n_steps,
            'scaled_dur': scaled_dur,
        })
        return [0.0, 0.5, -0.25, 0.25]


class SupertonicMLXProtocolTests(unittest.TestCase):
    def test_normalize_voice_strips_json_suffix(self):
        self.assertEqual(worker.normalize_voice('M3.json'), 'M3')
        self.assertEqual(worker.normalize_voice('f2'), 'F2')
        self.assertEqual(worker.normalize_voice('invalid'), 'F1')

    def test_normalize_language(self):
        self.assertEqual(worker.normalize_language('ko-KR'), 'ko')
        self.assertEqual(worker.normalize_language('ja'), 'ja')
        self.assertEqual(worker.normalize_language('zh'), 'en')

    def test_sanitize_speech_text(self):
        sample = '🎉 안녕하세요!\n- 항목 하나 😊\n- 항목 둘'
        self.assertEqual(
            worker.sanitize_speech_text(sample),
            '안녕하세요! 항목 하나. 항목 둘.',
        )

    def test_synthesize_request_encodes_float32_pcm(self):
        fake = FakeSupertonicMLXPipeline()
        reply = worker.synthesize_request(fake, {
            'text': '- 테스트 내용 🚀',
            'voice': 'M1.json',
            'lang': 'ko',
            'speed': 1.25,
            'steps': 8,
        })
        self.assertEqual(reply['sampleRate'], 44100)
        self.assertEqual(reply['samples'], 4)
        self.assertEqual(reply['voice'], 'M1')
        self.assertEqual(reply['lang'], 'ko')
        self.assertEqual(reply['speed'], 1.25)
        self.assertEqual(reply['steps'], 8)
        raw = base64.b64decode(reply['pcmBase64'])
        self.assertEqual(struct.unpack('<4f', raw), (0.0, 0.5, -0.25, 0.25))
        self.assertEqual(fake.calls[0]['text'], '테스트 내용.')
        self.assertEqual(fake.calls[0]['n_steps'], 8)
        self.assertAlmostEqual(fake.calls[0]['scaled_dur'], 1.6)


if __name__ == '__main__':
    unittest.main()
