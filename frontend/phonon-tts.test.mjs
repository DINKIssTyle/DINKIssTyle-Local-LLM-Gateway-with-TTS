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
