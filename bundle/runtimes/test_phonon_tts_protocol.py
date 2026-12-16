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

    def test_normalize_korean_counters(self):
        self.assertEqual(
            worker.normalize_korean_counters('1명, 2개, 3명, 4시간'),
            '한 명, 두 개, 세 명, 네 시간',
        )
        self.assertEqual(
            worker.normalize_korean_counters('20살, 21명, 34개, 99마리'),
            '스무 살, 스물한 명, 서른네 개, 아흔아홉 마리',
        )
        self.assertEqual(
            worker.normalize_korean_counters('1시, 12시, 13시, 15시, 24시, 3시대'),
            '한 시, 열두 시, 13시, 15시, 24시, 3시대',
        )
        self.assertEqual(
            worker.normalize_korean_counters('3.5개, 3원, 3분, 3초, 3층, 3월, 3일, 100명, 1,000명'),
            '3.5개, 3원, 3분, 3초, 3층, 3월, 3일, 100명, 1,000명',
        )
        self.assertEqual(
            worker.normalize_korean_counters('3개월, 3개국, 1대1, 3번지, 3시리즈'),
            '3개월, 3개국, 1대1, 3번지, 3시리즈',
        )
        self.assertEqual(
            worker.normalize_korean_counters('사과 2 개, 배추 3포기, 피자 1판, 책 4쪽, 라면 2박스, 김밥 5줄'),
            '사과 두 개, 배추 세 포기, 피자 한 판, 책 네 쪽, 라면 두 박스, 김밥 다섯 줄',
        )

    def test_preprocess_korean_text_regression_cases(self):
        cases = [
            (
                '3명이 커피 2잔과 케이크 1조각을 4시간 동안',
                '세 명이 커피 두 잔과 케이크 한 조각을 네 시간 동안',
            ),
            (
                '20살 21명 34개',
                '스무 살 스물한 명 서른네 개',
            ),
            (
                '3.5개, 100명, 3000원, 15시, 3시대',
                '3.5개, 100명, 3000원, 15시, 3시대',
            ),
            (
                '오후 3:40에 만나서 09:05, 12:00, 15:30, 3:40:15',
                '오후 세 시 사십 분에 만나서 아홉 시 오 분, 열두 시, 십오 시 삼십 분, 세 시 사십 분 십오 초',
            ),
            (
                '비율은 16:9, 스코어 3:2',
                '비율은 16 9, 스코어 3 2',
            ),
            (
                '자정 00:00과 0:05, 그리고 23:59:59 !',
                '자정 영 시과 영 시 오 분, 그리고 이십삼 시 오십구 분 오십구 초!',
            ),
        ]
        for src, expected in cases:
            self.assertEqual(worker.preprocess_korean_text(src), expected)

    def test_synthesize_request_applies_korean_pipeline_only_for_ko(self):
        fake = FakePhononTTS()
        worker.synthesize_request(
            lambda lang, model_dir: fake,
            {
                'text': '오후 3:40에 3명이 2시간 동안 4잔 마셨어요',
                'lang': 'ko',
                'modelDir': '/tmp/phonon-40m-ko',
            },
        )
        self.assertEqual(
            fake.calls[0]['text'],
            '오후 세 시 사십 분에 세 명이 두 시간 동안 네 잔 마셨어요.',
        )

        worker.synthesize_request(
            lambda lang, model_dir: fake,
            {
                'text': '3:40 and 3명 in English',
                'lang': 'en',
                'modelDir': '/tmp/phonon-40m-en',
            },
        )
        self.assertEqual(fake.calls[1]['text'], '3:40 and 3명 in English.')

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
