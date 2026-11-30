import unittest
import os
import sys

sys.path.insert(0, os.path.dirname(__file__))
import kws_worker


class TestKWSProtocol(unittest.TestCase):
    def test_normalize_english_keyword(self):
        self.assertEqual(kws_worker.normalize_english_keyword('Edith'), ('Edith', 'EDITH'))
        self.assertEqual(kws_worker.normalize_english_keyword('Hey, Edith!'), ('Hey, Edith!', 'HEY EDITH'))
        self.assertEqual(kws_worker.normalize_english_keyword('이디스'), ('', ''))
        self.assertEqual(kws_worker.normalize_english_keyword(''), ('', ''))

    def test_build_bpe_keywords_string_filters_non_english_and_deduplicates(self):
        def fake_tokenize(phrases):
            return [p.split(' ') for p in phrases]

        kw_str, accepted = kws_worker.build_bpe_keywords_string(
            ['이디스', 'Edith', 'edith', 'Hey Edith'],
            fake_tokenize,
            score=1.5,
            threshold=0.25,
        )
        self.assertEqual(accepted, ['Edith', 'Hey Edith'])
        self.assertEqual(
            kw_str,
            'EDITH :1.50 #0.25 @Edith/HEY EDITH :1.50 #0.25 @Hey_Edith',
        )

    def test_build_bpe_keywords_string_empty_when_no_english(self):
        kw_str, accepted = kws_worker.build_bpe_keywords_string(
            ['이디스', '이븐'],
            lambda phrases: phrases,
        )
        self.assertEqual(kw_str, '')
        self.assertEqual(accepted, [])


if __name__ == '__main__':
    unittest.main()
