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

    class PhononOnDeviceRuntime {
        constructor() {
            this.modulePromise = null;
            this.instance = null;
            this.loadedKey = null;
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

        async ensureLoaded(lang, device, speed, onProgress) {
            const normLang = normalizePhononLang(lang);
            const normDevice = normalizePhononDevice(device);
            const delta = speedToDurationDelta(speed);
            const key = `${normLang}|${normDevice}|${delta}`;
            if (this.instance && this.loadedKey === key) {
                return this.instance;
            }

            const statusRes = await fetch('/api/tts/phonon/status', { credentials: 'include' });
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
                options.onPreparationProgress
            );
            if (run !== this.run) return;
            options.onPreparationProgress?.(null);

            const audioCtx = global.DKSTSupertonic3?.getSupertonic3AudioContext?.();
            if (!audioCtx) {
                throw new Error('Web Audio API is unavailable.');
            }

            const sampleRate = tts.sampleRate || 24000;
            const voice = options.voice || 'default';
            const playable = chunks.map((c) => String(c || '').trim()).filter(Boolean);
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
        normalizePhononLang,
        normalizePhononDevice,
        isSupported: () => defaultRuntime.supported(),
        cancel: () => defaultRuntime.cancel(),
        dispose: () => defaultRuntime.dispose(),
        speak: (chunks, options) => defaultRuntime.speak(chunks, options),
        getActiveDevice: () => defaultRuntime.activeDevice,
    };
})(typeof window !== 'undefined' ? window : globalThis);
