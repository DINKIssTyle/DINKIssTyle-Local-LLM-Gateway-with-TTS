/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 * High-performance TTS Pipeline with Supertonic 3 (Server / On-Device WebGPU & WASM / OS)
 */

(function attachDKSTTTS(global) {
    function createTTSController(options = {}) {
        const { refs = {}, deps = {} } = options;
        const {
            osTTSVoiceSelect = null
        } = refs;
        const {
            getActiveStreamingMessageId,
            config,
            escapeAttr,
            escapeHtml,
            getSpeakableTextFromMarkdownHost,
            getPlaybackState,
            onDetachCurrentAudioPlaybackListeners,
            onSetAssistantActionBarReady,
            onSyncCurrentAudioButtonUI,
            onSyncWakeLock,
            setPlaybackState,
            t
        } = deps;

        let osTTSVoices = [];
        let osTTSVoicesReady = false;
        let activeTTSSessionId = 0;
        let ttsRequestSeq = 0;
        const ttsClientId = `web-${Math.random().toString(36).slice(2, 10)}`;
        let activeServerAbortController = null;
        let fallbackAudioContext = null;
        let lastPreparationToastAt = 0;
        let lastPreparationToastStage = '';
        let streamingCommittedIndex = 0;
        let streamingChunks = [];
        let isStreamingPlaying = false;
        let streamingElementId = null;

        function normalizeTTSSynthesisSpeed(speed) {
            return Math.max(0.7, Math.min(2.0, Number(speed) || 0.9));
        }

        function getConfiguredTTSSynthesisSpeed() {
            return normalizeTTSSynthesisSpeed(config.ttsSpeed);
        }

        function supportsOSTTS() {
            return typeof global.speechSynthesis !== 'undefined'
                && typeof global.SpeechSynthesisUtterance !== 'undefined';
        }

        function getCurrentTTSEngine() {
            if (config.ttsEngine === 'os') return 'os';
            if (config.ttsEngine === 'supertonic-ondevice') return 'supertonic-ondevice';
            if (config.ttsEngine === 'supertonic-mlx') return 'supertonic-mlx';
            if (config.ttsEngine === 'libra-tts') return 'libra-tts';
            if (config.ttsEngine === 'phonon-40m') return 'phonon-40m';
            if (config.ttsEngine === 'phonon-40m-ondevice') return 'phonon-40m-ondevice';
            return 'supertonic'; // default: server
        }

        function unlockAudioContext() {
            if (global.DKSTSupertonic3?.unlockSupertonic3Audio) {
                return global.DKSTSupertonic3.unlockSupertonic3Audio().catch(() => {});
            }
            return Promise.resolve();
        }

        function getServerTTSAudioContext() {
            const shared = global.DKSTSupertonic3?.getSupertonic3AudioContext?.();
            if (shared) return shared;
            if (!fallbackAudioContext) {
                const AudioCtx = global.AudioContext || global.webkitAudioContext;
                if (AudioCtx) {
                    fallbackAudioContext = new AudioCtx({ sampleRate: 44100 });
                }
            }
            return fallbackAudioContext;
        }

        function abortActiveServerTTS() {
            if (activeServerAbortController) {
                try {
                    activeServerAbortController.abort();
                } catch {
                    // Ignore abort error
                }
                activeServerAbortController = null;
            }
        }

        function stripTrailingSourcesForTTS(text) {
            if (!text) return '';
            let raw = String(text);
            if (typeof global.DKSTChatStreaming?.splitAssistantSources === 'function') {
                raw = global.DKSTChatStreaming.splitAssistantSources(raw).bodyText;
            }
            const lines = raw.split('\n');
            const headingRe = /^(?:#{1,6}\s*|\*{1,2}\s*)?(?:검색\s*출처|참고\s*출처|참고\s*자료|출처|sources?|references?)(?:\s*\*{1,2})?\s*:?\s*$/i;
            const itemRe = /^\s*(?:[-*•+]|\d+[.)])\s*(?:\[[^\]]+\]\(\s*https?:\/\/[^)\s]+\s*\)|.*https?:\/\/\S+).*$/i;
            let end = lines.length - 1;
            while (end >= 0 && !lines[end].trim()) end -= 1;
            if (end < 0) return '';
            if (headingRe.test(lines[end].trim())) {
                let cut = end;
                while (cut > 0 && (!lines[cut - 1].trim() || lines[cut - 1].trim() === '---')) cut -= 1;
                return lines.slice(0, cut).join('\n').trim();
            }
            let i = end;
            let count = 0;
            while (i >= 0) {
                const line = lines[i].trim();
                if (!line) {
                    i -= 1;
                    continue;
                }
                if (itemRe.test(line)) {
                    count += 1;
                    i -= 1;
                    continue;
                }
                if (count > 0 && headingRe.test(line)) {
                    let cut = i;
                    while (cut > 0 && (!lines[cut - 1].trim() || lines[cut - 1].trim() === '---')) cut -= 1;
                    return lines.slice(0, cut).join('\n').trim();
                }
                break;
            }
            return raw;
        }

        function cleanTextForTTS(text) {
            if (!text) return '';
            let cleaned = String(text);

            // Remove reasoning before HTML stripping destroys its delimiters.
            // An unfinished reasoning block must stay silent during streaming.
            cleaned = cleaned.replace(/<think\b[^>]*>[\s\S]*?(?:<\/think\s*>|$)/gi, ' ');

            // Never speak trailing source/citation lists.
            cleaned = stripTrailingSourcesForTTS(cleaned);

            // Remove markdown code blocks
            cleaned = cleaned.replace(/```[\s\S]*?```/g, ' ');
            // Remove inline code
            cleaned = cleaned.replace(/`([^`]+)`/g, '$1');
            // Remove markdown images and links
            cleaned = cleaned.replace(/!\[([^\]]*)\]\([^)]*\)/g, ' ');
            cleaned = cleaned.replace(/\[([^\]]+)\]\((?:https?|ftp):\/\/[^)]*\)/gi, (match, label) => {
                if (/^(?:https?:\/\/|www\.|[a-zA-Z0-9-]+\.(?:com|org|net|io|co\.kr|go\.kr|kr|wiki|me))\S*$/i.test(label.trim())) {
                    return ' ';
                }
                return label;
            });
            cleaned = cleaned.replace(/\[([^\]]+)\]\([^)]*\)/g, '$1');
            // Remove any remaining bare URLs
            cleaned = cleaned.replace(/https?:\/\/\S+/gi, ' ');
            // Remove emojis, variation selectors, ZWJ, keycap combining marks, flags, and skin tone modifiers
            cleaned = cleaned.replace(/(?:\p{Regional_Indicator}{2}|\p{Extended_Pictographic}(?:\uFE0F|\uFE0E|\u200D\p{Extended_Pictographic}|[\u{1F3FB}-\u{1F3FF}]|\u20E3)*|[\u2600-\u27BF]\uFE0F?|\u200D|\uFE0F|\uFE0E|\u20E3|[\u{E0020}-\u{E007F}])/gu, ' ');
            // Chat reactions are visual expressions, not speech.
            cleaned = cleaned.replace(/[ㅋㅎㅠㅜ]{2,}/gu, ' ');
            // Omit whole high-precision decimal values (not rounded values).
            // Match dotted numbers as a whole so IPs/versions are never partly removed.
            cleaned = cleaned.replace(/(?<![A-Za-z0-9_.])[+−-]?\d+(?:,\d{3})*(?:\.\d+)+(?:%|[℃℉]|°(?:[CFNSEW])?)?(?![0-9]|\.[0-9])/gu, (number) => {
                const numericPart = number.replace(/(?:%|[℃℉]|°[CFNSEW]?)$/, '');
                return /^[+−-]?\d+(?:,\d{3})*\.\d{2,}$/.test(numericPart) ? ' ' : number;
            });
            // Remove horizontal rules
            cleaned = cleaned.replace(/^\s*([-*_]){3,}\s*$/gm, '\n');
            // Preserve pauses at headings, bullet/numbered list items, and standalone lines
            cleaned = cleaned.replace(/^\s*(?:#{1,6}\s+|>\s*|[-*+•]\s+|\d+[.)]\s+)(.+?)\s*$/gm, (match, content) => {
                const trimmed = String(content || '').trim();
                if (!trimmed) return '';
                return /[.!?。！？,;:…]$/.test(trimmed) ? `${trimmed}\n` : `${trimmed}.\n`;
            });
            // Remove any leftover leading markdown markers
            cleaned = cleaned.replace(/^[#>\s*]+/gm, ' ');
            cleaned = cleaned.replace(/[*_~]{1,3}([^*_~]+)[*_~]{1,3}/g, '$1');
            // Remove HTML tags
            cleaned = cleaned.replace(/<[^>]*>/g, ' ');
            // Ensure remaining multi-line items without trailing punctuation pause between lines
            cleaned = cleaned
                .split(/\r?\n+/)
                .map((line) => line.trim())
                .filter((line) => /[\p{L}\p{N}]/u.test(line))
                .map((line) => (/[.!?。！？,;:…]$/.test(line) ? line : `${line}.`))
                .join('\n');
            // Use Supertonic speech cleaner
            if (global.DKSTSupertonic3?.cleanSpeechText) {
                cleaned = global.DKSTSupertonic3.cleanSpeechText(cleaned);
            }
            return cleaned.trim();
        }

        function updateMediaSessionMetadata(title) {
            if (!('mediaSession' in global.navigator)) return;
            try {
                const MediaMetadataClass = global.MediaMetadata || global.window?.MediaMetadata;
                if (!MediaMetadataClass) return;
                global.navigator.mediaSession.metadata = new MediaMetadataClass({
                    title: String(title || 'TTS Audio').trim().substring(0, 100),
                    artist: 'DKST Chat Supertonic 3',
                    album: 'DKST Voice'
                });
                global.navigator.mediaSession.playbackState = 'playing';
            } catch (e) {
                console.warn('[TTS] Failed to update media session metadata:', e);
            }
        }

        function clearMediaSessionMetadata() {
            if (!('mediaSession' in global.navigator)) return;
            try {
                global.navigator.mediaSession.metadata = null;
                global.navigator.mediaSession.playbackState = 'none';
            } catch (e) {
                console.warn('[TTS] Failed to clear media session metadata:', e);
            }
        }

        function resetAllSpeakButtons(exceptBtn = null) {
            if (!global.document?.querySelectorAll) return;
            global.document.querySelectorAll('.speak-btn.playing, .speak-btn.loading').forEach((btn) => {
                if (exceptBtn && btn === exceptBtn) return;
                const icon = btn.querySelector('.material-icons-round');
                if (icon) icon.textContent = 'volume_up';
                btn.classList.remove('playing', 'loading');
                btn.disabled = false;
            });
        }

        function stopAllAudio() {
            activeTTSSessionId += 1;
            abortActiveServerTTS();
            streamingChunks = [];
            isStreamingPlaying = false;
            streamingCommittedIndex = 0;
            streamingElementId = null;

            if (global.DKSTSupertonic3?.cancelSupertonic3Speech) {
                global.DKSTSupertonic3.cancelSupertonic3Speech();
            }
            if (global.DKSTPhononTTS?.cancel) {
                global.DKSTPhononTTS.cancel();
            }

            if (supportsOSTTS()) {
                try {
                    global.speechSynthesis.cancel();
                } catch {
                    // Ignore cancel error
                }
            }

            const state = getPlaybackState?.() || {};
            const btn = state.currentAudioBtn;
            if (btn) {
                const icon = btn.querySelector('.material-icons-round');
                if (icon) icon.textContent = 'volume_up';
                btn.classList.remove('playing', 'loading');
                btn.disabled = false;
            }
            resetAllSpeakButtons();

            setPlaybackState?.({
                currentAudioBtn: null,
                isPlayingQueue: false,
                streamingTTSActive: false,
                streamingTTSBuffer: '',
                streamingTTSCommittedIndex: 0,
                activeTTSSessionLabel: '',
                playbackStatus: 'idle',
                activeVoiceLabel: '',
                ttsQueue: []
            });

            clearMediaSessionMetadata();
            onSyncCurrentAudioButtonUI?.();
            onSyncWakeLock?.();
        }

        function endTTS(btn, sessionId) {
            const state = getPlaybackState?.() || {};
            if (sessionId && sessionId !== state.ttsSessionId && sessionId !== activeTTSSessionId) {
                return;
            }
            const targetBtn = btn || state.currentAudioBtn;
            if (targetBtn) {
                const icon = targetBtn.querySelector('.material-icons-round');
                if (icon) icon.textContent = 'volume_up';
                targetBtn.classList.remove('playing', 'loading');
                targetBtn.disabled = false;
            }
            resetAllSpeakButtons();
            streamingElementId = null;
            setPlaybackState?.({
                currentAudioBtn: null,
                isPlayingQueue: false,
                streamingTTSActive: false,
                activeTTSSessionLabel: '',
                playbackStatus: 'idle',
                activeVoiceLabel: ''
            });
            clearMediaSessionMetadata();
            onSyncCurrentAudioButtonUI?.();
            onSyncWakeLock?.();
        }

        function showPreparationToast(progress, modelName) {
            if (!progress) return;
            const messages = {
                downloading: ['tts.preparation.downloading', '{model} 모델 다운로드 중…'],
                restoring: ['tts.preparation.restoring', '{model} 캐시 로드 중…'],
                compiling: ['tts.preparation.compiling', '{model} 엔진 준비 중…'],
                runtime: ['tts.preparation.runtime', '{model} 런타임 초기화 중…']
            };
            const message = messages[progress.phase];
            if (!message) return;
            const now = Date.now();
            const stage = `${modelName}:${progress.phase}`;
            if (stage === lastPreparationToastStage && now - lastPreparationToastAt < 1000) return;
            lastPreparationToastAt = now;
            lastPreparationToastStage = stage;

            const translated = t?.(message[0]);
            const template = translated && translated !== message[0] ? translated : message[1];
            const pct = progress.fraction != null ? ` (${Math.round(Math.max(0, Math.min(1, progress.fraction)) * 100)}%)` : '';
            const text = template.replace('{model}', modelName) + pct;
            if (text && global.showToast) {
                global.showToast(text);
            }
        }

        function getActiveVoiceLabel() {
            const engine = getCurrentTTSEngine();
            if (engine === 'os') {
                return getSelectedOSTTSVoice()?.name || 'OS TTS';
            }
            if (engine === 'libra-tts') {
                return `Libra-TTS · ${config.libraVoice || 'nina'}`;
            }
            if (engine === 'phonon-40m') {
                return `Phonon 40M · ${config.phononVoice || 'default'}`;
            }
            if (engine === 'phonon-40m-ondevice') {
                const dev = global.DKSTPhononTTS?.getActiveDevice?.() || config.phononDevice || 'auto';
                return `Phonon 40M (${dev.toUpperCase()}) · ${config.phononVoice || 'default'}`;
            }
            if (engine === 'supertonic-mlx') {
                return `Supertonic MLX · ${config.ttsVoice || 'F1'}`;
            }
            return `Supertonic · ${config.ttsVoice || 'F1'}`;
        }

        async function speakMessage(text, btn = null) {
            const state = getPlaybackState?.() || {};
            if ((state.isPlayingQueue || state.streamingTTSActive) && btn && btn === state.currentAudioBtn) {
                stopAllAudio();
                return;
            }

            stopAllAudio();

            if (!config.enableTTS) {
                if (!btn) return;
                global.alert?.('TTS is unavailable. Check the selected TTS engine in Model Manager or enable TTS in settings.');
                return;
            }

            const cleanText = cleanTextForTTS(text);
            if (!cleanText) return;

            const engine = getCurrentTTSEngine();
            const voiceLabel = getActiveVoiceLabel();
            const sessionId = ++activeTTSSessionId;
            setPlaybackState?.({
                currentAudioBtn: btn,
                isPlayingQueue: true,
                ttsSessionId: sessionId,
                playbackStatus: 'loading',
                activeVoiceLabel: voiceLabel,
                activeTTSSessionLabel: cleanText.substring(0, 120) + (cleanText.length > 120 ? '...' : '')
            });

            if (btn) {
                btn.classList.add('loading');
                const icon = btn.querySelector('.material-icons-round');
                if (icon) icon.textContent = 'hourglass_empty';
                onSyncCurrentAudioButtonUI?.();
            }

            onSyncWakeLock?.();
            updateMediaSessionMetadata(cleanText);

            if (engine === 'os') {
                await speakWithOSTTS(cleanText, btn, sessionId);
                return;
            }

            if (engine === 'supertonic-ondevice') {
                await speakWithOnDeviceSupertonic(cleanText, btn, sessionId);
                return;
            }

            if (engine === 'phonon-40m-ondevice') {
                await speakWithOnDevicePhonon(cleanText, btn, sessionId);
                return;
            }

            // Server-side TTS (Supertonic 3 / MLX / Libra-TTS / Phonon 40M)
            await speakWithServerSupertonic(cleanText, btn, sessionId);
        }

        async function speakWithOnDevicePhonon(cleanText, btn, sessionId, options = {}) {
            const isStreamingChunk = !!options.isStreaming;
            const targetBtn = btn || (getPlaybackState?.() || {}).currentAudioBtn;
            try {
                const chunks = global.DKSTSupertonic3?.chunkSpeechText
                    ? global.DKSTSupertonic3.chunkSpeechText(cleanText, config.ttsLang || 'ko')
                    : [cleanText];

                if (targetBtn) {
                    targetBtn.classList.remove('loading');
                    targetBtn.classList.add('playing');
                    const icon = targetBtn.querySelector('.material-icons-round');
                    if (icon) icon.textContent = 'stop';
                }
                setPlaybackState?.({
                    playbackStatus: 'playing',
                    activeVoiceLabel: getActiveVoiceLabel()
                });

                const result = await global.DKSTPhononTTS.speak(chunks, {
                    voice: config.phononVoice || 'default',
                    device: config.phononDevice || 'auto',
                    speed: getConfiguredTTSSynthesisSpeed(),
                    language: config.ttsLang || 'ko',
                    isStreaming: isStreamingChunk,
                    onPreparationProgress: (progress) => showPreparationToast(progress, 'Phonon 40M')
                });

                if (isStreamingChunk) {
                    return result;
                }
                if (sessionId === activeTTSSessionId) {
                    endTTS(targetBtn, sessionId);
                }
            } catch (err) {
                if (sessionId === activeTTSSessionId) {
                    console.error('[On-device Phonon TTS] synthesis error:', err);
                    global.showToast?.(err?.message || 'Phonon On-Device TTS failed', true);
                    if (!isStreamingChunk) {
                        endTTS(targetBtn, sessionId);
                    }
                }
            }
        }

        async function speakWithOnDeviceSupertonic(cleanText, btn, sessionId, options = {}) {
            const isStreamingChunk = !!options.isStreaming;
            const targetBtn = btn || (getPlaybackState?.() || {}).currentAudioBtn;
            try {
                const chunks = global.DKSTSupertonic3?.chunkSpeechText
                    ? global.DKSTSupertonic3.chunkSpeechText(cleanText, config.ttsLang || 'ko')
                    : [cleanText];

                if (targetBtn) {
                    targetBtn.classList.remove('loading');
                    targetBtn.classList.add('playing');
                    const icon = targetBtn.querySelector('.material-icons-round');
                    if (icon) icon.textContent = 'stop';
                }
                setPlaybackState?.({
                    playbackStatus: 'playing',
                    activeVoiceLabel: getActiveVoiceLabel()
                });

                await global.DKSTSupertonic3.speakSupertonic3(chunks, {
                    voice: config.ttsVoice || 'F1',
                    speed: getConfiguredTTSSynthesisSpeed(),
                    language: config.ttsLang || 'ko',
                    steps: parseInt(config.ttsSteps) || 5,
                    onPreparationProgress: (progress) => showPreparationToast(progress, 'Supertonic 3')
                });

                if (!isStreamingChunk && sessionId === activeTTSSessionId) {
                    endTTS(targetBtn, sessionId);
                }
            } catch (err) {
                if (sessionId === activeTTSSessionId) {
                    console.error('[On-device TTS] Supertonic synthesis error:', err);
                    if (!isStreamingChunk) {
                        endTTS(targetBtn, sessionId);
                    }
                }
            }
        }

        async function speakWithServerSupertonic(cleanText, btn, sessionId, options = {}) {
            const isStreamingChunk = !!options.isStreaming;
            const targetBtn = btn || (getPlaybackState?.() || {}).currentAudioBtn;
            const abortController = activeServerAbortController || (typeof global.AbortController === 'function' ? new global.AbortController() : null);
            if (!isStreamingChunk || !activeServerAbortController) {
                activeServerAbortController = abortController;
            }
            let finalPlayback = Promise.resolve();
            try {
                const chunks = global.DKSTSupertonic3?.chunkSpeechText
                    ? global.DKSTSupertonic3.chunkSpeechText(cleanText, config.ttsLang || 'ko')
                    : [cleanText];

                if (targetBtn) {
                    targetBtn.classList.remove('loading');
                    targetBtn.classList.add('playing');
                    const icon = targetBtn.querySelector('.material-icons-round');
                    if (icon) icon.textContent = 'stop';
                }
                setPlaybackState?.({
                    playbackStatus: 'playing',
                    activeVoiceLabel: getActiveVoiceLabel()
                });

                await unlockAudioContext();
                if (sessionId !== activeTTSSessionId) return finalPlayback;

                const audioCtx = getServerTTSAudioContext();
                if (!audioCtx) {
                    throw new Error('Web Audio API is unavailable.');
                }

                const playableChunks = chunks.map((chunk) => String(chunk || '').trim()).filter(Boolean);
                const engine = getCurrentTTSEngine();
                const fetchAndDecodeChunk = async (chunk) => {
                    const fetchOptions = {
                        method: 'POST',
                        credentials: 'include',
                        headers: {
                            'Content-Type': 'application/json',
                            'X-TTS-Client-ID': ttsClientId,
                            'X-TTS-Session-ID': String(sessionId),
                            'X-TTS-Request-ID': String(++ttsRequestSeq)
                        },
                        body: JSON.stringify({
                            engine,
                            text: chunk,
                            lang: config.ttsLang || 'ko',
                            voiceStyle: config.ttsVoice || 'F1',
                            libraVoice: config.libraVoice || 'nina',
                            libraStyle: config.libraStyle || '',
                            libraPace: config.libraPace || 'normal',
                            phononVoice: config.phononVoice || 'default',
                            speed: getConfiguredTTSSynthesisSpeed(),
                            format: config.ttsFormat || config.ttsAudioFormat || 'mp3',
                            steps: parseInt(config.ttsSteps) || 5,
                            prechunked: true
                        })
                    };
                    if (abortController?.signal) {
                        fetchOptions.signal = abortController.signal;
                    }

                    const res = await fetch('/api/tts', fetchOptions);
                    if (sessionId !== activeTTSSessionId) return { cancelled: true };
                    if (res.status === 409) {
                        // Superseded by a newer TTS session on the server.
                        return { cancelled: true };
                    }
                    if (!res.ok) {
                        let detail = `Server TTS failed (${res.status})`;
                        try {
                            const errBody = await res.json();
                            if (errBody?.message) detail = errBody.message;
                        } catch {
                            // Ignore non-JSON error body
                        }
                        throw new Error(detail);
                    }

                    const arrayBuffer = await res.arrayBuffer();
                    if (sessionId !== activeTTSSessionId) return { cancelled: true };

                    const decodedBuffer = await audioCtx.decodeAudioData(arrayBuffer);
                    if (sessionId !== activeTTSSessionId) return { cancelled: true };
                    return { cancelled: false, decodedBuffer };
                };

                // Prefetch up to 2 chunks ahead so the next AudioBuffer is decoded before
                // the current chunk finishes playing (prevents underrun stutter on CPU ONNX).
                const prefetchWindow = 2;
                const inflight = new Map();
                let nextPrefetchIndex = 0;

                const primePrefetch = () => {
                    while (
                        sessionId === activeTTSSessionId &&
                        nextPrefetchIndex < playableChunks.length &&
                        inflight.size <= prefetchWindow
                    ) {
                        const targetIndex = nextPrefetchIndex;
                        nextPrefetchIndex += 1;
                        const promise = fetchAndDecodeChunk(playableChunks[targetIndex]);
                        // Attach noop catch so unhandled rejections never fire if an earlier chunk aborts.
                        promise.catch(() => {});
                        inflight.set(targetIndex, promise);
                    }
                };

                primePrefetch();

                for (let index = 0; index < playableChunks.length; index += 1) {
                    if (sessionId !== activeTTSSessionId) break;
                    const chunk = playableChunks[index];
                    const promise = inflight.get(index) || fetchAndDecodeChunk(chunk);
                    inflight.delete(index);

                    const result = await promise;
                    if (sessionId !== activeTTSSessionId || result?.cancelled) break;

                    // Keep the lookahead window full while scheduling the current buffer.
                    primePrefetch();

                    const isFinal = !isStreamingChunk && index === playableChunks.length - 1;
                    const pauseSeconds = isFinal ? 0 : (global.DKSTSupertonic3?.boundaryPause?.(chunk) ?? 0.08);

                    if (global.DKSTSupertonic3?.scheduleSupertonic3AudioBuffer) {
                        finalPlayback = global.DKSTSupertonic3.scheduleSupertonic3AudioBuffer(result.decodedBuffer, pauseSeconds);
                    }
                }

                if (isStreamingChunk) {
                    return { playbackPromise: finalPlayback };
                }

                await finalPlayback;

                if (sessionId === activeTTSSessionId) {
                    endTTS(targetBtn, sessionId);
                }
            } catch (err) {
                const isAbort = err?.name === 'AbortError' || abortController?.signal?.aborted;
                if (!isAbort && sessionId === activeTTSSessionId) {
                    console.error('[Server TTS] synthesis error:', err);
                    global.showToast?.(err?.message || 'TTS generation failed', true);
                    if (!isStreamingChunk) {
                        endTTS(targetBtn, sessionId);
                    }
                }
            } finally {
                if (!isStreamingChunk && activeServerAbortController === abortController) {
                    activeServerAbortController = null;
                }
            }
            return { playbackPromise: finalPlayback };
        }

        async function speakWithOSTTS(text, btn, sessionId, options = {}) {
            const isStreamingChunk = !!options.isStreaming;
            const targetBtn = btn || (getPlaybackState?.() || {}).currentAudioBtn;
            if (!supportsOSTTS()) {
                if (targetBtn) global.alert?.(t('setting.osVoice.unavailable') || 'OS TTS unavailable');
                if (!isStreamingChunk) endTTS(targetBtn, sessionId);
                return;
            }

            const chunks = global.DKSTSupertonic3?.chunkSpeechText
                ? global.DKSTSupertonic3.chunkSpeechText(text, 200)
                : [text];

            if (targetBtn) {
                targetBtn.classList.remove('loading');
                targetBtn.classList.add('playing');
                const icon = targetBtn.querySelector('.material-icons-round');
                if (icon) icon.textContent = 'stop';
            }
            setPlaybackState?.({
                playbackStatus: 'playing',
                activeVoiceLabel: getActiveVoiceLabel()
            });

            const osVoice = getSelectedOSTTSVoice();
            const osRate = Math.max(0.1, Math.min(10.0, Number(config.osTtsRate) || 1.0));
            const osPitch = Math.max(0, Math.min(2, Number(config.osTtsPitch) || 1.0));

            for (const chunk of chunks) {
                if (sessionId !== activeTTSSessionId) break;
                await new Promise((resolve) => {
                    const utterance = new global.SpeechSynthesisUtterance(chunk);
                    if (osVoice) utterance.voice = osVoice;
                    utterance.rate = osRate;
                    utterance.pitch = osPitch;
                    utterance.onend = () => resolve();
                    utterance.onerror = (e) => {
                        console.error('[OS TTS] Playback error:', e);
                        resolve();
                    };
                    global.speechSynthesis.speak(utterance);
                });
            }

            if (!isStreamingChunk && sessionId === activeTTSSessionId) {
                endTTS(targetBtn, sessionId);
            }
        }

        function speakMessageFromBtn(btn) {
            const bubble = btn?.closest('.message-inner')?.querySelector('.markdown-body');
            if (bubble) {
                return speakMessage(getSpeakableTextFromMarkdownHost?.(bubble) || '', btn);
            }
            return null;
        }

        // Streaming TTS support
        function initStreamingTTS(elementId = null) {
            stopAllAudio();
            streamingChunks = [];
            isStreamingPlaying = false;
            streamingCommittedIndex = 0;
            const sessionId = ++activeTTSSessionId;
            streamingElementId = elementId || getActiveStreamingMessageId?.() || null;

            let btn = null;
            if (streamingElementId) {
                const el = global.document.getElementById(streamingElementId);
                btn = el?.querySelector('.speak-btn') || null;
            }

            setPlaybackState?.({
                currentAudioBtn: btn,
                streamingTTSActive: true,
                streamingTTSBuffer: '',
                streamingTTSCommittedIndex: 0,
                ttsSessionId: sessionId,
                isPlayingQueue: true,
                playbackStatus: 'loading',
                activeVoiceLabel: getActiveVoiceLabel()
            });
            syncCurrentAudioButtonUI();
            onSyncWakeLock?.();
        }

        function attachStreamingAudioButtonToMessage(msgEl) {
            if (!msgEl) return;
            const state = getPlaybackState?.() || {};
            if (!state.streamingTTSActive && !state.isPlayingQueue) return;

            const targetId = streamingElementId || getActiveStreamingMessageId?.();
            if (targetId && msgEl.id && msgEl.id !== targetId) return;

            const btn = msgEl.querySelector('.speak-btn');
            if (btn && (!state.currentAudioBtn || state.currentAudioBtn !== btn)) {
                setPlaybackState?.({
                    currentAudioBtn: btn
                });
                syncCurrentAudioButtonUI();
            }
        }

        function maskStreamingReasoning(text) {
            // Keep source offsets stable while suppressing reasoning across sentence chunks.
            return String(text || '').replace(/<think\b[^>]*>[\s\S]*?(?:<\/think\s*>|$)/gi,
                (block) => ' '.repeat(block.length));
        }

        function feedStreamingTTS(fullDisplayText) {
            const state = getPlaybackState?.() || {};
            if (!state.streamingTTSActive) return;

            const rawText = maskStreamingReasoning(fullDisplayText);
            if (rawText.length <= streamingCommittedIndex) return;

            const uncommitted = rawText.slice(streamingCommittedIndex);

            // Find all complete sentences in uncommitted text
            // Regex matches sentence ending with ., !, ?, 。, ！, ？, or \n followed by whitespace or string end
            const sentenceBoundaryRegex = /([\s\S]+?[.!?。！？\n])(?:\s+|$)/g;
            let match;
            let lastMatchedEnd = 0;

            while ((match = sentenceBoundaryRegex.exec(uncommitted)) !== null) {
                const rawSentence = match[1];
                // A trailing digit + period may be a decimal still arriving.
                // Wait for more text (or finalization) before committing it to speech.
                if (/\d\.$/.test(rawSentence) && sentenceBoundaryRegex.lastIndex === uncommitted.length) break;
                const clean = cleanTextForTTS(rawSentence);
                if (clean) {
                    pushStreamingChunk(clean);
                }
                lastMatchedEnd = sentenceBoundaryRegex.lastIndex;
            }

            if (lastMatchedEnd > 0) {
                streamingCommittedIndex += lastMatchedEnd;
                setPlaybackState?.({
                    streamingTTSCommittedIndex: streamingCommittedIndex
                });
            }
        }

        function pushStreamingChunk(sentence) {
            streamingChunks.push(sentence);
            if (sentence) {
                setPlaybackState?.({
                    activeTTSSessionLabel: sentence.substring(0, 120) + (sentence.length > 120 ? '...' : '')
                });
            }
            if (!isStreamingPlaying) {
                playStreamingQueue();
            }
        }

        async function playStreamingQueue() {
            if (isStreamingPlaying) return;
            isStreamingPlaying = true;
            const sessionId = activeTTSSessionId;
            let lastScheduledPlayback = Promise.resolve();

            syncCurrentAudioButtonUI();

            while (true) {
                if (sessionId !== activeTTSSessionId) break;
                if (streamingChunks.length === 0) {
                    const state = getPlaybackState?.() || {};
                    if (state.streamingTTSActive) {
                        // Wait briefly for more tokens from the live stream
                        await new Promise((resolve) => global.setTimeout(resolve, 80));
                        continue;
                    }
                    // Streaming ended and all chunks scheduled
                    break;
                }

                const chunk = streamingChunks.shift();
                if (!chunk) continue;

                const engine = getCurrentTTSEngine();
                if (engine === 'os') {
                    await speakWithOSTTS(chunk, null, sessionId, { isStreaming: true });
                } else if (engine === 'supertonic-ondevice') {
                    await speakWithOnDeviceSupertonic(chunk, null, sessionId, { isStreaming: true });
                } else if (engine === 'phonon-40m-ondevice') {
                    const scheduled = await speakWithOnDevicePhonon(chunk, null, sessionId, { isStreaming: true });
                    if (scheduled?.playbackPromise) {
                        lastScheduledPlayback = scheduled.playbackPromise;
                    }
                } else {
                    const scheduled = await speakWithServerSupertonic(chunk, null, sessionId, { isStreaming: true });
                    if (scheduled?.playbackPromise) {
                        lastScheduledPlayback = scheduled.playbackPromise;
                    }
                }
            }

            if (sessionId === activeTTSSessionId) {
                try {
                    await lastScheduledPlayback;
                } catch {
                    // Ignore playback interruption
                }
            }

            isStreamingPlaying = false;
            const finalState = getPlaybackState?.() || {};
            if (sessionId === activeTTSSessionId && !finalState.streamingTTSActive) {
                endTTS(finalState.currentAudioBtn, sessionId);
            }
        }

        function finalizeStreamingTTS(finalDisplayText) {
            const rawText = maskStreamingReasoning(finalDisplayText);
            if (rawText.length > streamingCommittedIndex) {
                const remaining = rawText.slice(streamingCommittedIndex);
                const clean = cleanTextForTTS(remaining);
                if (clean) {
                    pushStreamingChunk(clean);
                }
                streamingCommittedIndex = rawText.length;
            }
            setPlaybackState?.({
                streamingTTSActive: false,
                streamingTTSBuffer: ''
            });
        }

        async function loadVoiceStyles() {
            const select = global.document.getElementById('cfg-tts-voice');
            if (!select) return;

            const voices = global.DKSTSupertonic3?.SUPERTONIC3_VOICES || [
                { id: 'M1', name: 'Alex' },
                { id: 'M2', name: 'James' },
                { id: 'M3', name: 'Robert' },
                { id: 'M4', name: 'Sam' },
                { id: 'M5', name: 'Daniel' },
                { id: 'F1', name: 'Sarah' },
                { id: 'F2', name: 'Lily' },
                { id: 'F3', name: 'Jessica' },
                { id: 'F4', name: 'Olivia' },
                { id: 'F5', name: 'Emily' }
            ];

            select.innerHTML = voices.map((v) => {
                const selected = (v.id === (config.ttsVoice || 'F1')) ? 'selected' : '';
                return `<option value="${escapeAttr(v.id)}" ${selected}>${escapeHtml(v.id)} - ${escapeHtml(v.name)}</option>`;
            }).join('');
        }

        function populateOSTTSVoiceList() {
            if (!osTTSVoiceSelect) return;
            if (!supportsOSTTS()) {
                osTTSVoiceSelect.innerHTML = `<option value="">${escapeHtml(t('setting.osVoice.unavailable') || 'Unavailable')}</option>`;
                return;
            }

            const rawVoices = global.speechSynthesis.getVoices() || [];
            osTTSVoices = rawVoices;
            osTTSVoicesReady = rawVoices.length > 0;

            if (!osTTSVoicesReady) {
                osTTSVoiceSelect.innerHTML = `<option value="">${escapeHtml(t('setting.osVoice.loading') || 'Loading voices...')}</option>`;
                return;
            }

            osTTSVoiceSelect.innerHTML = osTTSVoices.map((voice) => {
                const label = `${voice.name} (${voice.lang})${voice.default ? ' - DEFAULT' : ''}`;
                return `<option value="${escapeAttr(voice.voiceURI || '')}">${escapeHtml(label)}</option>`;
            }).join('');

            const selected = getSelectedOSTTSVoice();
            if (selected?.voiceURI) {
                osTTSVoiceSelect.value = selected.voiceURI;
            }
            syncOSTTSVoiceConfigFromSelection();
        }

        function initOSTTSVoiceLoading() {
            if (!supportsOSTTS()) {
                populateOSTTSVoiceList();
                return;
            }
            populateOSTTSVoiceList();
            if (typeof global.speechSynthesis.onvoiceschanged !== 'undefined') {
                global.speechSynthesis.onvoiceschanged = () => {
                    populateOSTTSVoiceList();
                };
            }
        }

        function getSelectedOSTTSVoice() {
            if (!supportsOSTTS() || !osTTSVoices.length) return null;
            if (config.osTtsVoiceUri) {
                const match = osTTSVoices.find((v) => v.voiceURI === config.osTtsVoiceUri);
                if (match) return match;
            }
            if (config.osTtsVoiceName) {
                const match = osTTSVoices.find((v) => v.name === config.osTtsVoiceName);
                if (match) return match;
            }
            return osTTSVoices[0] || null;
        }

        function syncOSTTSVoiceConfigFromSelection() {
            if (!osTTSVoiceSelect) return;
            const selectedURI = osTTSVoiceSelect.value;
            const selected = osTTSVoices.find((v) => v.voiceURI === selectedURI);
            if (selected) {
                config.osTtsVoiceUri = selected.voiceURI;
                config.osTtsVoiceName = selected.name;
                config.osTtsVoiceLang = selected.lang;
            }
        }

        let phononVoiceRefreshSeq = 0;
        let phononSyncButtonBound = false;

        function setPhononSyncStatus(message, isError = false) {
            const statusEl = global.document?.getElementById?.('phonon-voice-sync-status');
            if (!statusEl) return;
            if (!message) {
                statusEl.textContent = '';
                statusEl.style.display = 'none';
                statusEl.classList.remove('is-error');
                return;
            }
            statusEl.textContent = message;
            statusEl.style.display = 'block';
            statusEl.classList.toggle('is-error', !!isError);
        }

        async function syncPhononVoicesNow() {
            const btn = global.document?.getElementById?.('btn-sync-phonon-voices');
            const select = global.document?.getElementById?.('cfg-phonon-voice');
            if (!global.DKSTPhononTTS?.syncVoices) return;

            if (btn) {
                btn.disabled = true;
                btn.classList.add('is-syncing');
            }
            setPhononSyncStatus(t('setting.phononVoice.syncing', '서버에서 목소리 목록과 파일을 동기화하는 중...'), false);
            try {
                const normLang = global.DKSTPhononTTS.normalizePhononLang?.(config.ttsLang || 'ko') || 'ko';
                const result = await global.DKSTPhononTTS.syncVoices({
                    lang: normLang,
                    cacheAssets: true,
                });
                if (select && result?.voicesByLang?.[normLang]) {
                    renderPhononVoiceSelect(select, result.voicesByLang[normLang], true);
                }
                const count = result?.totalOptions ?? 1;
                const cached = result?.cachedCount ?? 0;
                const doneMsg = cached > 0
                    ? t('setting.phononVoice.syncDoneCached', `목소리 ${count}개 동기화 완료 (오프라인 캐시 ${cached}개)`).replace('{count}', String(count)).replace('{cached}', String(cached))
                    : t('setting.phononVoice.syncDone', `목소리 ${count}개 동기화 완료`).replace('{count}', String(count));
                setPhononSyncStatus(doneMsg, false);
            } catch (err) {
                setPhononSyncStatus(t('setting.phononVoice.syncFailed', '목소리 동기화에 실패했습니다. 서버 연결을 확인해 주세요.'), true);
            } finally {
                if (btn) {
                    btn.disabled = false;
                    btn.classList.remove('is-syncing');
                }
            }
        }

        function bindPhononVoiceSyncButton() {
            if (phononSyncButtonBound) return;
            const btn = global.document?.getElementById?.('btn-sync-phonon-voices');
            if (!btn) return;
            phononSyncButtonBound = true;
            btn.addEventListener('click', () => {
                syncPhononVoicesNow();
            });
        }

        function renderPhononVoiceSelect(select, presets, allowFallbackReset) {
            const current = config.phononVoice || 'default';
            const list = Array.isArray(presets) && presets.length > 0
                ? presets.slice()
                : [{ id: 'default', label: 'Default' }];
            const hasCurrent = list.some((v) => v.id === current);
            if (!hasCurrent && !allowFallbackReset && current !== 'default') {
                list.push({ id: current, label: current });
            }
            const escapeHtml = global.DKSTAppUtils?.escapeHtml || ((s) => String(s ?? ''));
            const escapeAttr = global.DKSTAppUtils?.escapeAttr || ((s) => String(s ?? ''));
            select.innerHTML = list
                .map((v) => `<option value="${escapeAttr(v.id)}">${escapeHtml(v.label)}</option>`)
                .join('');
            select.value = (hasCurrent || !allowFallbackReset) ? current : 'default';
            if (allowFallbackReset) {
                config.phononVoice = select.value;
            }
        }

        function populatePhononVoiceOptions() {
            bindPhononVoiceSyncButton();
            const select = global.document?.getElementById?.('cfg-phonon-voice');
            if (!select) return;
            const normLang = global.DKSTPhononTTS?.normalizePhononLang?.(config.ttsLang || 'ko') || 'ko';
            const initialPresets = global.DKSTPhononTTS?.getCachedVoicesForLang?.(normLang)
                || global.DKSTPhononTTS?.PHONON_VOICES_BY_LANG?.[normLang]
                || [{ id: 'default', label: 'Default' }];
            const hasAsyncFetcher = typeof global.DKSTPhononTTS?.fetchVoicesByLang === 'function';
            renderPhononVoiceSelect(select, initialPresets, !hasAsyncFetcher);

            if (!hasAsyncFetcher) return;
            const seq = ++phononVoiceRefreshSeq;
            global.DKSTPhononTTS.fetchVoicesByLang(true).then((voicesByLang) => {
                if (seq !== phononVoiceRefreshSeq) return;
                const currentSelect = global.document?.getElementById?.('cfg-phonon-voice');
                if (!currentSelect) return;
                const latestLang = global.DKSTPhononTTS?.normalizePhononLang?.(config.ttsLang || 'ko') || 'ko';
                const livePresets = voicesByLang?.[latestLang] || initialPresets;
                renderPhononVoiceSelect(currentSelect, livePresets, true);
            }).catch(() => {});
        }

        function updateTTSSettingsVisibility() {
            const engine = getCurrentTTSEngine();
            const isOS = engine === 'os';
            const isLibra = engine === 'libra-tts';
            const isSupertonicMLX = engine === 'supertonic-mlx';
            const isPhononServer = engine === 'phonon-40m';
            const isPhononOnDevice = engine === 'phonon-40m-ondevice';
            const isPhonon = isPhononServer || isPhononOnDevice;
            const isServerTTS = engine === 'supertonic' || isSupertonicMLX || isLibra || isPhononServer;
            const isServerThreaded = engine === 'supertonic' || isLibra || isPhononServer;
            const isSupertonicVoice = engine === 'supertonic' || engine === 'supertonic-ondevice' || isSupertonicMLX;
            const isSupertonicSpeed = isSupertonicVoice || isPhonon;
            const isSupertonicSteps = isSupertonicVoice;

            const supertonicVoiceIds = [
                'container-tts-supertonic-voice',
                'row-tts-voice'
            ];

            const supertonicSpeedIds = [
                'container-tts-supertonic-speed',
                'row-tts-speed'
            ];

            const supertonicStepIds = [
                'container-tts-supertonic-steps',
                'row-tts-steps'
            ];

            const libraIds = [
                'container-tts-libra-voice',
                'container-tts-libra-style',
                'container-tts-libra-pace'
            ];

            const phononVoiceIds = [
                'container-tts-phonon-voice'
            ];

            const phononDeviceIds = [
                'container-tts-phonon-device'
            ];

            const serverThreadIds = [
                'container-tts-supertonic-threads',
                'row-tts-threads'
            ];

            const serverFormatIds = [
                'container-tts-supertonic-format',
                'row-tts-format'
            ];

            const osIds = [
                'container-tts-os-voice',
                'row-os-voice',
                'container-tts-os-rate',
                'row-os-rate',
                'container-tts-os-pitch',
                'row-os-pitch'
            ];

            supertonicVoiceIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isSupertonicVoice ? 'block' : 'none';
            });

            supertonicSpeedIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isSupertonicSpeed ? 'block' : 'none';
            });

            supertonicStepIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isSupertonicSteps ? 'block' : 'none';
            });

            libraIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isLibra ? 'block' : 'none';
            });

            phononVoiceIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isPhonon ? 'block' : 'none';
            });

            phononDeviceIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isPhononOnDevice ? 'block' : 'none';
            });

            if (isPhonon) {
                populatePhononVoiceOptions();
            }

            serverThreadIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isServerThreaded ? 'block' : 'none';
            });

            serverFormatIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isServerTTS ? 'block' : 'none';
            });

            osIds.forEach((id) => {
                const el = global.document.getElementById(id);
                if (el) el.style.display = isOS ? 'block' : 'none';
            });

            const zhOpt = global.document.getElementById('opt-tts-lang-zh');
            if (zhOpt) {
                zhOpt.hidden = !isLibra;
                zhOpt.disabled = !isLibra;
            }
            const langSelect = global.document.getElementById('cfg-tts-lang');
            if (langSelect && !isLibra && langSelect.value === 'zh') {
                langSelect.value = 'en';
                config.ttsLang = 'en';
            }
        }

        function syncCurrentAudioButtonUI() {
            const state = getPlaybackState?.() || {};
            let btn = state.currentAudioBtn;
            if (!btn && (state.isPlayingQueue || state.streamingTTSActive)) {
                const targetId = streamingElementId || getActiveStreamingMessageId?.();
                if (targetId) {
                    const el = global.document.getElementById(targetId);
                    btn = el?.querySelector('.speak-btn') || null;
                    if (btn) {
                        setPlaybackState?.({ currentAudioBtn: btn });
                    }
                }
            }
            if (!btn) {
                if (!state.isPlayingQueue && !state.streamingTTSActive) {
                    resetAllSpeakButtons();
                }
                return;
            }
            resetAllSpeakButtons(btn);
            const icon = btn.querySelector('.material-icons-round');
            if (state.isPlayingQueue || state.streamingTTSActive) {
                if (icon) icon.textContent = 'stop';
                btn.classList.add('playing');
                btn.classList.remove('loading');
            } else {
                if (icon) icon.textContent = 'volume_up';
                btn.classList.remove('playing', 'loading');
            }
        }

        return {
            attachStreamingAudioButtonToMessage,
            clearMediaSessionMetadata,
            cleanTextForTTS,
            combinePlayableChunks: (chunks) => chunks,
            concatenateWavArrayBuffers: () => new ArrayBuffer(0),
            detectStreamingBoundary: () => false,
            detachCurrentAudioPlaybackListeners: () => {},
            endTTS,
            feedStreamingTTS,
            finalizeStreamingTTS,
            firstChunkPlayedInCurrentSession: () => false,
            getCurrentTTSEngine,
            getSelectedOSTTSVoice,
            getStreamingChunkTargets: () => ({}),
            getVoices: () => osTTSVoices,
            initStreamingTTS,
            initOSTTSVoiceLoading,
            isVoicesReady: () => osTTSVoicesReady,
            loadVoiceStyles,
            populateOSTTSVoiceList,
            prefetchTTSAudio: async () => null,
            processOSTTSQueue: async () => {},
            processTTSQueue: async () => {},
            pushToStreamingTTSQueue: () => {},
            readWavHeader: () => ({ sampleRate: 44100, numChannels: 1 }),
            clearTTSAudioCache: () => {},
            speakMessage,
            speakMessageFromBtn,
            stopAllAudio,
            shouldCommitStreamingBoundary: () => false,
            splitTTSParagraphByPriority: (text) => global.DKSTSupertonic3?.chunkSpeechText ? global.DKSTSupertonic3.chunkSpeechText(text) : [text],
            supportsOSTTS,
            syncCurrentAudioButtonUI,
            syncOSTTSVoiceConfigFromSelection,
            unlockAudioContext,
            updateMediaSessionMetadata,
            updateTTSSettingsVisibility
        };
    }

    global.DKSTTTS = {
        createTTSController
    };
})(window);
