/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTMic(global) {
    /**
     * MicController: Handles STT (Speech to Text) and giant mic UI
     */
    function createMicController(options = {}) {
        const { refs = {}, deps = {} } = options;
        const {
            messageInput = null,
            inlineMicBtn = null,
            giantMicBtn = null,
            micLayoutContainer = null
        } = refs;

        const {
            AppState,
            config,
            t,
            triggerHaptic,
            sendMessage,
            updateSendButtonState,
            updateMessageInputPlaceholder
        } = deps;

        const webkitSpeechRecognition = global.webkitSpeechRecognition || global.SpeechRecognition;

        function updateUIState() {
            const isActive = AppState.input.isSTTActive;
            
            if (giantMicBtn) {
                giantMicBtn.classList.toggle('active', isActive);
            }
            if (inlineMicBtn) {
                inlineMicBtn.classList.toggle('active', isActive);
            }
            if (micLayoutContainer) {
                micLayoutContainer.classList.toggle('active', isActive);
            }
            if (inlineMicBtn) {
                inlineMicBtn.title = isActive
                    ? (t('action.stopGeneration') || 'Stop')
                    : (t('action.voiceInput') || 'Voice Input');
                inlineMicBtn.innerHTML = `<span class="material-icons-round">${isActive ? 'stop' : 'mic'}</span>`;
            }

            if (isActive) {
                if (messageInput) messageInput.classList.add('stt-active');
                startPlaceholderAnimation();
            } else {
                if (messageInput) {
                    messageInput.classList.remove('stt-active', 'stt-speaking', 'stt-busy', 'stt-listening');
                }
                if (giantMicBtn) giantMicBtn.classList.remove('stt-speaking', 'stt-busy');
                if (inlineMicBtn) inlineMicBtn.classList.remove('stt-speaking', 'stt-busy');
                if (micLayoutContainer) micLayoutContainer.classList.remove('stt-speaking', 'stt-busy');
                stopPlaceholderAnimation();
                updateMessageInputPlaceholder?.();
            }
            updateSendButtonState?.();
        }

        function isSpeaking() {
            return !!(AppState.audio?.isPlayingQueue
                || AppState.audio?.currentAudio
                || AppState.audio?.streamingTTSActive
                || AppState.audio?.playbackStatus === 'loading'
                || AppState.audio?.playbackStatus === 'playing'
                || global.speechSynthesis?.speaking);
        }

        function getSTTStatusState() {
            if (isSpeaking()) {
                return {
                    state: 'speaking',
                    label: t('input.speaking') || '말하고 있는 중',
                    paused: true
                };
            }
            if (AppState.chat?.isGenerating) {
                return {
                    state: 'processing',
                    label: t('input.processing') || '처리 중',
                    paused: true
                };
            }
            if (processing || AppState.input?.isSTTProcessing) {
                return {
                    state: 'transcribing',
                    label: t('input.transcribing') || '음성 인식 중',
                    paused: true
                };
            }
            return {
                state: 'listening',
                label: t('input.listening') || '듣고 있어요',
                paused: false
            };
        }

        function startPlaceholderAnimation() {
            stopPlaceholderAnimation();
            AppState.input.sttPlaceholderIndex = 0;
            const updatePlaceholder = () => {
                const dots = '.'.repeat((AppState.input.sttPlaceholderIndex % 3) + 1);
                const status = getSTTStatusState();
                const speaking = status.state === 'speaking';
                if (messageInput) {
                    messageInput.classList.toggle('stt-speaking', speaking);
                    messageInput.classList.toggle('stt-busy', status.paused);
                    messageInput.classList.toggle('stt-listening', !status.paused);
                    messageInput.placeholder = `${status.label}${dots}`;
                }
                if (giantMicBtn) {
                    giantMicBtn.classList.toggle('stt-speaking', speaking);
                    giantMicBtn.classList.toggle('stt-busy', status.paused);
                }
                if (inlineMicBtn) {
                    inlineMicBtn.classList.toggle('stt-speaking', speaking);
                    inlineMicBtn.classList.toggle('stt-busy', status.paused);
                }
                if (micLayoutContainer) {
                    micLayoutContainer.classList.toggle('stt-speaking', speaking);
                    micLayoutContainer.classList.toggle('stt-busy', status.paused);
                }
                AppState.input.sttPlaceholderIndex++;
            };
            updatePlaceholder();
            AppState.input.sttPlaceholderTimer = global.setInterval(updatePlaceholder, 500);
        }

        function stopPlaceholderAnimation() {
            if (AppState.input.sttPlaceholderTimer) {
                global.clearInterval(AppState.input.sttPlaceholderTimer);
                AppState.input.sttPlaceholderTimer = null;
            }
        }

        function toggle() {
            if (AppState.input.isSTTActive) {
                stop();
            } else {
                start();
            }
        }

        let session = 0;
        let resumeTimer = null;
        let localCapture = null;
        let requestController = null;
        let previewController = null;
        let processing = false;
        let browserHasText = false;
        const localSessionId = `web-stt-${Math.random().toString(36).slice(2, 10)}`;

        const SERVER_STT_ENGINES = {
            local: { engine: 'whisper', label: 'Whisper', expectedModelId: null },
            'qwen3-asr': { engine: 'qwen3-asr', label: 'Qwen3-ASR', expectedModelId: 'qwen3-asr-0.6b-mlx' },
            'cohere-transcribe-2.0-nano': { engine: 'cohere-transcribe-2.0-nano', label: 'Cohere Transcribe 2.0 Nano', expectedModelId: 'cohere-transcribe-2.0-nano' },
            'cohere-transcribe-2.0': { engine: 'cohere-transcribe-2.0', label: 'Cohere Transcribe 2.0', expectedModelId: 'cohere-transcribe-2.0' }
        };
        const isCohereEngine = engine => engine === 'cohere-transcribe-2.0-nano' || engine === 'cohere-transcribe-2.0';
        const usesServerSTT = () => Object.prototype.hasOwnProperty.call(SERVER_STT_ENGINES, config.sttMethod);
        const cohereTranscriptMode = () => (config.sttTranscriptMode === 'verbatim' ? 'verbatim' : 'clean');

        function isBusy() {
            return !!(AppState.chat?.isGenerating || isSpeaking());
        }

        const IMA_INDEX_TABLE = new Int8Array([-1, -1, -1, -1, 2, 4, 6, 8, -1, -1, -1, -1, 2, 4, 6, 8]);
        const IMA_STEP_TABLE = new Int16Array([
            7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45,
            50, 55, 60, 66, 73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307,
            337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066,
            2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899,
            15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767
        ]);

        function bytesToBase64(bytes) {
            let binary = '';
            for (let i = 0; i < bytes.length; i += 8192) {
                binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
            }
            return global.btoa(binary);
        }

        function encodeIMAADPCMFromInt16(audio) {
            const samples = audio.length;
            if (samples === 0) return new Uint8Array(0);
            const first = audio[0];
            const nibbles = samples - 1;
            const out = new Uint8Array(4 + ((nibbles + 1) >> 1));
            const outView = new DataView(out.buffer);
            outView.setInt16(0, first, true);
            out[2] = 0;
            out[3] = (nibbles & 1) ? 1 : 0;
            let predictor = first;
            let index = 0;
            for (let i = 0; i < nibbles; i++) {
                const sample = audio[i + 1];
                let step = IMA_STEP_TABLE[index];
                let diff = sample - predictor;
                let code = 0;
                if (diff < 0) { code = 8; diff = -diff; }
                let vpdiff = step >> 3;
                if (diff >= step) { code |= 4; diff -= step; vpdiff += step; }
                step >>= 1;
                if (diff >= step) { code |= 2; diff -= step; vpdiff += step; }
                step >>= 1;
                if (diff >= step) { code |= 1; vpdiff += step; }
                predictor = (code & 8) ? predictor - vpdiff : predictor + vpdiff;
                if (predictor > 32767) predictor = 32767;
                else if (predictor < -32768) predictor = -32768;
                index += IMA_INDEX_TABLE[code];
                if (index < 0) index = 0;
                else if (index > 88) index = 88;
                const byteIdx = 4 + (i >> 1);
                if ((i & 1) === 0) out[byteIdx] = code & 0x0f;
                else out[byteIdx] |= (code & 0x0f) << 4;
            }
            return out;
        }

        function encodeSTTAudio(audio) {
            if (config.sttAudioCodec === 'adpcm') {
                return { audio: bytesToBase64(encodeIMAADPCMFromInt16(audio)), format: 'adpcm' };
            }
            const bytes = new Uint8Array(audio.length * 2);
            const view = new DataView(bytes.buffer);
            audio.forEach((sample, i) => view.setInt16(i * 2, sample, true));
            return { audio: bytesToBase64(bytes), format: 'pcm' };
        }

        function isCurrent(id) {
            return session === id && AppState.input.isSTTActive;
        }

        function reportError(error) {
            console.warn('[STT]', error);
            stop({ suppressAutoSend: true, forceAbort: true });
            global.alert(error?.name === 'NotAllowedError'
                ? t('error.micPermission')
                : `${t('error.sttFailed')}: ${error.message || error}`);
        }

        function scheduleListen(id) {
            if (!isCurrent(id)) return;
            global.clearTimeout(resumeTimer);
            resumeTimer = global.setTimeout(() => {
                if (!isCurrent(id)) return;
                if (isBusy() || processing) return scheduleListen(id);
                if (usesServerSTT()) {
                    if (!localCapture) startLocal(id).catch(error => {
                        if (isCurrent(id)) reportError(error);
                    });
                } else startBrowser(id);
            }, 400);
        }

        async function acceptTranscript(text, id, options = {}) {
            if (!isCurrent(id)) return;
            // Never accept or auto-send transcripts captured while TTS is speaking (echo guard).
            if (isSpeaking()) {
                if (config.sttContinuous && isCurrent(id)) scheduleListen(id);
                return;
            }
            text = String(text || '').trim();
            if (messageInput) {
                if (typeof options.baseText === 'string') {
                    const combined = [options.baseText.trim(), text].filter(Boolean).join(' ');
                    if (text || messageInput.value !== combined) {
                        messageInput.value = combined;
                        messageInput.dispatchEvent(new Event('input', { bubbles: true }));
                        updateSendButtonState?.();
                    }
                } else if (text) {
                    const current = messageInput.value.trim();
                    messageInput.value = current ? `${current} ${text}` : text;
                    messageInput.dispatchEvent(new Event('input', { bubbles: true }));
                    updateSendButtonState?.();
                }
            }
            if (!config.sttContinuous) stop();
            if (text && !AppState.input.sttSuppressAutoSend) {
                await sendMessage?.({ fromVoiceInput: true });
            }
            if (config.sttContinuous && isCurrent(id)) scheduleListen(id);
        }

        function start() {
            if (AppState.input.isSTTActive) return;
            if (!usesServerSTT() && !webkitSpeechRecognition) {
                global.alert(t('error.sttNotSupported'));
                return;
            }
            triggerHaptic?.('light');
            AppState.input.sttSuppressAutoSend = false;
            AppState.input.isSTTActive = true;
            const id = ++session;
            updateUIState();
            if (isBusy()) {
                if (config.sttContinuous) {
                    scheduleListen(id);
                } else {
                    stop({ suppressAutoSend: true, forceAbort: true });
                }
                return;
            }
            if (usesServerSTT()) {
                startLocal(id).catch(error => { if (isCurrent(id)) reportError(error); });
            } else startBrowser(id);
        }

        function startBrowser(id) {
            if (!isCurrent(id)) return;
            const recognition = new webkitSpeechRecognition();
            const recognitionLangs = {
                ar: 'ar-SA',
                bg: 'bg-BG',
                cs: 'cs-CZ',
                da: 'da-DK',
                de: 'de-DE',
                el: 'el-GR',
                en: 'en-US',
                es: 'es-ES',
                et: 'et-EE',
                fi: 'fi-FI',
                fr: 'fr-FR',
                hi: 'hi-IN',
                hr: 'hr-HR',
                hu: 'hu-HU',
                id: 'id-ID',
                it: 'it-IT',
                ja: 'ja-JP',
                ko: 'ko-KR',
                lt: 'lt-LT',
                lv: 'lv-LV',
                nl: 'nl-NL',
                pl: 'pl-PL',
                pt: 'pt-PT',
                ro: 'ro-RO',
                ru: 'ru-RU',
                sk: 'sk-SK',
                sl: 'sl-SI',
                sv: 'sv-SE',
                tr: 'tr-TR',
                uk: 'uk-UA',
                vi: 'vi-VN',
            };
            recognition.lang = recognitionLangs[config.ttsLang] || 'en-US';
            recognition.continuous = false;
            recognition.interimResults = true;
            browserHasText = false;
            let browserCommittedText = messageInput?.value.trim() || '';
            let failed = false;
            let paused = false;
            const pauseTimer = global.setInterval(() => {
                if (isCurrent(id) && isBusy()) {
                    paused = true;
                    recognition.abort();
                }
            }, 100);
            recognition.onresult = (event) => {
                if (!isCurrent(id) || paused || isBusy()) return;
                let finalText = '';
                let interimText = '';
                for (let i = event.resultIndex; i < event.results.length; i++) {
                    const part = String(event.results[i]?.[0]?.transcript || '');
                    if (event.results[i].isFinal) finalText += part;
                    else interimText += part;
                }
                const trimmedFinal = finalText.trim();
                const trimmedInterim = interimText.trim();
                if (trimmedFinal) {
                    browserCommittedText = browserCommittedText
                        ? `${browserCommittedText} ${trimmedFinal}`
                        : trimmedFinal;
                    browserHasText = true;
                }
                if ((trimmedFinal || trimmedInterim) && messageInput) {
                    messageInput.value = [browserCommittedText, trimmedInterim].filter(Boolean).join(' ');
                    messageInput.dispatchEvent(new Event('input', { bubbles: true }));
                    updateSendButtonState?.();
                }
            };
            recognition.onerror = (event) => {
                if (!isCurrent(id) || paused || event.error === 'aborted') return;
                if (event.error === 'no-speech' && config.sttContinuous) return;
                failed = true;
                const error = new Error(event.error);
                if (event.error === 'not-allowed' || event.error === 'service-not-allowed') error.name = 'NotAllowedError';
                reportError(error);
            };
            recognition.onend = async () => {
                global.clearInterval(pauseTimer);
                if (AppState.input.recognition === recognition) AppState.input.recognition = null;
                if (!isCurrent(id) || failed) return;
                if (isSpeaking()) {
                    browserHasText = false;
                    if (config.sttContinuous && isCurrent(id)) scheduleListen(id);
                    else stop({ suppressAutoSend: true, forceAbort: true });
                    return;
                }
                if (messageInput && browserHasText) {
                    messageInput.value = browserCommittedText;
                }
                const shouldSend = browserHasText && !paused && !isSpeaking() && !AppState.input.sttSuppressAutoSend;
                browserHasText = false;
                if (!config.sttContinuous) stop();
                try {
                    if (shouldSend && messageInput?.value.trim()) await sendMessage?.({ fromVoiceInput: true });
                    if (config.sttContinuous && isCurrent(id)) scheduleListen(id);
                } catch (error) { if (isCurrent(id)) reportError(error); }
            };
            AppState.input.recognition = recognition;
            try { recognition.start(); }
            catch (error) {
                global.clearInterval(pauseTimer);
                reportError(error);
            }
        }

        function releaseCapture() {
            if (!localCapture) return;
            const capture = localCapture;
            localCapture = null;
            capture.processor.onaudioprocess = null;
            capture.processor.disconnect();
            capture.source.disconnect();
            capture.stream.getTracks().forEach(track => track.stop());
            capture.context.close().catch(() => {});
        }

        async function startLocal(id) {
            if (!global.navigator.mediaDevices?.getUserMedia || !(global.AudioContext || global.webkitAudioContext)) {
                throw new Error(t('error.sttSecureContext'));
            }
            // Resume audio in the microphone button's user gesture, before awaiting permission/status.
            const AudioContext = global.AudioContext || global.webkitAudioContext;
            const context = new AudioContext({ sampleRate: 16000 });
            const engineMeta = SERVER_STT_ENGINES[config.sttMethod] || SERVER_STT_ENGINES.local;
            const engine = engineMeta.engine;
            let stream;
            try {
                await context.resume();
                const statusQuery = engine === 'whisper' ? '' : `?engine=${encodeURIComponent(engine)}`;
                const statusResponse = await global.fetch('/api/stt/status' + statusQuery, { credentials: 'same-origin' });
                if (!statusResponse.ok) throw new Error(await statusResponse.text());
                const status = await statusResponse.json();
                if (engine === 'qwen3-asr' && (status.modelId !== 'qwen3-asr-0.6b-mlx' || status.status === 'unsupported')) {
                    throw new Error(t('error.qwenSTTUnsupported'));
                }
                if (engineMeta.expectedModelId && status.modelId !== engineMeta.expectedModelId) {
                    throw new Error(`${engineMeta.label}: ${t('error.sttModelMissing')}`);
                }
                if (status.status !== 'ready') throw new Error(`${engineMeta.label}: ${t('error.sttModelMissing')}`);
                if (!isCurrent(id)) { await context.close(); return; }
                stream = await global.navigator.mediaDevices.getUserMedia({
                    audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true }
                });
                if (!isCurrent(id)) {
                    stream.getTracks().forEach(track => track.stop());
                    await context.close();
                    return;
                }
                const source = context.createMediaStreamSource(stream);
                const processor = context.createScriptProcessor(4096, 1, 1);
                localCapture = { stream, context, source, processor };
                let chunks = [], samples = 0, silent = 0, voiced = 0;
                let preRoll = [];
                let segmentCounter = 0;
                let currentSegmentId = '';
                let previewRevision = 0;
                let previewInFlight = false;
                let lastPreviewSamples = 0;
                let localBaseText = '';
                const reset = () => {
                    chunks = [];
                    samples = 0;
                    silent = 0;
                    voiced = 0;
                    preRoll = [];
                    currentSegmentId = '';
                    previewRevision = 0;
                    lastPreviewSamples = 0;
                    localBaseText = '';
                };
                const requestPreview = async (audioSnapshot, segId, rev, baseText) => {
                    previewInFlight = true;
                    const controller = new AbortController();
                    previewController = controller;
                    try {
                        const encoded = encodeSTTAudio(audioSnapshot);
                        const response = await global.fetch('/api/stt/preview', {
                            method: 'POST', credentials: 'same-origin', signal: controller.signal,
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({
                                engine, fallback: false, audio: encoded.audio,
                                format: encoded.format, sampleRate: 16000,
                                language: config.ttsLang || 'ko', speechFilter: 'strict',
                                ...(isCohereEngine(engine) ? { transcriptMode: cohereTranscriptMode() } : {}),
                                sessionId: localSessionId, segmentId: segId, revision: rev
                            })
                        });
                        if (!response.ok || !isCurrent(id) || processing || segId !== currentSegmentId) return;
                        const result = await response.json();
                        const previewText = String(result?.rejected ? '' : (result?.text || '')).trim();
                        if (previewText && messageInput && isCurrent(id) && !processing && segId === currentSegmentId) {
                            messageInput.value = baseText ? `${baseText} ${previewText}` : previewText;
                            messageInput.dispatchEvent(new Event('input', { bubbles: true }));
                            updateSendButtonState?.();
                        }
                    } catch (_) {
                        // Preview is best-effort; final /api/stt/transcribe remains authoritative.
                    } finally {
                        if (previewController === controller) previewController = null;
                        previewInFlight = false;
                    }
                };
                processor.onaudioprocess = event => {
                    if (!isCurrent(id) || processing || isBusy()) { reset(); return; }
                    const input = event.inputBuffer.getChannelData(0);
                    const ratio = context.sampleRate / 16000;
                    const pcm = new Int16Array(Math.floor(input.length / ratio));
                    let energy = 0;
                    for (let i = 0; i < pcm.length; i++) {
                        const sample = Math.max(-1, Math.min(1, input[Math.min(input.length - 1, Math.floor(i * ratio))]));
                        energy += sample * sample;
                        pcm[i] = sample < 0 ? sample * 32768 : sample * 32767;
                    }
                    const speech = Math.sqrt(energy / pcm.length) > 0.012;
                    if (!samples && !speech) {
                        preRoll.push(pcm);
                        if (preRoll.length > 2) preRoll.shift();
                        return;
                    }
                    if (!samples) {
                        currentSegmentId = `seg-${id}-${++segmentCounter}`;
                        localBaseText = messageInput?.value.trim() || '';
                        chunks.push(...preRoll);
                        samples += preRoll.reduce((n, chunk) => n + chunk.length, 0);
                        preRoll = [];
                    }
                    chunks.push(pcm);
                    samples += pcm.length;
                    if (speech) { voiced += pcm.length; silent = 0; }
                    else silent += pcm.length;
                    if (samples >= 25 * 16000 || silent >= 0.9 * 16000) {
                        if (voiced < 0.25 * 16000) { reset(); return; }
                        const audio = new Int16Array(samples);
                        let offset = 0;
                        for (const chunk of chunks) { audio.set(chunk, offset); offset += chunk.length; }
                        const baseText = localBaseText;
                        previewController?.abort();
                        previewController = null;
                        reset();
                        transcribe(audio, id, engine, baseText).catch(error => { if (isCurrent(id)) reportError(error); });
                        return;
                    }
                    if (voiced >= 0.8 * 16000 && !previewInFlight && samples - lastPreviewSamples >= 16000) {
                        lastPreviewSamples = samples;
                        const snapshot = new Int16Array(samples);
                        let offset = 0;
                        for (const chunk of chunks) { snapshot.set(chunk, offset); offset += chunk.length; }
                        requestPreview(snapshot, currentSegmentId, ++previewRevision, localBaseText);
                    }
                };
                source.connect(processor);
                processor.connect(context.destination);
            } catch (error) {
                stream?.getTracks().forEach(track => track.stop());
                if (context.state !== 'closed') await context.close();
                throw error;
            }
        }

        async function transcribe(audio, id, engine, baseText = '') {
            processing = true;
            AppState.input.isSTTProcessing = true;
            if (!config.sttContinuous) releaseCapture();
            const controller = new AbortController();
            requestController = controller;
            try {
                const encoded = encodeSTTAudio(audio);
                const response = await global.fetch('/api/stt/transcribe', {
                    method: 'POST', credentials: 'same-origin', signal: controller.signal,
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                        engine, fallback: false, audio: encoded.audio, format: encoded.format, sampleRate: 16000,
                        language: config.ttsLang || 'ko', speechFilter: 'strict',
                        ...(isCohereEngine(engine) ? { transcriptMode: cohereTranscriptMode() } : {})
                    })
                });
                if (!response.ok) throw new Error(await response.text());
                const result = await response.json();
                await acceptTranscript(result.rejected ? '' : result.text, id, { baseText });
            } finally {
                if (requestController === controller) {
                    requestController = null;
                    processing = false;
                    AppState.input.isSTTProcessing = false;
                }
            }
        }

        function stop(options = {}) {
            const shouldSend = !options.suppressAutoSend && !options.forceAbort
                && browserHasText && !!messageInput?.value.trim();
            AppState.input.sttSuppressAutoSend = options.suppressAutoSend === true;
            ++session;
            global.clearTimeout(resumeTimer);
            resumeTimer = null;
            previewController?.abort();
            previewController = null;
            requestController?.abort();
            requestController = null;
            processing = false;
            AppState.input.isSTTProcessing = false;
            releaseCapture();
            const recognition = AppState.input.recognition;
            AppState.input.recognition = null;
            browserHasText = false;
            AppState.input.isSTTActive = false;
            if (recognition) {
                try { recognition.abort(); } catch (_) {}
            }
            updateUIState();
            if (shouldSend) Promise.resolve(sendMessage?.({ fromVoiceInput: true })).catch(console.error);
        }

        function updateLayout() {
            const container = micLayoutContainer;
            if (!container) return;
            
            const layout = config.micLayout || 'none';
            
            // Clear all previous layout classes and specific styles
            global.document.body.classList.remove('layout-mic-bottom');
            container.classList.remove('mic-layout-left', 'mic-layout-right', 'mic-layout-bottom', 'mic-layout-inline');
            if (inlineMicBtn) {
                inlineMicBtn.hidden = true;
                inlineMicBtn.classList.remove('is-visible');
            }
            
            if (layout === 'none') {
                container.style.display = 'none';
            } else if (layout === 'inline') {
                container.style.display = 'none';
                if (inlineMicBtn) {
                    inlineMicBtn.hidden = false;
                    inlineMicBtn.classList.add('is-visible');
                }
            } else {
                container.style.display = 'flex';
                container.classList.add(`mic-layout-${layout}`);
                if (layout === 'bottom') {
                    global.document.body.classList.add('layout-mic-bottom');
                }
            }
        }

        return {
            toggle,
            start,
            stop,
            updateLayout
        };
    }

    global.DKSTMic = {
        createMicController
    };
})(window);
