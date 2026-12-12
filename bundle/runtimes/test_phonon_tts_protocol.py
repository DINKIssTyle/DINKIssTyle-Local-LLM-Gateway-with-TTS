import base64
import struct
import unittest
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import phonon_tts_worker as worker


class FakePhononTTS:
    def __init__(self):
        self.sample_rate = 24000
        self.calls = []

    def synth(self, text, voice='default', conditions=None):
        self.calls.append({'text': text, 'voice': voice, 'conditions': conditions})
        return [0.0, 0.25, -0.25, 0.5]


class PhononTTSProtocolTests(unittest.TestCase):
    def test_normalize_language(self):
        self.assertEqual(worker.normalize_language('ko-KR'), 'ko')
        self.assertEqual(worker.normalize_language('ja'), 'ja')
        self.assertEqual(worker.normalize_language('fr'), 'en')

    def test_speed_to_duration_delta(self):
        self.assertEqual(worker.speed_to_duration_delta(1.0), 0.0)
        self.assertLess(worker.speed_to_duration_delta(1.5), 0.0)
        self.assertGreater(worker.speed_to_duration_delta(0.7), 0.0)

    def test_sanitize_speech_text(self):
        sample = '🎉 안녕하세요!\n- 첫 번째 😊\n- 두 번째'
        self.assertEqual(worker.sanitize_speech_text(sample), '안녕하세요! 첫 번째. 두 번째.')

    def test_synthesize_request_encodes_pcm_and_conditions(self):
        fake = FakePhononTTS()
        reply = worker.synthesize_request(
            lambda lang, model_dir: fake,
            {
                'text': '- 테스트 🚀',
                'lang': 'ko',
                'modelDir': '/tmp/phonon-40m-ko',
                'voice': 'Yerin',
                'speed': 1.5,
            },
        )
        self.assertEqual(reply['sampleRate'], 24000)
        self.assertEqual(reply['samples'], 4)
        self.assertEqual(reply['voice'], 'Yerin')
        raw = base64.b64decode(reply['pcmBase64'])
        self.assertEqual(struct.unpack('<4f', raw), (0.0, 0.25, -0.25, 0.5))
        self.assertEqual(fake.calls[0]['text'], '테스트.')
        self.assertEqual(fake.calls[0]['conditions'], {'duration_delta': -0.3})


if __name__ == '__main__':
    unittest.main()
