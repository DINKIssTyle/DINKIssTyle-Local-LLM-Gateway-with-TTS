import unittest
import os
import sys

sys.path.insert(0, os.path.dirname(__file__))
import kws_worker


class TestKWSProtocol(unittest.TestCase):
    def test_normalize_keyword_by_language(self):
        self.assertEqual(kws_worker.normalize_keyword('Edith', 'en'), ('Edith', 'EDITH'))
        self.assertEqual(kws_worker.normalize_keyword('이디스', 'en'), ('', ''))
        self.assertEqual(kws_worker.normalize_keyword('이디스', 'ko'), ('이디스', '이디스'))
        self.assertEqual(kws_worker.normalize_keyword('Edith', 'ko'), ('', ''))
        self.assertEqual(kws_worker.normalize_keyword('你好 Edith', 'zh-en'), ('你好 Edith', '你好 Edith'))

    def test_build_bpe_keywords_string_en_and_ko(self):
        def fake_tokenize(phrases):
            return [p.split(' ') for p in phrases]

        kw_str, accepted = kws_worker.build_bpe_keywords_string(
            ['이디스', 'Edith', 'edith', 'Hey Edith'],
            fake_tokenize,
            score=1.5,
            threshold=0.25,
            lang='en',
        )
        self.assertEqual(accepted, ['Edith', 'Hey Edith'])
        self.assertEqual(
            kw_str,
            'EDITH :1.50 #0.25 @Edith/HEY EDITH :1.50 #0.25 @Hey_Edith',
        )

        ko_str, ko_acc = kws_worker.build_bpe_keywords_string(
            ['Edith', '이디스', '헤이 이디스'],
            fake_tokenize,
            score=1.5,
            threshold=0.25,
            lang='ko',
        )
        self.assertEqual(ko_acc, ['이디스', '헤이 이디스'])
        self.assertEqual(
            ko_str,
            '이디스 :1.50 #0.25 @이디스/헤이 이디스 :1.50 #0.25 @헤이_이디스',
        )


if __name__ == '__main__':
    unittest.main()
