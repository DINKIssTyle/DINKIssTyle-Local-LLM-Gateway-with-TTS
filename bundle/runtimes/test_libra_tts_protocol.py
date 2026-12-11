import base64
import struct
import unittest
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import libra_tts_worker as worker


class FakeLibraTTS:
    def __init__(self):
        self.sample_rate = 24000
        self.calls = []

    def synthesize(self, text, voice=None, lang='auto', style=None, pace=None, seed=0, gap=0.15):
        self.calls.append({
            'text': text,
            'voice': voice,
            'lang': lang,
            'style': style,
            'pace': pace,
            'seed': seed,
            'gap': gap,
        })
        return [0.0, 0.25, -0.5, 0.75]


class LibraTTSProtocolTests(unittest.TestCase):
    def test_normalize_voice_defaults_to_nina(self):
        self.assertEqual(worker.normalize_voice('Omar'), 'omar')
        self.assertEqual(worker.normalize_voice('unknown'), 'nina')
        self.assertEqual(worker.normalize_voice(''), 'nina')

    def test_normalize_style_and_pace_requires_style_for_pace(self):
        self.assertEqual(worker.normalize_style_and_pace('', 'normal'), (None, None))
        self.assertEqual(worker.normalize_style_and_pace('warm', 'normal'), ('warm', None))
        self.assertEqual(worker.normalize_style_and_pace('', 'slow'), ('calm', 'slow'))
        self.assertEqual(worker.normalize_style_and_pace('whispering', 'fast'), ('whispering', 'fast'))

    def test_normalize_language(self):
        self.assertEqual(worker.normalize_language('ko-KR'), 'ko')
        self.assertEqual(worker.normalize_language('zh-CN'), 'zh')
        self.assertEqual(worker.normalize_language('vi'), 'auto')
        self.assertEqual(worker.normalize_language(''), 'auto')

    def test_sanitize_speech_text_strips_emojis_and_punctuates_bullets(self):
        sample = '🎉 안녕하세요! 🚀\n- 첫 번째 내용 😊\n- 두 번째 내용 🔥\n- 세 번째 내용.'
        self.assertEqual(
            worker.sanitize_speech_text(sample),
            '안녕하세요! 첫 번째 내용. 두 번째 내용. 세 번째 내용.',
        )

    def test_synthesize_request_encodes_float32_pcm(self):
        fake = FakeLibraTTS()
        reply = worker.synthesize_request(fake, {
            'text': '안녕하세요',
            'voice': 'sofia',
            'style': '',
            'pace': 'fast',
            'lang': 'ko',
        })
        self.assertEqual(reply['sampleRate'], 24000)
        self.assertEqual(reply['samples'], 4)
        self.assertEqual(reply['voice'], 'sofia')
        self.assertEqual(reply['style'], 'calm')
        self.assertEqual(reply['pace'], 'fast')
        raw = base64.b64decode(reply['pcmBase64'])
        values = struct.unpack('<4f', raw)
        self.assertEqual(values, (0.0, 0.25, -0.5, 0.75))
        self.assertEqual(fake.calls[0]['style'], 'calm')
        self.assertEqual(fake.calls[0]['pace'], 'fast')


if __name__ == '__main__':
    unittest.main()
