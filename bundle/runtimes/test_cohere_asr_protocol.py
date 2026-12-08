"""Small protocol tests run without PyTorch or downloaded model weights."""
import types
import unittest
from cohere_asr_worker import forced_language, language_code, normalized_transcript_mode, select_device_and_dtype


class CohereProtocolTests(unittest.TestCase):
    def test_language_code_normalization(self):
        for value, expected in [
            ('Korean', 'ko'),
            ('Japanese', 'ja'),
            (['English'], 'en'),
            ('ko-KR', 'ko'),
            ('zh_CN', 'zh'),
            (['', 'Vietnamese'], 'vi'),
            ('ru', ''),
            ('unknown', ''),
        ]:
            self.assertEqual(language_code(value), expected)

    def test_auto_does_not_force_language(self):
        for value in [None, '', 'auto', 'AUTO']:
            self.assertIsNone(forced_language(value))

    def test_forced_language_returns_supported_code_or_raises(self):
        self.assertEqual(forced_language('ko'), 'ko')
        self.assertEqual(forced_language('en-US'), 'en')
        self.assertEqual(forced_language('Japanese'), 'ja')
        for unsupported in ['ru', 'th', 'invalid']:
            with self.assertRaises(ValueError):
                forced_language(unsupported)

    def test_transcript_mode_validation(self):
        self.assertEqual(normalized_transcript_mode(None), 'clean')
        self.assertEqual(normalized_transcript_mode(''), 'clean')
        self.assertEqual(normalized_transcript_mode('clean'), 'clean')
        self.assertEqual(normalized_transcript_mode('VERBATIM'), 'verbatim')
        with self.assertRaises(ValueError):
            normalized_transcript_mode('summary')

    def test_device_and_dtype_selection(self):
        def fake_torch(cuda=False, bf16=False, mps=False):
            return types.SimpleNamespace(
                bfloat16='bf16',
                float16='fp16',
                float32='fp32',
                cuda=types.SimpleNamespace(is_available=lambda: cuda, is_bf16_supported=lambda: bf16),
                backends=types.SimpleNamespace(mps=types.SimpleNamespace(is_available=lambda: mps)),
            )

        self.assertEqual(select_device_and_dtype(fake_torch(cuda=True, bf16=True)), ('cuda', 'bf16'))
        self.assertEqual(select_device_and_dtype(fake_torch(cuda=True, bf16=False)), ('cuda', 'fp16'))
        self.assertEqual(select_device_and_dtype(fake_torch(mps=True)), ('mps', 'bf16'))
        self.assertEqual(select_device_and_dtype(fake_torch()), ('cpu', 'fp32'))


if __name__ == '__main__':
    unittest.main()
