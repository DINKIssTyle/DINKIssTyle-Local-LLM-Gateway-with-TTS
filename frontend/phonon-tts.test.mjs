import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';

function loadPhononTTS({ fetchImpl, cacheStore, storage }) {
    const sandbox = {
        window: {},
        location: { origin: 'https://chat.local' },
        localStorage: {
            getItem: (k) => (storage.has(k) ? storage.get(k) : null),
            setItem: (k, v) => storage.set(k, String(v))
        },
        fetch: fetchImpl,
        caches: {
            open: async (name) => {
                if (!cacheStore.has(name)) cacheStore.set(name, new Map());
                const bucket = cacheStore.get(name);
                return {
                    put: async (url, res) => bucket.set(url, res),
                    keys: async () => Array.from(bucket.keys()).map((url) => ({ url })),
                    delete: async (req) => bucket.delete(typeof req === 'string' ? req : req.url)
                };
            }
        }
    };
    sandbox.window = sandbox;
    const code = fs.readFileSync(new URL('./phonon-tts.js', import.meta.url), 'utf8');
    vm.runInNewContext(code, sandbox, { filename: 'phonon-tts.js' });
    return sandbox.DKSTPhononTTS;
}

test('syncVoices fetches server voices, persists to localStorage, and caches voice files for PWA offline use', async () => {
    const storage = new Map();
    const cacheStore = new Map();
    const fetchedUrls = [];

    const fetchImpl = async (url) => {
        fetchedUrls.push(url);
        if (url === '/api/tts/phonon/status') {
            return {
                ok: true,
                status: 200,
                json: async () => ({
                    voicesBase: '/__tts-model/phonon/voices/',
                    languages: {
                        ko: {
                            installed: true,
                            modelBase: '/__tts-model/phonon/ko/',
                            voices: [
                                { name: 'Yerin', gender: 'female', filename: 'voices/m53CDWnTOObw46D8.safetensors' },
                                { name: 'Pobulli', gender: 'female', filename: 'voices/Pobulli.safetensors' }
                            ]
                        },
                        en: { installed: false, modelBase: '/__tts-model/phonon/en/', voices: [] },
                        ja: { installed: false, modelBase: '/__tts-model/phonon/ja/', voices: [] }
                    }
                })
            };
        }
        return {
            ok: true,
            status: 200,
            clone() { return this; }
        };
    };

    const phonon = loadPhononTTS({ fetchImpl, cacheStore, storage });
    const result = await phonon.syncVoices({ lang: 'ko', cacheAssets: true });

    assert.equal(result.totalOptions, 3); // Default + Yerin + Pobulli
    assert.equal(result.cachedCount, 3);  // default-voice + Yerin + Pobulli
    assert.equal(result.failedCount, 0);
    assert.deepEqual(
        Array.from(result.voicesByLang.ko, (v) => v.id),
        ['default', 'Yerin', 'Pobulli']
    );
    assert.equal(result.voicesByLang.ko[2].label, 'Pobulli (Female)');

    // Verify localStorage persistence survives reload even before network fetch.
    const reloaded = loadPhononTTS({ fetchImpl, cacheStore, storage });
    assert.deepEqual(
        Array.from(reloaded.getCachedVoicesForLang('ko'), (v) => v.id),
        ['default', 'Yerin', 'Pobulli']
    );

    // Verify Cache Storage received the voice safetensors files.
    const cachedBucket = cacheStore.get(phonon.PHONON_VOICES_CACHE_NAME);
    assert.ok(cachedBucket.has('/__tts-model/phonon/voices/Pobulli.safetensors'));
    assert.ok(cachedBucket.has('/__tts-model/phonon/ko/default-voice.safetensors'));
});

test('normalizeKoreanCounters converts 1~99 native counters and 1~12 hours while preserving exceptions', () => {
    const phonon = loadPhononTTS({
        fetchImpl: async () => ({ ok: true, status: 200, json: async () => ({}) }),
        cacheStore: new Map(),
        storage: new Map()
    });

    assert.equal(
        phonon.normalizeKoreanCounters('1명, 2개, 3명, 4시간'),
        '한 명, 두 개, 세 명, 네 시간'
    );
    assert.equal(
        phonon.normalizeKoreanCounters('20살, 21명, 34개, 99마리'),
        '스무 살, 스물한 명, 서른네 개, 아흔아홉 마리'
    );
    assert.equal(
        phonon.normalizeKoreanCounters('1시, 12시, 13시, 15시, 24시, 3시대'),
        '한 시, 열두 시, 13시, 15시, 24시, 3시대'
    );
    assert.equal(
        phonon.normalizeKoreanCounters('3.5개, 3원, 3분, 3초, 3층, 3월, 3일, 100명, 1,000명'),
        '3.5개, 3원, 3분, 3초, 3층, 3월, 3일, 100명, 1,000명'
    );
    assert.equal(
        phonon.normalizeKoreanCounters('3개월, 3개국, 1대1, 3번지, 3시리즈'),
        '3개월, 3개국, 1대1, 3번지, 3시리즈'
    );
    assert.equal(
        phonon.normalizeKoreanCounters('사과 2 개, 배추 3포기, 피자 1판, 책 4쪽, 라면 2박스, 김밥 5줄'),
        '사과 두 개, 배추 세 포기, 피자 한 판, 책 네 쪽, 라면 두 박스, 김밥 다섯 줄'
    );
});

test('preprocessKoreanText runs time, counter, special-char silencing, and punctuation normalization in order', () => {
    const phonon = loadPhononTTS({
        fetchImpl: async () => ({ ok: true, status: 200, json: async () => ({}) }),
        cacheStore: new Map(),
        storage: new Map()
    });

    const cases = [
        [
            '3명이 커피 2잔과 케이크 1조각을 4시간 동안',
            '세 명이 커피 두 잔과 케이크 한 조각을 네 시간 동안'
        ],
        [
            '20살 21명 34개',
            '스무 살 스물한 명 서른네 개'
        ],
        [
            '3.5개, 100명, 3000원, 15시, 3시대',
            '3.5개, 100명, 3000원, 15시, 3시대'
        ],
        [
            '오후 3:40에 만나서 09:05, 12:00, 15:30, 3:40:15',
            '오후 세 시 사십 분에 만나서 아홉 시 오 분, 열두 시, 십오 시 삼십 분, 세 시 사십 분 십오 초'
        ],
        [
            '비율은 16:9, 스코어 3:2',
            '비율은 16 9, 스코어 3 2'
        ],
        [
            '자정 00:00과 0:05, 그리고 23:59:59 !',
            '자정 영 시과 영 시 오 분, 그리고 이십삼 시 오십구 분 오십구 초!'
        ]
    ];

    for (const [input, expected] of cases) {
        assert.equal(phonon.preprocessKoreanText(input), expected);
    }
});
