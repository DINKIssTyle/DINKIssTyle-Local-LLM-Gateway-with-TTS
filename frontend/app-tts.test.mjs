import assert from 'node:assert/strict';
import test from 'node:test';

globalThis.window = globalThis;
globalThis.document = globalThis.document || { getElementById: () => null };
await import('./supertonic3.js');
await import('./app-tts.js');

function createServerTTSTestHarness({ fetchImpl, scheduleImpl } = {}) {
    const state = {
        currentAudioBtn: null,
        isPlayingQueue: false,
        streamingTTSActive: false,
        streamingTTSBuffer: '',
        streamingTTSCommittedIndex: 0,
        ttsSessionId: 0
    };
    const requests = [];
    let unlockCalls = 0;

    globalThis.fetch = async (url, options = {}) => {
        requests.push({ url, options, body: JSON.parse(options.body || '{}') });
        if (fetchImpl) return fetchImpl(url, options, requests.length - 1);
        return {
            ok: true,
            status: 200,
            arrayBuffer: async () => new ArrayBuffer(16)
        };
    };

    const audioCtx = {
        state: 'running',
        decodeAudioData: async () => ({ duration: 0.5 })
    };

    const origUnlock = globalThis.DKSTSupertonic3.unlockSupertonic3Audio;
    const origGetCtx = globalThis.DKSTSupertonic3.getSupertonic3AudioContext;
    const origSchedule = globalThis.DKSTSupertonic3.scheduleSupertonic3AudioBuffer;
    const origCancel = globalThis.DKSTSupertonic3.cancelSupertonic3Speech;

    globalThis.DKSTSupertonic3.unlockSupertonic3Audio = async () => { unlockCalls += 1; };
    globalThis.DKSTSupertonic3.getSupertonic3AudioContext = () => audioCtx;
    globalThis.DKSTSupertonic3.scheduleSupertonic3AudioBuffer = (buf, pause) => {
        if (scheduleImpl) return scheduleImpl(buf, pause);
        return Promise.resolve();
    };
    globalThis.DKSTSupertonic3.cancelSupertonic3Speech = () => {};

    const controller = globalThis.DKSTTTS.createTTSController({
        deps: {
            config: {
                enableTTS: true,
                ttsEngine: 'supertonic',
                ttsLang: 'ko',
                ttsVoice: 'F1',
                ttsSpeed: 1.0,
                ttsAudioFormat: 'mp3',
                ttsSteps: 5
            },
            getPlaybackState: () => state,
            setPlaybackState: (patch) => Object.assign(state, patch),
            onSyncCurrentAudioButtonUI: () => {},
            onSyncWakeLock: () => {}
        }
    });

    const cleanup = () => {
        globalThis.DKSTSupertonic3.unlockSupertonic3Audio = origUnlock;
        globalThis.DKSTSupertonic3.getSupertonic3AudioContext = origGetCtx;
        globalThis.DKSTSupertonic3.scheduleSupertonic3AudioBuffer = origSchedule;
        globalThis.DKSTSupertonic3.cancelSupertonic3Speech = origCancel;
    };

    return { controller, state, requests, getUnlockCalls: () => unlockCalls, cleanup };
}

test('server TTS sends scheduler superseding headers, AbortSignal, and uses Korean chunk sizing', async () => {
    const harness = createServerTTSTestHarness();
    try {
        const longKorean = '안녕하세요 반갑습니다 오늘 날씨가 참 좋네요. '.repeat(8).trim();
        await harness.controller.speakMessage(longKorean);

        assert.ok(harness.requests.length >= 2, `expected Korean text to split into >=2 chunks (<=120 chars), got ${harness.requests.length}`);
        for (const req of harness.requests) {
            assert.equal(req.url, '/api/tts');
            assert.equal(req.options.credentials, 'include');
            assert.ok(req.options.signal instanceof AbortSignal);
            assert.ok(req.options.headers['X-TTS-Client-ID']);
            assert.ok(Number(req.options.headers['X-TTS-Session-ID']) > 0);
            assert.ok(Number(req.options.headers['X-TTS-Request-ID']) > 0);
            assert.ok(req.body.text.length <= 120, `expected chunk <= 120 chars, got ${req.body.text.length}`);
        }
        assert.ok(harness.getUnlockCalls() >= 1);
    } finally {
        harness.cleanup();
    }
});

test('stopAllAudio aborts in-flight server TTS fetch', async () => {
    let capturedSignal = null;
    const harness = createServerTTSTestHarness({
        fetchImpl: (_url, options) => new Promise((_resolve, reject) => {
            capturedSignal = options.signal;
            options.signal.addEventListener('abort', () => {
                const err = new Error('Aborted');
                err.name = 'AbortError';
                reject(err);
            }, { once: true });
        })
    });
    try {
        const speakPromise = harness.controller.speakMessage('테스트 문장입니다.');
        await new Promise((r) => setTimeout(r, 15));
        assert.ok(capturedSignal && !capturedSignal.aborted);

        harness.controller.stopAllAudio();
        assert.equal(capturedSignal.aborted, true);
        await speakPromise;
    } finally {
        harness.cleanup();
    }
});

test('cleanTextForTTS strips trailing Korean/English sources blocks and bare URLs', () => {
    const harness = createServerTTSTestHarness();
    try {
        const sampleKo = [
            '리센느는 5인조 걸그룹입니다.',
            '',
            '검색 출처:',
            '- [리센느 프로필](https://example.com/rescene)',
            '- [위키백과](https://ko.wikipedia.org/wiki/RESCENE)'
        ].join('\n');
        const cleanedKo = harness.controller.cleanTextForTTS(sampleKo);
        assert.equal(cleanedKo, '리센느는 5인조 걸그룹입니다.');

        const sampleEn = [
            'RESCENE debuted in 2024.',
            '',
            'Sources:',
            '- [Official Site](https://example.com/official)'
        ].join('\n');
        const cleanedEn = harness.controller.cleanTextForTTS(sampleEn);
        assert.equal(cleanedEn, 'RESCENE debuted in 2024.');

        const streamingHeadingOnly = '리센느는 5인조 걸그룹입니다.\n\n검색 출처:';
        assert.equal(harness.controller.cleanTextForTTS(streamingHeadingOnly), '리센느는 5인조 걸그룹입니다.');

        const emojiAndBullets = [
            '🎉 안녕하세요! 🚀',
            '- 첫 번째 내용 😊',
            '- 두 번째 내용 🔥',
            '- 세 번째 내용.'
        ].join('\n');
        assert.equal(
            harness.controller.cleanTextForTTS(emojiAndBullets),
            '안녕하세요! 첫 번째 내용. 두 번째 내용. 세 번째 내용.'
        );
    } finally {
        harness.cleanup();
    }
});

test('common speech cleanup omits chat reactions and whole high-precision decimals', () => {
    const harness = createServerTTSTestHarness();
    try {
        const clean = harness.controller.cleanTextForTTS;
        assert.equal(clean('ㅋㅋㅋ ㅎㅎㅎ ㅠㅠ ㅜㅜ'), '');
        assert.equal(clean('안녕하세요ㅋㅋㅋ 반갑습니다ㅎㅎㅎ'), '안녕하세요 반갑습니다.');
        assert.equal(clean('37.123456, -127.123456.'), '');
        assert.equal(clean('좌표는 +37.12°, −127.1234°입니다.'), '좌표는, 입니다.');
        assert.equal(clean('정확한 수치는 12.34%입니다.'), '정확한 수치는 입니다.');
        assert.equal(clean('-3.5°C'), '-3.5°C.');
        assert.equal(clean('12.3%와 정수 12500은 유지합니다.'), '12.3%와 정수 12500은 유지합니다.');
        assert.equal(clean('버전 v0.8.5, IP 192.168.1.4입니다.'), '버전 v0.8.5, IP 192.168.1.4입니다.');
    } finally {
        harness.cleanup();
    }
});

test('streaming speech never commits a coordinate prefix before its decimal arrives', async () => {
    const harness = createServerTTSTestHarness();
    try {
        harness.controller.initStreamingTTS();
        harness.controller.feedStreamingTTS('좌표는 37.');
        assert.equal(harness.requests.length, 0);
        harness.controller.feedStreamingTTS('좌표는 37.123456, 127.123456입니다. ');
        await new Promise((resolve) => setTimeout(resolve, 25));
        assert.ok(harness.requests.length > 0);
        assert.ok(harness.requests.every((req) => !/37|127|123456/.test(req.body.text)));
        harness.controller.stopAllAudio();
    } finally {
        harness.cleanup();
    }
});

test('streaming server TTS pipelines next sentence fetch while previous sentence is still playing', async () => {
    const resolvers = [];
    const harness = createServerTTSTestHarness({
        scheduleImpl: () => new Promise((resolve) => {
            resolvers.push(resolve);
        })
    });
    try {
        harness.controller.initStreamingTTS();
        harness.controller.feedStreamingTTS('첫 번째 문장입니다. 두 번째 문장입니다. ');
        harness.controller.finalizeStreamingTTS('첫 번째 문장입니다. 두 번째 문장입니다. ');

        // Wait briefly for both fetches to be dispatched WITHOUT resolving playback of sentence 1.
        await new Promise((r) => setTimeout(r, 40));
        assert.equal(harness.requests.length, 2, 'second sentence should be fetched before first sentence finishes playing');
        assert.equal(harness.state.isPlayingQueue, true, 'queue should remain active until scheduled playback completes');

        for (const resolve of resolvers) resolve();
        await new Promise((r) => setTimeout(r, 20));
        assert.equal(harness.state.isPlayingQueue, false, 'queue should finish after last scheduled audio ends');
    } finally {
        harness.cleanup();
    }
});

test('initStreamingTTS emits loading -> playing -> idle playbackStatus and voice label for floating TTS bar', async () => {
    const resolvers = [];
    const harness = createServerTTSTestHarness({
        scheduleImpl: () => new Promise((resolve) => {
            resolvers.push(resolve);
        })
    });
    try {
        harness.controller.initStreamingTTS();
        assert.equal(harness.state.playbackStatus, 'loading');
        assert.match(harness.state.activeVoiceLabel, /Supertonic/);

        harness.controller.feedStreamingTTS('안녕하세요. ');
        await new Promise((r) => setTimeout(r, 25));
        assert.equal(harness.state.playbackStatus, 'playing');
        assert.equal(harness.state.activeTTSSessionLabel, '안녕하세요.');

        harness.controller.stopAllAudio();
        assert.equal(harness.state.playbackStatus, 'idle');
        assert.equal(harness.state.isPlayingQueue, false);
    } finally {
        harness.cleanup();
    }
});
