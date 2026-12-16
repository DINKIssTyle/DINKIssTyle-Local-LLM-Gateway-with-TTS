/*
 * Gradium Phonon 40M Browser On-Device Runtime (WebGPU / WASM CPU)
 * Uses vendored phonon-tts (0.8.5) with local model assets served by the Go server.
 */

(function attachPhononTTS(global) {
    const PHONON_VOICES_BY_LANG = {
        ko: [
            { id: 'default', label: 'Default' },
            { id: 'Yerin', label: 'Yerin (Female)' },
            { id: 'Mijin', label: 'Mijin (Female)' },
            { id: 'Hyesun', label: 'Hyesun (Female)' },
            { id: 'Hyunwoo', label: 'Hyunwoo (Male)' },
            { id: 'Jinwoo', label: 'Jinwoo (Male)' },
            { id: 'Kyungmin', label: 'Kyungmin (Male)' },
        ],
        en: [
            { id: 'default', label: 'Default' },
            { id: 'Zoey', label: 'Zoey (Female)' },
            { id: 'Juniper', label: 'Juniper (Female)' },
            { id: 'Everly', label: 'Everly (Female)' },
            { id: 'Harper', label: 'Harper (Female)' },
            { id: 'Hadley', label: 'Hadley (Female)' },
            { id: 'Delia', label: 'Delia (Female)' },
        ],
        ja: [
            { id: 'default', label: 'Default' },
            { id: 'Yui', label: 'Yui (Female)' },
            { id: 'Rina', label: 'Rina (Female)' },
            { id: 'Haruka', label: 'Haruka (Female)' },
            { id: 'Kenji', label: 'Kenji (Male)' },
            { id: 'Takumi', label: 'Takumi (Male)' },
            { id: 'Haruto', label: 'Haruto (Male)' },
        ],
    };

    function formatPhononVoiceLabel(voice) {
        const name = String(voice?.name || voice?.id || '').trim();
        if (!name) return '';
        const genderRaw = String(voice?.gender || '').trim().toLowerCase();
        if (genderRaw === 'female' || genderRaw === 'f') return `${name} (Female)`;
        if (genderRaw === 'male' || genderRaw === 'm') return `${name} (Male)`;
        if (genderRaw) {
            return `${name} (${genderRaw.charAt(0).toUpperCase()}${genderRaw.slice(1)})`;
        }
        return name;
    }

    function buildPhononVoiceOptions(lang, serverVoices) {
        const normLang = normalizePhononLang(lang);
        if (!Array.isArray(serverVoices) || serverVoices.length === 0) {
            return (PHONON_VOICES_BY_LANG[normLang] || [{ id: 'default', label: 'Default' }]).slice();
        }
        const options = [{ id: 'default', label: 'Default' }];
        const seen = new Set(['default']);
        for (const item of serverVoices) {
            const id = String(item?.name || item?.id || '').trim();
            if (!id) continue;
            const key = id.toLowerCase();
            if (seen.has(key)) continue;
            seen.add(key);
            options.push({
                id,
                label: formatPhononVoiceLabel(item),
            });
        }
        return options;
    }

    const PHONON_VOICES_STORAGE_KEY = 'dkst.phonon.voices.v1';
    const PHONON_VOICES_CACHE_NAME = 'dkst-phonon-voices-v1';

    function loadPersistedVoicesByLang() {
        try {
            const raw = global.localStorage?.getItem?.(PHONON_VOICES_STORAGE_KEY);
            if (!raw) return null;
            const parsed = JSON.parse(raw);
            if (!parsed || typeof parsed !== 'object') return null;
            const result = {};
            for (const lang of ['ko', 'en', 'ja']) {
                if (Array.isArray(parsed[lang]) && parsed[lang].length > 0) {
                    result[lang] = parsed[lang];
                } else {
                    result[lang] = PHONON_VOICES_BY_LANG[lang].slice();
                }
            }
            return result;
        } catch {
            return null;
        }
    }

    function persistVoicesByLang(voicesByLang) {
        try {
            if (!voicesByLang || !global.localStorage?.setItem) return;
            global.localStorage.setItem(PHONON_VOICES_STORAGE_KEY, JSON.stringify(voicesByLang));
        } catch {
            // Ignore storage quota / privacy mode errors
        }
    }

    let cachedVoicesByLang = loadPersistedVoicesByLang();
    let voicesFetchPromise = null;

    function buildSessionFetchOpts(extra = {}) {
        if (global.DKSTAppUtils?.buildSessionFetchOptions) {
            return global.DKSTAppUtils.buildSessionFetchOptions({ cache: 'no-store', ...extra });
        }
        return { credentials: 'include', cache: 'no-store', ...extra };
    }

    async function fetchPhononStatusData() {
        if (typeof global.fetch !== 'function') return null;
        const res = await global.fetch('/api/tts/phonon/status', buildSessionFetchOpts());
        if (!res.ok) {
            throw new Error(`Failed to query Phonon status (${res.status})`);
        }
        return res.json();
    }

    function extractVoicesByLangFromStatus(data) {
        if (!data?.languages) return null;
        const next = {};
        for (const lang of ['ko', 'en', 'ja']) {
            next[lang] = buildPhononVoiceOptions(lang, data.languages?.[lang]?.voices);
        }
        return next;
    }

    async function fetchVoicesByLang(forceRefresh = false) {
        if (!forceRefresh && cachedVoicesByLang) {
            return cachedVoicesByLang;
        }
        if (voicesFetchPromise && !forceRefresh) {
            return voicesFetchPromise;
        }
        if (typeof global.fetch !== 'function') {
            return cachedVoicesByLang || PHONON_VOICES_BY_LANG;
        }
        const req = fetchPhononStatusData()
            .then((data) => {
                const next = extractVoicesByLangFromStatus(data);
                if (!next) {
                    return cachedVoicesByLang || PHONON_VOICES_BY_LANG;
                }
                cachedVoicesByLang = next;
                persistVoicesByLang(next);
                return cachedVoicesByLang;
            })
            .catch(() => cachedVoicesByLang || PHONON_VOICES_BY_LANG)
            .finally(() => {
                if (voicesFetchPromise === req) {
                    voicesFetchPromise = null;
                }
            });
        voicesFetchPromise = req;
        return req;
    }

    async function syncVoices(options = {}) {
        const data = await fetchPhononStatusData();
        const voicesByLang = extractVoicesByLangFromStatus(data);
        if (!voicesByLang) {
            throw new Error('Invalid Phonon status payload');
        }
        cachedVoicesByLang = voicesByLang;
        persistVoicesByLang(voicesByLang);

        const targetLang = options.lang ? normalizePhononLang(options.lang) : null;
        const langsToCache = targetLang ? [targetLang] : ['ko', 'en', 'ja'];
        const baseVoices = data.voicesBase || '/__tts-model/phonon/voices/';
        const urlsToCache = new Set();

        for (const lang of langsToCache) {
            const langInfo = data.languages?.[lang];
            if (!langInfo) continue;
            if (langInfo.installed && langInfo.modelBase) {
                urlsToCache.add(`${langInfo.modelBase}default-voice.safetensors`);
            }
            for (const preset of (langInfo.voices || [])) {
                if (preset?.filename) {
                    const rel = String(preset.filename).replace(/^voices\//, '');
                    urlsToCache.add(`${baseVoices}${rel}`);
                }
            }
        }

        let cachedCount = 0;
        let failedCount = 0;
        const shouldCache = options.cacheAssets !== false && typeof global.caches?.open === 'function';
        if (shouldCache) {
            try {
                const cache = await global.caches.open(PHONON_VOICES_CACHE_NAME);
                for (const url of urlsToCache) {
                    try {
                        const res = await global.fetch(url, buildSessionFetchOpts());
                        if (res.ok) {
                            await cache.put(url, res.clone());
                            cachedCount += 1;
                        } else {
                            failedCount += 1;
                        }
                    } catch {
                        failedCount += 1;
                    }
                }
                if (!targetLang) {
                    const existingKeys = await cache.keys();
                    const origin = global.location?.origin || '';
                    for (const req of existingKeys) {
                        const relUrl = origin && req.url.startsWith(origin) ? req.url.slice(origin.length) : req.url;
                        if (!urlsToCache.has(relUrl) && !urlsToCache.has(req.url)) {
                            await cache.delete(req);
                        }
                    }
                }
            } catch {
                // Ignore Cache Storage errors in restricted contexts
            }
        }

        // Invalidate loaded voice set so any newly added voice is picked up on next on-device playback.
        defaultRuntime.loadedVoiceNames = new Set();

        const langForCount = targetLang || 'ko';
        const voiceOptions = voicesByLang[langForCount] || [];
        return {
            voicesByLang,
            lang: langForCount,
            syncedCount: Math.max(0, voiceOptions.length - 1),
            totalOptions: voiceOptions.length,
            cachedCount,
            totalFiles: urlsToCache.size,
            failedCount,
        };
    }

    function getCachedVoicesForLang(lang) {
        const normLang = normalizePhononLang(lang);
        const source = cachedVoicesByLang || PHONON_VOICES_BY_LANG;
        return (source[normLang] || [{ id: 'default', label: 'Default' }]).slice();
    }

    function normalizePhononLang(lang) {
        const base = String(lang || 'en').toLowerCase().trim().split(/[-_]/)[0];
        return ['ko', 'en', 'ja'].includes(base) ? base : 'en';
    }

    function normalizePhononDevice(device) {
        const d = String(device || 'auto').toLowerCase().trim();
        if (d === 'webgpu' || d === 'gpu') return 'webgpu';
        if (d === 'cpu') return 'cpu';
        return 'auto';
    }

    function speedToDurationDelta(speedValue) {
        const speed = Math.max(0.7, Math.min(2.0, Number(speedValue) || 1.0));
        if (Math.abs(speed - 1.0) < 0.02) return 0;
        if (speed > 1.0) return Math.round(-0.6 * (speed - 1.0) * 1000) / 1000;
        return Math.round((0.5 * (1.0 - speed) / 0.3) * 1000) / 1000;
    }

    const KO_NATIVE_TENS = ['', '열', '스물', '서른', '마흔', '쉰', '예순', '일흔', '여든', '아흔'];
    const KO_NATIVE_ONES_MODIFIER = ['', '한', '두', '세', '네', '다섯', '여섯', '일곱', '여덟', '아홉'];
    const KO_SINO_DIGITS = ['', '일', '이', '삼', '사', '오', '육', '칠', '팔', '구'];
    const KO_TIME_RE = /(?<![0-9:])([0-1]?[0-9]|2[0-3]):([0-5][0-9])(?::([0-5][0-9]))?(?![0-9:])/g;
    const KO_COUNTER_RE = /(?<![0-9.,])([1-9][0-9]?)\s?(시간|마리|켤레|송이|자루|가지|군데|조각|그릇|접시|봉지|상자|박스|포기|개(?!월|국|년|소|사)|대(?![0-9])|번(?!지|가|호|선)|시(?!대|리즈)|명|권|잔|병|벌|장|채|척|살|달|곳|줄|알|통|판|쪽)/g;
    const KO_SILENT_SYMBOL_RE = /[^\p{L}\p{N}\s.,?!]+/gu;
    const KO_SPACE_BEFORE_PUNCT_RE = /\s+([.,?!])/g;

    function koreanNativeModifier(n) {
        if (n < 1 || n > 99) return null;
        if (n === 20) return '스무';
        return KO_NATIVE_TENS[Math.floor(n / 10)] + KO_NATIVE_ONES_MODIFIER[n % 10];
    }

    function koreanSinoNumber(n) {
        if (n === 0) return '영';
        const t = Math.floor(n / 10);
        const o = n % 10;
        const head = t === 1 ? '십' : (t > 1 ? `${KO_SINO_DIGITS[t]}십` : '');
        return head + KO_SINO_DIGITS[o];
    }

    function normalizeKoreanTimes(text) {
        const raw = String(text || '');
        if (!raw) return '';
        return raw.replace(KO_TIME_RE, (_match, hourStr, minStr, secStr) => {
            const hour = parseInt(hourStr, 10);
            const minute = parseInt(minStr, 10);
            const parts = [];
            if (hour === 0) {
                parts.push('영 시');
            } else if (hour <= 12) {
                parts.push(`${koreanNativeModifier(hour)} 시`);
            } else {
                parts.push(`${koreanSinoNumber(hour)} 시`);
            }
            if (minute > 0) {
                parts.push(`${koreanSinoNumber(minute)} 분`);
            }
            if (secStr !== undefined) {
                const second = parseInt(secStr, 10);
                if (second > 0) {
                    parts.push(`${koreanSinoNumber(second)} 초`);
                }
            }
            return parts.join(' ');
        });
    }

    function normalizeKoreanCounters(text) {
        const raw = String(text || '');
        if (!raw) return '';
        return raw.replace(KO_COUNTER_RE, (match, numStr, unit) => {
            const num = parseInt(numStr, 10);
            if (unit === '시' && num > 12) return match;
            const word = koreanNativeModifier(num);
            if (!word) return match;
            return `${word} ${unit}`;
        });
    }

    function preprocessKoreanText(text) {
        const raw = String(text || '');
        if (!raw) return '';
        // 1. Korean time conversion (before ':' is silenced)
        let out = normalizeKoreanTimes(raw);
        // 2. Korean native counter conversion (after time conversion)
        out = normalizeKoreanCounters(out);
        // 3. Silence undefined special characters
        out = out.replace(KO_SILENT_SYMBOL_RE, ' ');
        // 4. Normalize whitespace and punctuation spacing
        out = out.replace(/\s+/g, ' ').trim();
        out = out.replace(KO_SPACE_BEFORE_PUNCT_RE, '$1');
        return out;
    }

    class PhononOnDeviceRuntime {
        constructor() {
            this.modulePromise = null;
            this.instance = null;
            this.loadedKey = null;
            this.loadedVoiceNames = new Set();
            this.activeSpeech = null;
            this.activeAbort = null;
            this.activeDevice = 'cpu';
            this.run = 0;
        }

        supported() {
            return typeof window !== 'undefined' &&
                typeof Worker !== 'undefined' &&
                typeof WebAssembly !== 'undefined' &&
                Boolean(window.AudioContext || window.webkitAudioContext);
        }

        async loadModule() {
            if (!this.modulePromise) {
                const baseUrl = (typeof document !== 'undefined' && document.baseURI)
                    ? document.baseURI
                    : (typeof window !== 'undefined' ? window.location.href : 'http://localhost/');
                const modUrl = new URL('vendor/phonon-tts/index.js', baseUrl).href;
                this.modulePromise = import(modUrl);
            }
            return this.modulePromise;
        }

        cancel() {
            this.run += 1;
            if (this.activeAbort) {
                try {
                    this.activeAbort.abort();
                } catch {
                    // Ignore abort errors
                }
                this.activeAbort = null;
            }
            if (this.activeSpeech?.cancel) {
                try {
                    this.activeSpeech.cancel();
                } catch {
                    // Ignore cancel errors
                }
            }
            this.activeSpeech = null;
            if (global.DKSTSupertonic3?.cancelSupertonic3Speech) {
                global.DKSTSupertonic3.cancelSupertonic3Speech();
            }
        }

        dispose() {
            this.cancel();
            if (this.instance?.dispose) {
                try {
                    this.instance.dispose();
                } catch {
                    // Ignore dispose errors
                }
            }
            this.instance = null;
            this.loadedKey = null;
        }

        async ensureLoaded(lang, device, speed, onProgress, requestedVoice = 'default') {
            const normLang = normalizePhononLang(lang);
            const normDevice = normalizePhononDevice(device);
            const delta = speedToDurationDelta(speed);
            const key = `${normLang}|${normDevice}|${delta}`;
            const voiceNeeded = String(requestedVoice || 'default').trim() || 'default';
            if (this.instance && this.loadedKey === key && (voiceNeeded === 'default' || this.loadedVoiceNames.has(voiceNeeded))) {
                return this.instance;
            }

            const statusRes = await fetch('/api/tts/phonon/status', { credentials: 'include', cache: 'no-store' });
            if (!statusRes.ok) {
                throw new Error(`Failed to query Phonon model status (${statusRes.status})`);
            }
            const statusData = await statusRes.json();
            const langInfo = statusData?.languages?.[normLang];
            if (!langInfo?.installed) {
                throw new Error(`Phonon 40M (${normLang.toUpperCase()}) is not installed. Download it in Model Manager first.`);
            }

            const voices = {
                default: `${langInfo.modelBase}default-voice.safetensors`,
            };
            const baseVoices = statusData.voicesBase || '/__tts-model/phonon/voices/';
            for (const preset of (langInfo.voices || [])) {
                if (preset?.name && preset?.filename) {
                    const rel = String(preset.filename).replace(/^voices\//, '');
                    voices[preset.name] = `${baseVoices}${rel}`;
                }
            }

            const modelSpec = {
                config: `${langInfo.modelBase}config.json`,
                tokenizer: `${langInfo.modelBase}tokenizer.json`,
                weights: { q8: `${langInfo.modelBase}model.q8.gguf` },
                voices,
                defaultVoice: 'default',
            };

            if (this.instance?.dispose) {
                try {
                    this.instance.dispose();
                } catch {
                    // Ignore dispose error
                }
                this.instance = null;
                this.loadedKey = null;
            }

            const { PhononTTS } = await this.loadModule();
            const loadOptions = {
                model: modelSpec,
                lang: normLang,
                quant: 'q8',
                device: normDevice,
                cache: true,
                onProgress: (p) => {
                    if (!onProgress) return;
                    const fraction = (p && p.total && p.total > 0) ? Math.min(1, p.loaded / p.total) : null;
                    onProgress({
                        phase: p?.cached ? 'restoring' : 'downloading',
                        fraction,
                        file: p?.file || '',
                    });
                },
            };
            if (delta !== 0) {
                loadOptions.conditions = { duration_delta: delta };
            }

            let tts;
            try {
                tts = await PhononTTS.load(loadOptions);
            } catch (err) {
                if (loadOptions.conditions) {
                    delete loadOptions.conditions;
                    tts = await PhononTTS.load(loadOptions);
                } else {
                    throw err;
                }
            }
            this.instance = tts;
            this.loadedKey = key;
            this.loadedVoiceNames = new Set(Object.keys(voices));
            this.activeDevice = tts.device || normDevice;
            return tts;
        }

        async speak(chunks, options = {}) {
            if (!this.supported()) {
                throw new Error('Phonon 40M On-Device is unavailable in this browser.');
            }
            const isStreamingChunk = !!options.isStreaming;
            if (!isStreamingChunk) {
                this.cancel();
            }
            const run = this.run;
            if (global.DKSTSupertonic3?.unlockSupertonic3Audio) {
                await global.DKSTSupertonic3.unlockSupertonic3Audio();
            }
            const tts = await this.ensureLoaded(
                options.language || 'ko',
                options.device || 'auto',
                options.speed || 1.0,
                options.onPreparationProgress,
                options.voice || 'default'
            );
            if (run !== this.run) return;
            options.onPreparationProgress?.(null);

            const audioCtx = global.DKSTSupertonic3?.getSupertonic3AudioContext?.();
            if (!audioCtx) {
                throw new Error('Web Audio API is unavailable.');
            }

            const sampleRate = tts.sampleRate || 24000;
            const voice = options.voice || 'default';
            const normLang = normalizePhononLang(options.language || 'ko');
            const playable = chunks
                .map((c) => {
                    const trimmed = String(c || '').trim();
                    return normLang === 'ko' ? preprocessKoreanText(trimmed) : trimmed;
                })
                .filter(Boolean);
            let finalPlayback = Promise.resolve();

            for (let index = 0; index < playable.length; index += 1) {
                if (run !== this.run) break;
                const chunk = playable[index];
                const controller = typeof AbortController === 'function' ? new AbortController() : null;
                this.activeAbort = controller;
                const stream = tts.stream(chunk, {
                    voice,
                    signal: controller?.signal,
                });
                this.activeSpeech = stream;

                for await (const pcm of stream) {
                    if (run !== this.run) break;
                    if (!pcm || !pcm.length) continue;
                    const buffer = audioCtx.createBuffer(1, pcm.length, sampleRate);
                    buffer.getChannelData(0).set(pcm);
                    finalPlayback = global.DKSTSupertonic3.scheduleSupertonic3AudioBuffer(buffer, 0);
                }

                try {
                    await stream.done;
                } catch {
                    // Ignore cancellation errors
                }
                this.activeSpeech = null;
                this.activeAbort = null;
            }

            if (!isStreamingChunk && run === this.run) {
                await finalPlayback;
            }
            return { playbackPromise: finalPlayback };
        }
    }

    const defaultRuntime = new PhononOnDeviceRuntime();

    global.DKSTPhononTTS = {
        PHONON_VOICES_BY_LANG,
        PHONON_VOICES_CACHE_NAME,
        formatPhononVoiceLabel,
        buildPhononVoiceOptions,
        getCachedVoicesForLang,
        fetchVoicesByLang,
        syncVoices,
        normalizePhononLang,
        normalizePhononDevice,
        normalizeKoreanTimes,
        normalizeKoreanCounters,
        preprocessKoreanText,
        isSupported: () => defaultRuntime.supported(),
        cancel: () => defaultRuntime.cancel(),
        dispose: () => defaultRuntime.dispose(),
        speak: (chunks, options) => defaultRuntime.speak(chunks, options),
        getActiveDevice: () => defaultRuntime.activeDevice,
    };
})(typeof window !== 'undefined' ? window : globalThis);
