/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

// Configuration State
// [NOTICE] 웹페이지(web.html)의 초기 설정값은 아래 객체에서 정의됩니다. HTML 파일의 value 속성은 무시됩니다.
// 브라우저 캐시(LocalStorage)에 저장된 값이 있다면 그것이 가장 우선됩니다.
const DEFAULT_STATEFUL_TURN_LIMIT = 8;
const DEFAULT_STATEFUL_CHAR_BUDGET = 32000;
const DEFAULT_STATEFUL_TOKEN_BUDGET = 30000;
const LM_STUDIO_REPEAT_RECOVERY_PENALTY = 1.15;
const LM_STUDIO_REPEAT_RECOVERY_TEMPERATURE_DELTA = 0.15;
const DEFAULT_REASONING_OPTIONS = ['off', 'low', 'medium', 'high', 'on'];
const STANDARD_REASONING_OPTIONS = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh'];
const STREAM_LOOP_DETECTION_TAIL_CHARS = 1200;
const MAX_EMPTY_FINAL_ANSWER_RECOVERY_ATTEMPTS = 3;

let config = {
    apiEndpoint: 'http://127.0.0.1:1234',
    model: 'qwen/qwen3.5-35b-a3b',
    secondaryModel: '',
    hideThink: false,       // Default: False
    keepToolPreamble: false, // Default: False (clear pre-tool prose when tool_call.start fires)
    temperature: null,     // null => Auto (omit from payload)
    historyCount: 10,
    enableTTS: true,       // Default: True
    enableTools: true,     // Default: True
    enableMemory: true,    // Default: True
    ttsLang: 'ko',
    chunkSize: 300,        // Default: 300 (paragraph-first smart chunking)
    ttsChunkingVersion: 2,
    systemPrompt: 'You are a helpful AI assistant.',
    ttsEngine: 'supertonic', // 'supertonic', 'supertonic-mlx', 'supertonic-ondevice', 'libra-tts', 'phonon-40m', 'phonon-40m-ondevice', or 'os'
    ttsVoice: 'F1',        // Default: F1
    libraVoice: 'nina',    // Default Libra-TTS voice
    libraStyle: '',        // Default Libra-TTS speaking style
    libraPace: 'normal',   // Default Libra-TTS pace ('normal', 'slow', 'fast')
    phononVoice: 'default',// Default Phonon 40M voice
    phononDevice: 'auto',  // Default Phonon 40M On-Device ('auto', 'webgpu', 'cpu')
    ttsSpeed: 0.9,         // Default: 0.9 (native Supertonic synthesis speed)
    ttsSpeedVersion: 2,
    autoTTS: false,        // Default: False (Auto-play)
    sttMethod: 'browser',
    sttTranscriptMode: 'clean',
    sttAudioCodec: 'pcm',
    sttContinuous: false,
    voiceInputAutoTTS: true, // Default: True (Override auto-play for STT messages)
    ttsFormat: 'wav',      // Default: wav
    ttsSteps: 5,           // Default: 5
    ttsThreads: 4,         // Default: 4
    enableEmbeddings: true,
    embeddingProvider: 'local',
    embeddingModelId: 'embeddinggemma-2-440m',
    useJevDecisions: true,
    osTtsVoiceURI: '',
    osTtsVoiceName: '',
    osTtsVoiceLang: '',
    osTtsRate: 1.0,
    osTtsPitch: 1.0,
    language: 'ko', // UI language
    apiToken: '',
    llmMode: 'stateful', // 'standard' or 'stateful'
    contextStrategy: 'retrieval', // LM Studio: retrieval/stateful/none, OpenAI: retrieval/history/none
    reasoning: '',
    showReasoningControl: true,
    forceShowReasoningControl: false,
    statefulTurnLimit: DEFAULT_STATEFUL_TURN_LIMIT,
    statefulCharBudget: DEFAULT_STATEFUL_CHAR_BUDGET,
    statefulTokenBudget: DEFAULT_STATEFUL_TOKEN_BUDGET,
    micLayout: 'inline', // 'none', 'left', 'right', 'bottom', 'inline'
    chatFontSize: 16,
    webTheme: 'dark', // 'auto', 'dark', 'light'
    userBubbleTheme: 'ocean', // Options: 'ocean', 'lime', 'sunset', 'amber', 'magenta'
    streamingScrollMode: 'label-top', // Options: 'auto', 'label-top'
    markdownRenderMode: 'fast', // Options: 'fast', 'balanced', 'final'
    autoDismissMobileKeyboard: true,
    hapticsEnabled: true
};

let AppState = {
    chat: {
        messages: [],
        isGenerating: false,
        activeLocalTurnId: '',
        abortController: null,
        streamLoopWorker: null,
        streamLoopWorkerFailed: false,
        streamLoopWorkerMessageId: 0,
        pendingStreamLoopChecks: new Map(),
        activeLocalAssistantId: '',
        assistantTurnIdMap: new Map(),
        locallyRenderedTurnIds: new Set(),
        stateful: {
            lastResponseId: null,
            turnCount: 0,
            estimatedChars: 0,
            summary: '',
            resetCount: 0,
            pendingResetReason: null,
            lastInputTokens: 0,
            lastOutputTokens: 0,
            peakInputTokens: 0
        },
        passive: {
            placeholder: '',
            llmBusy: false,
            externalLLMBusy: false,
            externalLLMPhase: '',
            sessionLLMRunning: false
        }
    },
    audio: {
        currentAudio: null,
        currentAudioBtn: null,
        audioWarmup: null,
        ttsQueue: [],
        activeTTSSessionLabel: '',
        currentAudioPlaybackController: null,
        isPlayingQueue: false,
        streamingTTSActive: false,
        streamingTTSCommittedIndex: 0,
        streamingTTSBuffer: '',
        streamingTTSProcessor: null,
        ttsSessionId: 0,
        ttsSynthesisSpeed: 0.9
    },
    input: {
        pendingVoiceInputAutoTTS: false,
        isSTTActive: false,
        recognition: null,
        sttPlaceholderTimer: null,
        sttPlaceholderIndex: 0,
        sttSuppressAutoSend: false,
        sttStopFallbackTimer: null,
        pendingImage: null,
        pendingFiles: []
    },
    ui: {
        activeStreamingMessageId: null,
        progress: {
            active: false,
            label: '',
            percent: null,
            hideTimer: null
        },
        scroll: {
            shouldAutoScroll: true,
            holdAutoScrollTimeout: null,
            resizeObserver: null,
            lockToLatest: false,
            suppressNextEvent: false,
            lastObservedHeight: 0,
            pendingToBottom: false,
            metrics: {
                scrollTop: 0,
                scrollHeight: 0,
                clientHeight: 0,
                isNearBottom: true
            },
            pendingInputFocusTop: null,
            pendingFirstInputRepairTop: null
        },
        composerBackgroundTasks: new Map(),
        pin: {
            activePinnedToTop: false,
            pinPending: false
        },
        wakeLock: null,
        lastKeyboardViewportSignalAt: 0,
        location: {
            currentUserLocation: null,
            lastErrorMessage: ''
        },
        micLayout: 'none',
        systemPromptPresets: []
    },
    session: {
        currentUser: null,
        currentCache: null,
        eventSeq: 0,
        clearedAt: '',
        lastCache: null,
        didInitialBootstrap: false,
        isRestoring: false,
        serverRunning: false,
        lastSyncedConfigSignature: '',
        syncPromise: null,
        pendingSync: false,
        refreshPromise: null,
        pendingRefresh: false,
        pollTimer: null,
        reconnectWatchdogTimer: null,
        eventStreamSource: null,
        eventStreamConnected: false,
        eventStreamRetryTimer: null,
        eventStreamLastErrorAt: 0,
        eventStreamLastActivityAt: 0,
        sessionReconcileTimer: null,
        serverReconnectTimer: null,
        lastServerReachable: null,
        serverReconnectRecoveryPromise: null,
        serverReconnectProbeIntervalMs: 2500,
        reconnectCardVisible: false,
        localStreamOwnershipReleased: false,
        retryRecoveryInProgress: false,
        lastFetchPromise: null,
        foregroundSyncTimers: [],
        replay: {
            currentTurnId: '',
            currentAssistantId: '',
            messageBuffers: new Map(),
            reasoningBuffers: new Map()
        }
    }
};

/**
 * AppState Subscription System
 * Simple Pub/Sub for state changes.
 */
const AppStateEvents = {
    _listeners: new Map(),
    on(path, callback) {
        if (!this._listeners.has(path)) this._listeners.set(path, []);
        this._listeners.get(path).push(callback);
    },
    emit(path, value) {
        if (this._listeners.has(path)) {
            this._listeners.get(path).forEach(cb => cb(value));
        }
    }
};

function isReactivePlainObject(val) {
    if (val === null || typeof val !== 'object') return false;
    if (Array.isArray(val)) return false;
    if (val instanceof Map || val instanceof Set) return false;
    if (window.Node && val instanceof window.Node) return false;
    if (val instanceof Date || val instanceof RegExp) return false;
    if (typeof AbortController !== 'undefined' && val instanceof AbortController) return false;
    if (typeof AbortSignal !== 'undefined' && val instanceof AbortSignal) return false;
    const proto = Object.getPrototypeOf(val);
    return proto === Object.prototype || proto === null;
}

/**
 * createReactiveObject: Recursively wrap object in Proxy to detect changes
 */
function createReactiveObject(obj, path = '') {
    return new Proxy(obj, {
        set(target, key, value) {
            const currentPath = path ? `${path}.${key}` : key;
            const oldValue = target[key];
            target[key] = value;
            if (oldValue !== value) {
                AppStateEvents.emit(currentPath, value);
            }
            return true;
        },
        get(target, key) {
            const val = target[key];
            if (isReactivePlainObject(val)) {
                return createReactiveObject(val, path ? `${path}.${key}` : key);
            }
            return typeof val === 'function' ? val.bind(target) : val;
        }
    });
}

// Transform AppState into a reactive proxy
AppState = createReactiveObject(AppState);

let streamLoopWorker = null;
let streamLoopWorkerFailed = false;
let streamLoopWorkerMessageId = 0;
const pendingStreamLoopChecks = new Map();
const appUtils = window.DKSTAppUtils;
const appChatStreaming = window.DKSTChatStreaming;
const appChatUI = window.DKSTChatUI;
const appI18n = window.DKSTI18n;
const appModels = window.DKSTModels;
const appSavedLibrary = window.DKSTSavedLibrary;
const appSession = window.DKSTSession;
const appTTS = window.DKSTTTS;

if (!appUtils) {
    throw new Error('DKSTAppUtils failed to load before app.js');
}

if (!appChatStreaming) {
    throw new Error('DKSTChatStreaming failed to load before app.js');
}

if (!appChatUI) {
    throw new Error('DKSTChatUI failed to load before app.js');
}

if (!appI18n) {
    throw new Error('DKSTI18n failed to load before app.js');
}

if (!appModels) {
    throw new Error('DKSTModels failed to load before app.js');
}

if (!appSavedLibrary) {
    throw new Error('DKSTSavedLibrary failed to load before app.js');
}

if (!appSession) {
    throw new Error('DKSTSession failed to load before app.js');
}

if (!appTTS) {
    throw new Error('DKSTTTS failed to load before app.js');
}

const {
    buildSessionFetchOptions,
    escapeAttr,
    escapeHtml,
    getMarkdownRenderer,
    normalizeMarkdownForRender,
    renderLooseMarkdownToHtml,
    sanitizeRenderedMarkdownHtml,
    selectRetrievalConversationContext,
    upsertChatMessageInArray,
    shouldFallbackToLooseMarkdown
} = appUtils;

const { applyTranslations: applyI18nTranslations, t: translateKey, translations } = appI18n;

function getDefaultContextStrategyForMode(mode) {
    return mode === 'stateful' ? 'retrieval' : 'history';
}

function normalizeContextStrategyForMode(mode, strategy) {
    const normalizedMode = String(mode || '').trim().toLowerCase() === 'stateful' ? 'stateful' : 'standard';
    const normalizedStrategy = String(strategy || '').trim().toLowerCase();
    const allowed = normalizedMode === 'stateful'
        ? ['retrieval', 'stateful', 'none']
        : ['retrieval', 'history', 'none'];
    return allowed.includes(normalizedStrategy)
        ? normalizedStrategy
        : getDefaultContextStrategyForMode(normalizedMode);
}

function getNormalizedContextStrategy() {
    config.contextStrategy = normalizeContextStrategyForMode(config.llmMode, config.contextStrategy);
    return config.contextStrategy;
}

function usesStatefulConversationContext() {
    return config.llmMode === 'stateful' && getNormalizedContextStrategy() === 'stateful';
}

function usesHistoryConversationContext() {
    return config.llmMode !== 'stateful' && getNormalizedContextStrategy() === 'history';
}

function usesRetrievalConversationContext() {
    return getNormalizedContextStrategy() === 'retrieval';
}

function enforceToolPolicyForMode(mode) {
    return !!config.enableTools;
}

const WEB_THEME_OPTIONS = ['auto', 'dark', 'light'];
const webThemeMediaQuery = typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-color-scheme: light)')
    : null;
let webThemeMediaListenerRegistered = false;

function normalizeWebTheme(value) {
    const normalized = String(value || '').trim().toLowerCase();
    if (normalized === 'system') return 'auto';
    return WEB_THEME_OPTIONS.includes(normalized) ? normalized : 'auto';
}

function getSystemWebTheme() {
    return webThemeMediaQuery?.matches ? 'light' : 'dark';
}

function resolveWebTheme(value) {
    const normalized = normalizeWebTheme(value);
    if (window.DKSTWebTheme?.resolve) {
        return window.DKSTWebTheme.resolve(normalized);
    }
    return normalized === 'auto' ? getSystemWebTheme() : normalized;
}

function getMermaidThemeConfigForWebTheme(resolvedTheme) {
    if (window.DKSTGetMermaidThemeConfig) {
        return window.DKSTGetMermaidThemeConfig(resolvedTheme);
    }
    return {
        startOnLoad: false,
        securityLevel: 'strict',
        theme: resolvedTheme === 'light' ? 'base' : 'dark'
    };
}

function syncMermaidThemeForWebTheme(resolvedTheme, options = {}) {
    const applyToRenderer = (mermaid) => {
        if (!mermaid?.initialize) return;
        try {
            mermaid.initialize(getMermaidThemeConfigForWebTheme(resolvedTheme));
            if (options.rerender === true) {
                rerenderAllMarkdownHosts();
            }
        } catch (error) {
            console.warn('[Theme] Failed to update Mermaid theme:', error);
        }
    };

    if (window.mermaid?.initialize) {
        applyToRenderer(window.mermaid);
        return;
    }

    if (window.mermaidReady?.then) {
        window.mermaidReady.then(applyToRenderer).catch((error) => {
            console.warn('[Theme] Mermaid renderer unavailable:', error);
        });
    }
}

function applyWebTheme(options = {}) {
    const previousTheme = document.documentElement.dataset.theme || '';
    config.webTheme = normalizeWebTheme(config.webTheme || config.theme);

    const resolvedTheme = window.DKSTWebTheme?.apply
        ? window.DKSTWebTheme.apply(config.webTheme)
        : resolveWebTheme(config.webTheme);

    if (!window.DKSTWebTheme?.apply) {
        document.documentElement.dataset.themePreference = config.webTheme;
        document.documentElement.dataset.theme = resolvedTheme;
        document.documentElement.style.colorScheme = resolvedTheme;
    }

    const themeSelect = document.getElementById('cfg-web-theme');
    if (themeSelect) {
        themeSelect.value = config.webTheme;
    }

    if (options.forceMermaid === true || previousTheme !== resolvedTheme) {
        syncMermaidThemeForWebTheme(resolvedTheme, { rerender: options.rerenderMermaid === true });
    }
}

function setupWebThemeMediaListener() {
    if (webThemeMediaListenerRegistered || !webThemeMediaQuery) return;
    webThemeMediaListenerRegistered = true;
    const handleChange = () => {
        if (normalizeWebTheme(config.webTheme) === 'auto') {
            applyWebTheme({ rerenderMermaid: true });
        }
    };
    if (webThemeMediaQuery.addEventListener) {
        webThemeMediaQuery.addEventListener('change', handleChange);
    } else if (webThemeMediaQuery.addListener) {
        webThemeMediaQuery.addListener(handleChange);
    }
}

const USER_BUBBLE_THEMES = {
    ocean: {
        id: 'ocean',
        gradient: 'linear-gradient(180deg, rgba(34, 88, 161, 0.9), rgba(24, 70, 132, 0.94))',
        border: 'rgba(110, 173, 255, 0.26)',
        shadow: '0 10px 28px rgba(18, 57, 109, 0.28)',
        text: '#ffffff',
        icon: '#78a1ff'
    },
    lime: {
        id: 'lime',
        gradient: 'linear-gradient(180deg, #7cff35, #28c800)',
        border: 'rgba(188, 255, 136, 0.32)',
        shadow: '0 10px 28px rgba(48, 136, 0, 0.26)',
        text: '#091305',
        icon: '#7cff35'
    },
    sunset: {
        id: 'sunset',
        gradient: 'linear-gradient(180deg, #ff624b, #c81800)',
        border: 'rgba(255, 156, 138, 0.3)',
        shadow: '0 10px 28px rgba(145, 28, 6, 0.28)',
        text: '#ffffff',
        icon: '#ff624b'
    },
    amber: {
        id: 'amber',
        gradient: 'linear-gradient(180deg, #ffe96a, #ffb300)',
        border: 'rgba(255, 229, 121, 0.34)',
        shadow: '0 10px 28px rgba(171, 114, 0, 0.24)',
        text: '#171204',
        icon: '#ffc533'
    },
    magenta: {
        id: 'magenta',
        gradient: 'linear-gradient(180deg, #ff43b2, #d5167f)',
        border: 'rgba(255, 140, 203, 0.32)',
        shadow: '0 10px 28px rgba(146, 15, 90, 0.28)',
        text: '#ffffff',
        icon: '#ff43b2'
    }
};

function rerenderAllMarkdownHosts() {
    const shouldStayAtBottom = !!chatMessages && !AppState.chat.isGenerating && isChatNearBottom();
    document.querySelectorAll('.markdown-committed, #saved-turn-modal-response').forEach((host) => {
        const source = host?.dataset?.markdownSource;
        if (typeof source !== 'string') return;
        renderMarkdownIntoHost(host, source);
    });
    if (shouldStayAtBottom) {
        scrollToBottom(true, { immediate: true });
    }
}

function syncHapticsPreference() {
    appUtils.syncHapticsPreference(config);
}

function triggerHaptic(type) {
    appUtils.triggerHaptic(config, type);
}

function getLoopDetectionTail(text = '', minLength = 0) {
    const source = String(text || '');
    if (source.length < minLength) return '';
    return source.slice(-STREAM_LOOP_DETECTION_TAIL_CHARS);
}

function detectMessageRunawayRepetitionLocally(text = '') {
    const tail = getLoopDetectionTail(text, 100);
    if (!tail) return null;

    const shortLoopMatch = tail.match(/([\s\S]{5,}?)\1{9,}/);
    const longLoopMatch = tail.match(/([\s\S]{50,}?)\1{5,}/);
    const loopMatch = shortLoopMatch || longLoopMatch;
    if (!loopMatch || !loopMatch[1] || loopMatch[1].length < 4) return null;

    const snippet = loopMatch[1];
    const isToolLog = snippet.includes('Tool Call')
        || snippet.includes('Tool Finished')
        || snippet.includes('🛠️')
        || snippet.includes('✅');
    if (isToolLog) return null;

    return {
        snippet: snippet.slice(0, 120),
        repetitions: Math.max(2, Math.floor(loopMatch[0].length / loopMatch[1].length)),
        source: 'message-loop'
    };
}

function createStreamLoopWorker() {
    if (AppState.chat.streamLoopWorker || AppState.chat.streamLoopWorkerFailed || typeof Worker !== 'function') return AppState.chat.streamLoopWorker;

    try {
        AppState.chat.streamLoopWorker = new Worker('public/stream-loop-worker.js?v=1');
        AppState.chat.streamLoopWorker.onmessage = (event) => {
            const data = event?.data || {};
            const id = Number(data.id || 0);
            const pending = AppState.chat.pendingStreamLoopChecks.get(id);
            if (!pending) return;
            AppState.chat.pendingStreamLoopChecks.delete(id);
            pending.resolve(data.result || null);
        };
        AppState.chat.streamLoopWorker.onerror = (error) => {
            console.warn('[Stream] Loop worker failed, falling back to main thread', error);
            AppState.chat.streamLoopWorkerFailed = true;
            if (AppState.chat.streamLoopWorker) {
                AppState.chat.streamLoopWorker.terminate();
                AppState.chat.streamLoopWorker = null;
            }
            AppState.chat.pendingStreamLoopChecks.forEach((pending) => pending.resolve(null));
            AppState.chat.pendingStreamLoopChecks.clear();
        };
    } catch (error) {
        console.warn('[Stream] Failed to start loop worker, falling back to main thread', error);
        AppState.chat.streamLoopWorkerFailed = true;
        AppState.chat.streamLoopWorker = null;
    }

    return AppState.chat.streamLoopWorker;
}

function detectRunawayRepetitionAsync(text = '', kind = 'message') {
    const source = String(text || '');
    if (!source) return Promise.resolve(null);

    const worker = createStreamLoopWorker();
    if (!worker) {
        return Promise.resolve(
            kind === 'reasoning'
                ? detectRunawayRepetition(source)
                : detectMessageRunawayRepetitionLocally(source)
        );
    }

    return new Promise((resolve) => {
        const id = ++AppState.chat.streamLoopWorkerMessageId;
        AppState.chat.pendingStreamLoopChecks.set(id, { resolve });
        worker.postMessage({ id, kind, text: source });
    });
}

async function throwIfReasoningRunawayRepetition(ctx) {
    if (!ctx || ctx.loopDetected || String(ctx.reasoningBuffer || '').length < 140) return;

    const reasoningLoop = await detectRunawayRepetitionAsync(ctx.reasoningBuffer, 'reasoning');
    if (!reasoningLoop) return;

    ctx.loopDetected = true;
    const canRetryRepetition = config.llmMode !== 'anthropic' && !ctx.options.repeatRecoveryApplied;
    const repetitionError = new Error(canRetryRepetition ? t('warning.repeatRetrying') : t('warning.repeatStopped'));
    repetitionError.code = 'LMSTUDIO_RUNAWAY_REPETITION';
    repetitionError.phase = 'reasoning';
    repetitionError.snippet = reasoningLoop.snippet;
    ctx.streamRestartRequested = true;
    throw repetitionError;
}
const SSEParser = window.DKSTStreamProtocol.SSEParser;

function parseFiniteMs(value) {
    if (value === null || value === undefined || value === '') return null;
    const num = Number(value);
    return Number.isFinite(num) && num >= 0 ? num : null;
}

/**
 * StreamState: Maintains state for a single streaming response
 */
class StreamState {
    constructor(elementId, turnId, options = {}) {
        this.elementId = elementId;
        this.turnId = turnId;
        this.options = options;
        this.requestStartedAt = Date.now();
        this.processingFinalized = false;

        this.fullText = '';           
        this.reasoningBuffer = '';    
        this.speechBuffer = '';       
        this.currentlyReasoning = false;
        this.reasoningSource = null;   
        this.lastToolCallHtml = '';
        this.loopDetected = false;
        this.streamRestartRequested = false;
        this.streamAborted = false;
        this.streamDetached = false;
        this.sawDone = false;
        this.serverCompleted = false;
        this.hadReasoning = false;
        this.hadToolActivity = false;
        this.hadAssistantContent = false;
        this.speechResetForTool = false;
        this.preservedToolSpeech = '';
        this.finalSpeechSynced = false;
        this.finalizeError = null;
        this.lastServerCompletion = null;
        this.toolEvents = [];

        this.useStreamingTTS = shouldAutoPlayTTSForRequest({
            fromVoiceInput: options.fromVoiceInput === true || AppState.input.pendingVoiceInputAutoTTS
        });

        if (this.useStreamingTTS) {
            initStreamingTTS(this.elementId);
            requestWakeLock();
        }
    }
}

/**
 * handleChatEndEvent: Process metadata and stats at the end of a stream
 */
function handleChatEndEvent(json, ctx) {
    if (AppState.ui.progress.active) hideProgressDock();
    ctx.serverCompleted = true;
    
    if (json.result.response_id) {
        AppState.chat.stateful.lastResponseId = json.result.response_id;
    }

    const stats = json.result.stats || {};
    if (typeof stats.input_tokens === 'number' && Number.isFinite(stats.input_tokens)) {
        AppState.chat.stateful.lastInputTokens = stats.input_tokens;
        AppState.chat.stateful.peakInputTokens = Math.max(AppState.chat.stateful.peakInputTokens, stats.input_tokens);
    }
    if (typeof stats.total_output_tokens === 'number' && Number.isFinite(stats.total_output_tokens)) {
        AppState.chat.stateful.lastOutputTokens = stats.total_output_tokens;
    }

    const payload = {
        result: json.result,
        elapsed_ms: json.elapsed_ms,
        total_elapsed_ms: json.total_elapsed_ms,
        processing_elapsed_ms: json.processing_elapsed_ms,
        reasoning_elapsed_ms: json.reasoning_elapsed_ms
    };

    // Tool state extraction
    const toolState = extractToolStateFromPayload(payload);
    if (isMeaningfulToolState(toolState)) {
        ctx.hadToolActivity = true;
        const card = ensureToolCard(ctx.elementId, toolState.toolName || 'Tool');
        if (card) card._history = Array.isArray(toolState.history) ? [...toolState.history] : [];
        setToolCardState(ctx.elementId, toolState.state || 'success', toolState.summary || '', toolState.args || null, toolState.toolName || '');
    }

    // Reasoning extraction (do NOT overwrite already-finalized reasoning duration with null fallback)
    const procMs = parseFiniteMs(payload.processing_elapsed_ms);
    const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms);
    const reasoningText = extractReasoningContentFromPayload(payload);
    if (reasoningText) {
        const reasoningLoop = detectRunawayRepetition(reasoningText);
        if (reasoningLoop) {
            ctx.loopDetected = true;
            ctx.streamRestartRequested = true;
            const repetitionError = new Error(config.llmMode === 'stateful' && !ctx.options.repeatRecoveryApplied ? t('warning.repeatRetrying') : t('warning.repeatStopped'));
            repetitionError.code = 'LMSTUDIO_RUNAWAY_REPETITION';
            repetitionError.phase = 'reasoning';
            repetitionError.snippet = reasoningLoop.snippet;
            throw repetitionError;
        }
        ctx.hadReasoning = true;
        AppState.session.replay.reasoningBuffers.set(ctx.elementId, reasoningText);
        const existingCard = getAssistantMessageParts(ctx.elementId).reasoningHost?.querySelector('.reasoning-status');
        const alreadyFinalized = existingCard?.dataset?.finalized === 'true';
        if (!alreadyFinalized) {
            showReasoningStatus(ctx.elementId, reasoningText, false, reasonMs);
            finalizeReasoningStatus(ctx.elementId, 'done', reasoningText, reasonMs);
        } else if (reasonMs !== null) {
            finalizeReasoningStatus(ctx.elementId, 'done', reasoningText, reasonMs);
        }
    }

    const finalText = extractFinalAssistantContentFromPayload(payload);
    if (finalText.trim()) {
        ctx.fullText = finalText;
        ctx.hadAssistantContent = true;
    }

    if (!ctx.processingFinalized && (procMs !== null || ctx.hadAssistantContent)) {
        ctx.processingFinalized = true;
        finalizeActivityShell(ctx.elementId, {
            durationMs: procMs !== null ? procMs : Math.max(0, Date.now() - ctx.requestStartedAt),
            outcome: 'done'
        });
    }
}

function buildStreamRecoveryContext(ctx) {
    const reasoningText = String(ctx?.reasoningBuffer || '')
        .replace(/<\/?think>/g, '')
        .replace(/<\|channel(?:\||>)?\s*thought/gi, '')
        .replace(/<channel\|>/gi, '')
        .replace(/<\/channel\|>/gi, '')
        .trim();
    const toolEvents = Array.isArray(ctx?.toolEvents) ? ctx.toolEvents : [];
    const completion = ctx?.lastServerCompletion && typeof ctx.lastServerCompletion === 'object'
        ? ctx.lastServerCompletion
        : null;
    return {
        partialAnswer: sanitizeAssistantRenderText(ctx?.fullText || '').trim(),
        reasoning: reasoningText,
        toolEvents,
        completion: completion ? {
            responseChars: Number(completion.response_chars || completion.final_assistant_chars || 0),
            responseId: String(completion.response_id || ''),
            elapsedMs: Number(completion.elapsed_ms || completion.total_elapsed_ms || 0),
            tool: completion.tool || null
        } : null
    };
}

/**
 * handleModelLoadEvent: Process model loading progress
 */
function handleModelLoadEvent(json, ctx) {
    switch (json.type) {
        case 'model_load.start':
            renderProgressDock(t('progress.loadingModel'), null, 'model-loading', true);
            break;
        case 'model_load.progress':
            renderProgressDock(t('progress.loadingModel'), json.progress * 100, 'model-loading', false);
            break;
        case 'model_load.end':
            renderProgressDock(`${t('progress.modelLoaded')} (${json.load_time_seconds?.toFixed(1) || '?'}s)`, 100, 'model-loading', false);
            setTimeout(() => hideProgressDock(), 1200);
            break;
    }
}

/**
 * handleErrorEvent: Show generative errors in bubble or tool card
 */
function handleErrorEvent(json, ctx) {
    if (AppState.ui.progress.active) hideProgressDock();
    const errMsg = getLocalizedRuntimeErrorMessage(json.error) || extractRuntimeErrorMessage(json.error) || t('tool.unknownError');

    if (ctx.lastToolCallHtml) {
        setToolCardState(ctx.elementId, 'failure', errMsg);
    } else {
        ctx.fullText += `\n\n**Error:** ${errMsg}\n`;
    }
}

/**
 * handleContentAddition: Append text, check for loops, detect text-based reasoning, and feed TTS
 */
async function handleContentAddition(contentToAdd, speechToAdd, ctx) {
    hideProgressDock();
    ctx.fullText += contentToAdd;
    const visibleAnswerText = stripHiddenAssistantProtocolText(ctx.fullText).trim();
    if (visibleAnswerText) {
        ctx.hadAssistantContent = true;
        if (!ctx.processingFinalized) {
            ctx.processingFinalized = true;
            finalizeActivityShell(ctx.elementId, {
                durationMs: Math.max(0, Date.now() - ctx.requestStartedAt),
                outcome: 'done'
            });
        }
    }

    // Loop detection
    if (!ctx.loopDetected && ctx.fullText.length >= 100) {
        const loopMatch = await detectRunawayRepetitionAsync(ctx.fullText, 'message');
        if (loopMatch) {
            ctx.loopDetected = true;
            const repetitionError = new Error(config.llmMode === 'stateful' && !ctx.options.repeatRecoveryApplied ? t('warning.repeatRetrying') : t('warning.repeatStopped'));
            repetitionError.code = 'LMSTUDIO_RUNAWAY_REPETITION';
            repetitionError.phase = 'message';
            repetitionError.snippet = loopMatch.snippet;
            ctx.streamRestartRequested = true;
            throw repetitionError;
        }
    }

    // Text-based Reasoning Detection fallback (e.g. <think>)
    if (!ctx.currentlyReasoning && !config.hideThink) {
        processTextBasedReasoning(ctx.fullText, ctx.elementId);
    }

    // UI rendering
    const displayText = stripHiddenAssistantProtocolText(ctx.fullText);
    scheduleStreamMessageRender(ctx.elementId, displayText);

    // TTS handling
    if (ctx.useStreamingTTS && speechToAdd) {
        handleSpeechAddition(speechToAdd, ctx);
    }
}

/**
 * processTextBasedReasoning: Detect and handle <think> tags in the main content stream
 */
function processTextBasedReasoning(rawText, elementId) {
    const hasAnalysis = rawText.includes('<|channel|>analysis');
    const hasFinal = rawText.includes('<|channel|>final');
    const hasThink = rawText.includes('<think>');
    const hasThinkEnd = rawText.includes('</think>');
    const gemmaStartRegex = /<\|channel(?:\||>)?\s*thought/i;
    const gemmaEndRegex = /<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)/i;
    const hasGemmaStart = gemmaStartRegex.test(rawText);
    const hasGemmaEnd = gemmaEndRegex.test(rawText);

    if ((hasAnalysis && !hasFinal) || (hasThink && !hasThinkEnd) || (hasGemmaStart && !hasGemmaEnd)) {
        let fullReasoningText = "";
        if (hasAnalysis) {
            const parts = rawText.split('<|channel|>analysis');
            fullReasoningText = parts[parts.length - 1].split('<|channel|>')[0].trim();
        } else if (hasThink) {
            const parts = rawText.split('<think>');
            fullReasoningText = parts[parts.length - 1].split('</think>')[0].trim();
        } else if (hasGemmaStart) {
            const startMatch = rawText.match(gemmaStartRegex);
            const startIndex = startMatch.index + startMatch[0].length;
            const remainingText = rawText.slice(startIndex);
            const endMatch = remainingText.match(gemmaEndRegex);
            fullReasoningText = endMatch ? remainingText.slice(0, endMatch.index).trim() : remainingText.trim();
        }
        AppState.session.replay.reasoningBuffers.set(elementId, fullReasoningText);
        let statusText = fullReasoningText;
        if (statusText.length > 150) statusText = "..." + statusText.slice(-147);
        showReasoningStatus(elementId, statusText, false);
    } else if (hasFinal || hasThinkEnd || (hasGemmaStart && hasGemmaEnd)) {
        let fullReasoningText = "";
        if (hasFinal) {
            const parts = rawText.split('<|channel|>analysis');
            if (parts.length > 1) fullReasoningText = parts[parts.length - 1].split('<|channel|>final')[0].trim();
        } else if (hasThinkEnd) {
            const parts = rawText.split('<think>');
            if (parts.length > 1) fullReasoningText = parts[parts.length - 1].split('</think>')[0].trim();
        } else if (hasGemmaStart && hasGemmaEnd) {
            const startMatch = rawText.match(gemmaStartRegex);
            const startIndex = startMatch.index + startMatch[0].length;
            const remainingText = rawText.slice(startIndex);
            const endMatch = remainingText.match(gemmaEndRegex);
            if (endMatch) {
                fullReasoningText = remainingText.slice(0, endMatch.index).trim();
            }
        }
        if (fullReasoningText) {
            AppState.session.replay.reasoningBuffers.set(elementId, fullReasoningText);
            showReasoningStatus(elementId, fullReasoningText, true);
        } else {
            showReasoningStatus(elementId, null, true);
        }
    }
}

/**
 * handleSpeechAddition: Clean and feed text to TTS engine
 */
function handleSpeechAddition(speechToAdd, ctx) {
    let cleaned = speechToAdd;
    if (cleaned.includes('<think>') || cleaned.includes('<|channel|>')) {
        cleaned = cleaned.replace(/<think>[\s\S]*?<\/think>/g, '');
        cleaned = cleaned.replace(/<\|channel\|>analysis[\s\S]*?(?=<\|channel\|>final|$)/g, '');
        cleaned = cleaned.replace(/<\|channel\|>(analysis|final|message)/g, '');
        cleaned = cleaned.replace(/<\|end\|>/g, '');
        cleaned = cleaned.replace(/<think>/g, '').replace(/<\/think>/g, '');
    }
    if (cleaned) {
        if (ctx.speechResetForTool && ctx.useStreamingTTS) {
            ctx.speechResetForTool = false;
            initStreamingTTS(ctx.elementId);
        }
        ctx.speechBuffer += cleaned;
        feedStreamingTTS(ctx.speechBuffer);
    }
}

function shouldReplaceStreamingTTSWithFinal(spokenRaw, finalRaw, hadToolActivity = false) {
    const cleanFinal = cleanTextForTTS(finalRaw || '').replace(/\s+/g, ' ').trim();
    if (!cleanFinal) return false;
    const cleanSpoken = cleanTextForTTS(spokenRaw || '').replace(/\s+/g, ' ').trim();
    if (!cleanSpoken) return true;
    if (cleanFinal === cleanSpoken) return false;
    if (!hadToolActivity && cleanFinal.startsWith(cleanSpoken)) return false;
    return true;
}

function getUnspokenFinalSuffix(spokenRaw, finalRaw) {
    const cleanFinal = cleanTextForTTS(finalRaw || '').replace(/\s+/g, ' ').trim();
    const cleanSpoken = cleanTextForTTS(spokenRaw || '').replace(/\s+/g, ' ').trim();
    if (!cleanFinal || !cleanSpoken) return null;
    if (cleanFinal === cleanSpoken) return '';
    if (!cleanFinal.startsWith(cleanSpoken)) return null;
    const nextChar = cleanFinal.charAt(cleanSpoken.length);
    const prevChar = cleanSpoken.charAt(cleanSpoken.length - 1);
    const cleanBoundary = !nextChar
        || /\s/.test(nextChar)
        || /[.!?。！？,;:)\]}"'”]/.test(prevChar);
    if (!cleanBoundary) return null;
    return cleanFinal.slice(cleanSpoken.length).trim();
}

function syncFinalizedStreamingTTS(ctx, finalText) {
    if (!ctx?.useStreamingTTS || ctx.finalSpeechSynced) return;
    const cleanFinal = cleanTextForTTS(finalText || '').trim();
    if (!cleanFinal) {
        if (ctx.speechBuffer.trim()) {
            stopAllAudio();
            ctx.speechBuffer = '';
        }
        ctx.finalSpeechSynced = true;
        return;
    }
    const unspokenSuffix = getUnspokenFinalSuffix(ctx.speechBuffer, finalText);
    if (unspokenSuffix !== null) {
        if (unspokenSuffix) {
            if (ctx.speechBuffer && !/\s$/.test(ctx.speechBuffer)) {
                ctx.speechBuffer += ' ';
            }
            ctx.speechBuffer += unspokenSuffix;
        }
        ctx.finalSpeechSynced = true;
        finalizeStreamingTTS(ctx.speechBuffer);
        return;
    }
    if (shouldReplaceStreamingTTSWithFinal(ctx.speechBuffer, finalText, ctx.hadToolActivity)) {
        const msgEl = document.getElementById(ctx.elementId);
        const speakBtn = msgEl?.querySelector('.speak-btn') || null;
        const postPreambleSuffix = ctx.preservedToolSpeech
            ? getUnspokenFinalSuffix(ctx.preservedToolSpeech, finalText)
            : null;
        stopAllAudio();
        ctx.speechBuffer = finalText;
        ctx.speechResetForTool = false;
        ctx.finalSpeechSynced = true;
        if (postPreambleSuffix !== null) {
            if (postPreambleSuffix) {
                speakMessage(postPreambleSuffix, speakBtn);
            }
            return;
        }
        speakMessage(finalText, speakBtn);
        return;
    }
    ctx.finalSpeechSynced = true;
    finalizeStreamingTTS(ctx.speechBuffer);
}

async function handleStreamEvent(json, ctx) {
    const elementId = ctx.elementId;
    const eventType = typeof json.type === 'string' ? json.type : '';

    if (eventType === 'stream.done') {
        ctx.sawDone = true;
        return;
    }

    if (eventType === 'stream.parse_error') {
        const errorMsg = extractRuntimeErrorMessage(json.error) || t('status.unexpectedStop');
        const parseError = new Error(errorMsg);
        parseError.code = 'STREAM_PARSE_ERROR';
        throw parseError;
    }

    if (json.response_id) { AppState.chat.stateful.lastResponseId = json.response_id; }

    if (json.error) {
        const errorMsg = getLocalizedRuntimeErrorMessage(json.error) || extractRuntimeErrorMessage(json.error) || t('tool.unknownError');
        const runtimeError = new Error(errorMsg);
        if (json.code) runtimeError.code = String(json.code);
        if (json.phase) runtimeError.phase = String(json.phase);
        if (json.snippet) runtimeError.snippet = String(json.snippet);
        if (runtimeError.code === 'LMSTUDIO_RUNAWAY_REPETITION') {
            ctx.loopDetected = true;
            ctx.streamRestartRequested = true;
        }
        throw runtimeError;
    }

    let contentToAdd = '';
    let speechToAdd = '';

    if (json.choices && json.choices.length > 0) {
        const delta = json.choices[0].delta || {};
        const message = json.choices[0].message || {};

        const reasoningDelta = delta.reasoning_content || delta.reasoning || '';
        if (reasoningDelta) {
            ctx.hadReasoning = true;
            if (!ctx.currentlyReasoning) {
                ctx.reasoningBuffer += '<think>';
                ctx.currentlyReasoning = true;
                ctx.reasoningSource = 'field';
                if (ctx.processingFinalized) {
                    ctx.processingFinalized = false;
                    startActivityShell(elementId, { phase: 'thinking', summary: '' });
                } else {
                    updateActivityShell(elementId, { phase: 'thinking', summary: '' });
                }
                showReasoningStatus(elementId, '...');
            }
            if (ctx.reasoningSource !== 'sse') {
                ctx.reasoningSource = 'field';
                ctx.reasoningBuffer += reasoningDelta;
                await throwIfReasoningRunawayRepetition(ctx);
                showReasoningStatus(elementId, ctx.reasoningBuffer);
            }
        }

        const part = delta.content || message.content || '';
        if (part && ctx.currentlyReasoning && !reasoningDelta) {
            ctx.reasoningBuffer += '</think>\n';
            ctx.currentlyReasoning = false;
            ctx.reasoningSource = null;
            finalizeReasoningStatus(elementId, 'done', '');
        }

        if (!ctx.currentlyReasoning) {
            contentToAdd += part;
            speechToAdd += part;
        }
    }
    else if (json.output && Array.isArray(json.output)) {
        for (const item of json.output) {
            if (item.type === 'reasoning') continue;
            if (item.content && item.type === 'message') {
                contentToAdd += item.content;
                if (!ctx.currentlyReasoning) speechToAdd += item.content;
            }
        }
    }
    else if (eventType === 'message.delta' && json.content) {
        contentToAdd = json.content;
        if (!ctx.currentlyReasoning) speechToAdd = json.content;
    }
    else if (eventType === 'generation.phase') {
        const procMs = parseFiniteMs(json.processing_elapsed_ms ?? json.total_elapsed_ms);
        if (json.phase === 'tool_call') {
            const toolSummary = window.DKSTActivityLabel?.describeToolActivity?.(json.tool || json.tool_name || '', json.arguments || null, config.language) || '';
            if (ctx.processingFinalized) {
                ctx.processingFinalized = false;
                startActivityShell(elementId, { phase: 'working', summary: toolSummary, elapsedMs: procMs });
            } else {
                updateActivityShell(elementId, { phase: 'working', summary: toolSummary, elapsedMs: procMs });
            }
        } else if (json.phase === 'thinking') {
            updateActivityShell(elementId, { phase: 'thinking', summary: '', elapsedMs: procMs });
        }
    }
    else if (eventType === 'generation.first_token') {
        const procMs = parseFiniteMs(json.processing_elapsed_ms);
        const reasonMs = parseFiniteMs(json.reasoning_elapsed_ms);
        if (json.phase === 'answering') {
            ctx.processingFinalized = true;
            finalizeActivityShell(elementId, {
                durationMs: procMs !== null ? procMs : Math.max(0, Date.now() - ctx.requestStartedAt),
                outcome: 'done'
            });
            if (ctx.hadReasoning && reasonMs !== null) {
                finalizeReasoningStatus(elementId, 'done', '', reasonMs);
            }
        } else if (procMs !== null) {
            updateActivityShell(elementId, { elapsedMs: procMs });
        }
    }
    else if (eventType === 'reasoning.start') {
        ctx.hadReasoning = true;
        if (!ctx.currentlyReasoning) { ctx.reasoningBuffer += '<think>'; ctx.currentlyReasoning = true; }
        const procMs = parseFiniteMs(json.processing_elapsed_ms ?? json.total_elapsed_ms);
        const reasonMs = parseFiniteMs(json.reasoning_elapsed_ms ?? json.elapsed_ms);
        if (ctx.processingFinalized) {
            ctx.processingFinalized = false;
            startActivityShell(elementId, { phase: 'thinking', summary: '', elapsedMs: procMs });
        } else {
            updateActivityShell(elementId, { phase: 'thinking', summary: '', elapsedMs: procMs });
        }
        showReasoningStatus(elementId, '...', false, reasonMs);
    }
    else if (eventType === 'reasoning.delta' && json.content) {
        ctx.hadReasoning = true;
        ctx.reasoningBuffer += json.content;
        await throwIfReasoningRunawayRepetition(ctx);
        ctx.currentlyReasoning = true;
        ctx.reasoningSource = 'sse';
        const procMs = parseFiniteMs(json.processing_elapsed_ms ?? json.total_elapsed_ms);
        const reasonMs = parseFiniteMs(json.reasoning_elapsed_ms ?? json.elapsed_ms);
        updateActivityShell(elementId, { phase: 'thinking', summary: '', elapsedMs: procMs });
        AppState.session.replay.reasoningBuffers.set(elementId, ctx.reasoningBuffer);
        showReasoningStatus(elementId, ctx.reasoningBuffer, false, reasonMs);
    }
    else if (eventType === 'reasoning.end') {
        ctx.hadReasoning = true;
        ctx.reasoningBuffer += '</think>\n';
        ctx.currentlyReasoning = false;
        const procMs = parseFiniteMs(json.processing_elapsed_ms ?? json.total_elapsed_ms);
        const reasonMs = parseFiniteMs(json.reasoning_elapsed_ms ?? json.elapsed_ms);
        updateActivityShell(elementId, { elapsedMs: procMs });
        ctx.reasoningSource = null;
        AppState.session.replay.reasoningBuffers.set(elementId, ctx.reasoningBuffer);
        finalizeReasoningStatus(elementId, 'done', ctx.reasoningBuffer, reasonMs);
    }
    else if (eventType === 'skill.applied') {
        const skillSummary = window.DKSTActivityLabel?.describeSkillActivity?.(json.skills, config.language) || '';
        const procMs = parseFiniteMs(json.processing_elapsed_ms ?? json.total_elapsed_ms);
        if (ctx.processingFinalized) {
            ctx.processingFinalized = false;
            startActivityShell(elementId, { phase: 'working', summary: skillSummary, elapsedMs: procMs });
        } else {
            updateActivityShell(elementId, { phase: 'working', summary: skillSummary, elapsedMs: procMs });
        }
        renderAppliedSkills(elementId, json.skills);
    }
    else if (eventType === 'task.progress' || eventType === 'task.confirmation_required') {
        if (json.task) {
            const taskSummary = window.DKSTActivityLabel?.describeDesktopTaskActivity?.(json.task, config.language) || '';
            updateActivityShell(elementId, { phase: 'working', summary: taskSummary });
            renderDesktopTask(elementId, json.task);
        }
    }
    else if (eventType.startsWith('tool_call.')) {
        ctx.hadToolActivity = true;
        ctx.toolEvents.push({
            type: eventType,
            tool: json.tool || json.tool_name || ctx.lastToolCallHtml || '',
            arguments: json.arguments || null,
            reason: json.reason || ''
        });
        const procMs = parseFiniteMs(json.processing_elapsed_ms ?? json.total_elapsed_ms);
        if (eventType === 'tool_call.start') {
            if (ctx.fullText) {
                if (config.keepToolPreamble) {
                    if (ctx.fullText.trim() && !ctx.fullText.endsWith('\n\n')) {
                        ctx.fullText = ctx.fullText.replace(/\n*$/, '') + '\n\n';
                        AppState.session.replay.messageBuffers.set(elementId, ctx.fullText);
                    }
                } else {
                    ctx.fullText = '';
                    ctx.hadAssistantContent = false;
                    AppState.session.replay.messageBuffers.set(elementId, '');
                    updateMessageContent(elementId, '');
                }
            }
            ctx.lastToolCallHtml = json.tool || 'Tool';
            const toolSummary = window.DKSTActivityLabel?.describeToolActivity?.(ctx.lastToolCallHtml, json.arguments || null, config.language) || '';
            if (ctx.processingFinalized) {
                ctx.processingFinalized = false;
                startActivityShell(elementId, { phase: 'working', summary: toolSummary, elapsedMs: procMs });
            } else {
                updateActivityShell(elementId, { phase: 'working', summary: toolSummary, elapsedMs: procMs });
            }
            setToolCardState(elementId, 'running', '', null, ctx.lastToolCallHtml);
            if (ctx.useStreamingTTS && ctx.speechBuffer.trim()) {
                if (config.keepToolPreamble) {
                    if (!ctx.speechBuffer.endsWith('\n\n')) {
                        ctx.speechBuffer += ctx.speechBuffer.endsWith('\n') ? '\n' : '\n\n';
                    }
                    ctx.preservedToolSpeech = ctx.speechBuffer;
                    feedStreamingTTS(ctx.speechBuffer);
                } else {
                    stopAllAudio();
                    ctx.speechBuffer = '';
                    ctx.preservedToolSpeech = '';
                    ctx.speechResetForTool = true;
                }
            }
        } else if (eventType === 'tool_call.name') {
            ctx.lastToolCallHtml = json.tool_name || json.tool || ctx.lastToolCallHtml || 'Tool';
            const toolSummary = window.DKSTActivityLabel?.describeToolActivity?.(ctx.lastToolCallHtml, null, config.language) || '';
            updateActivityShell(elementId, { phase: 'working', summary: toolSummary, elapsedMs: procMs });
            setToolCardState(elementId, 'running', '', null, ctx.lastToolCallHtml);
        } else if (eventType === 'tool_call.arguments') {
            const activeTool = json.tool || ctx.lastToolCallHtml || 'Tool';
            const toolSummary = window.DKSTActivityLabel?.describeToolActivity?.(activeTool, json.arguments || null, config.language) || '';
            updateActivityShell(elementId, { phase: 'working', summary: toolSummary, elapsedMs: procMs });
            setToolCardState(elementId, 'running', '', json.arguments, activeTool, json.recovered === true);
        } else if (eventType === 'tool_call.success') {
            const completedTool = json.tool || ctx.lastToolCallHtml || '';
            if (completedTool === 'create_user_skill') {
                loadSkillCatalog().catch(() => {});
            }
            appendToolEvidenceHistory(elementId, json.evidence);
            setToolCardState(elementId, 'success', getWebEvidenceSummary(elementId) || t('tool.executionFinished'));
            const postSummary = window.DKSTActivityLabel?.describePostToolActivity?.(config.language, completedTool) || '';
            updateActivityShell(elementId, { phase: 'working', summary: postSummary, elapsedMs: procMs });
            syncActivityShellExpandability(elementId);
        } else if (eventType === 'tool_call.failure') {
            const failedTool = json.tool || ctx.lastToolCallHtml || '';
            setToolCardState(elementId, 'failure', json.reason || t('tool.unknownError'));
            const postSummary = window.DKSTActivityLabel?.describePostToolActivity?.(config.language, failedTool) || '';
            updateActivityShell(elementId, { phase: 'working', summary: postSummary, elapsedMs: procMs });
            syncActivityShellExpandability(elementId);
        }
    }
    else if (eventType === 'chat.end') { handleChatEndEvent(json, ctx); }
    else if (eventType === 'request.complete') {
        applyServerCompletion(json, ctx);

    }
    else if (eventType === 'prompt_processing.progress') {
        renderProgressDock(t('progress.processingPrompt'), json.progress * 100, 'prompt-processing', false);
        if (!ctx.currentlyReasoning && !ctx.processingFinalized) {
            updateActivityShell(elementId, { phase: 'reading', summary: '' });
        }
    }
    else if (eventType.startsWith('model_load.')) { handleModelLoadEvent(json, ctx); }
    else if (eventType === 'error') { handleErrorEvent(json, ctx); }

    if (contentToAdd) {
        await handleContentAddition(contentToAdd, speechToAdd, ctx);
    }
}

function applyServerCompletion(payload, ctx) {
    ctx.serverCompleted = true;
    ctx.lastServerCompletion = payload;
    const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
    const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms);
    if (!ctx.processingFinalized) {
        ctx.processingFinalized = true;
        finalizeActivityShell(ctx.elementId, {
            durationMs: procMs !== null ? procMs : Math.max(0, Date.now() - ctx.requestStartedAt),
            outcome: 'done'
        });
    }
    const existingReasoningCard = getAssistantMessageParts(ctx.elementId).reasoningHost?.querySelector('.reasoning-status');
    if ((ctx.hadReasoning || existingReasoningCard) && !config.hideThink) {
        const alreadyFinalized = existingReasoningCard?.dataset?.finalized === 'true';
        if (!alreadyFinalized || reasonMs !== null) {
            finalizeReasoningStatus(ctx.elementId, 'done', '', reasonMs);
        }
    }
    if (typeof payload.final_assistant_content !== 'string') return;
    // This snapshot is authoritative, including an intentionally empty answer.
    ctx.fullText = payload.final_assistant_content;
    ctx.hadAssistantContent = !!ctx.fullText.trim();
    AppState.session.replay.messageBuffers.set(ctx.elementId, ctx.fullText);
    finalizeMessageContent(ctx.elementId, ctx.fullText);
    if (Array.isArray(payload.sources) && payload.sources.length > 0) {
        renderAssistantSourcesCard(ctx.elementId, payload.sources, { merge: true });
    }
    upsertChatMessageState({ role: 'assistant', content: ctx.fullText, turnId: ctx.turnId });
    if (ctx.hadAssistantContent) setAssistantActionBarReady(ctx.elementId);
    if (ctx.useStreamingTTS && typeof syncFinalizedStreamingTTS === 'function') {
        syncFinalizedStreamingTTS(ctx, ctx.fullText);
    }
}

function finalizeStream(ctx, upstreamError = null) {
    if (AppState.ui.progress.active) hideProgressDock();

    if (!ctx.streamAborted && !ctx.streamDetached && !ctx.streamRestartRequested) {
        const historyContent = sanitizeAssistantRenderText(ctx.fullText).trim();
        const missingTerminalSignal = !upstreamError && !ctx.sawDone && !ctx.serverCompleted;
        const noFinalAnswer = !upstreamError && !historyContent && (ctx.hadReasoning || ctx.hadToolActivity || ctx.serverCompleted);
        const finalizationMessage = missingTerminalSignal
            ? t('status.unexpectedStop')
            : noFinalAnswer
                ? t('status.noFinalAnswer')
                : '';

        if (upstreamError || finalizationMessage) {
            ctx.finalizeError = upstreamError || new Error(finalizationMessage);
            if (!ctx.finalizeError.code) {
                ctx.finalizeError.code = noFinalAnswer ? 'NO_FINAL_ANSWER' : 'STREAM_INCOMPLETE';
            }
            ctx.finalizeError.recoveryContext = buildStreamRecoveryContext(ctx);
            const suppressRecoveryUI = ctx.options?.suppressRecoverableFinalAnswerUI
                && ['NO_FINAL_ANSWER', 'STREAM_INCOMPLETE', 'STREAM_PARSE_ERROR'].includes(ctx.finalizeError.code);
            if (!suppressRecoveryUI) {
                finalizeAssistantStatusCards(ctx.elementId, 'failed', finalizationMessage || upstreamError?.message || t('status.failed'));
                if (!historyContent) {
                    updateMessageContent(ctx.elementId, `**Error:** ${finalizationMessage || upstreamError?.message || t('status.failed')}`);
                }
            }
        } else if (ctx.currentlyReasoning) {
            finalizeReasoningStatus(ctx.elementId, 'failed', t('status.unexpectedStop'));
        } else if (getRunningToolCards(ctx.elementId).length > 0) {
            finalizeAssistantStatusCards(ctx.elementId, 'failed', t('status.failed'));
        }
    }

    const historyContent = sanitizeAssistantRenderText(ctx.fullText).trim();
    if (ctx.streamAborted && !historyContent && !ctx.hadReasoning && !ctx.hadToolActivity) {
        const shell = getAssistantMessageParts(ctx.elementId).activityShell;
        if (shell) {
            shell.hidden = true;
            shell.classList.remove('is-live');
        }
    } else if (!ctx.processingFinalized && !ctx.streamDetached && !ctx.streamRestartRequested) {
        ctx.processingFinalized = true;
        finalizeActivityShell(ctx.elementId, {
            durationMs: Math.max(0, Date.now() - ctx.requestStartedAt),
            outcome: ctx.finalizeError ? 'failed' : (ctx.streamAborted ? 'stopped' : 'done')
        });
    }
    const ownershipReserved = AppState.session.localStreamOwnershipReleased;
    const hasFinalizationFailure = !!ctx.finalizeError;

    if (historyContent && !hasFinalizationFailure && !ctx.streamAborted && !ctx.streamDetached && !ctx.streamRestartRequested && !ownershipReserved) {
        upsertChatMessageState({ role: 'assistant', content: historyContent, turnId: ctx.turnId });
        if (config.llmMode === 'stateful') {
            AppState.chat.stateful.turnCount += 1;
            AppState.chat.stateful.estimatedChars += historyContent.length;
        }
    }

    if (ctx.useStreamingTTS && !ctx.finalSpeechSynced) {
        if (historyContent && !hasFinalizationFailure && !ctx.streamRestartRequested && !ownershipReserved) {
            syncFinalizedStreamingTTS(ctx, historyContent);
        } else {
            finalizeStreamingTTS(ctx.speechBuffer);
        }
    }

    if (historyContent && !hasFinalizationFailure && !ctx.streamRestartRequested && !ownershipReserved) {
        finalizeMessageContent(ctx.elementId, historyContent);
        setAssistantActionBarReady(ctx.elementId);
    }

    if (AppState.chat.activeLocalAssistantId === ctx.elementId) {
        AppState.chat.activeLocalTurnId = '';
        AppState.chat.activeLocalAssistantId = '';
    }

    AppState.session.localStreamOwnershipReleased = false;
    syncWakeLock();

    return historyContent;
}

function extractFinalAssistantContentFromPayload(payload = {}) {
    const payloadMap = payload && typeof payload === 'object' ? payload : {};
    const result = payloadMap.result && typeof payloadMap.result === 'object' ? payloadMap.result : null;
    const output = Array.isArray(result?.output) ? result.output : [];
    const messageParts = output
        .filter((item) => item && item.type === 'message' && typeof item.content === 'string')
        .map((item) => item.content)
        .filter((content) => content.trim());
    if (messageParts.length > 0) {
        return messageParts.join('');
    }

    if (typeof payloadMap.final_assistant_content === 'string' && payloadMap.final_assistant_content.trim()) {
        return payloadMap.final_assistant_content;
    }

    return '';
}

function extractReasoningContentFromPayload(payload = {}) {
    const payloadMap = payload && typeof payload === 'object' ? payload : {};
    if (typeof payloadMap.reasoning_content === 'string' && payloadMap.reasoning_content.trim()) {
        return payloadMap.reasoning_content;
    }
    const result = payloadMap.result && typeof payloadMap.result === 'object' ? payloadMap.result : null;
    const output = Array.isArray(result?.output) ? result.output : [];
    const reasoningParts = output
        .filter((item) => item && item.type === 'reasoning' && typeof item.content === 'string')
        .map((item) => item.content)
        .filter((content) => content.trim());
    if (reasoningParts.length > 0) {
        return reasoningParts.join('\n\n');
    }

    return '';
}

function extractToolStateFromPayload(payload = {}) {
    const payloadMap = payload && typeof payload === 'object' ? payload : {};
    if (payloadMap.tool && typeof payloadMap.tool === 'object') {
        const tool = payloadMap.tool;
        const directState = {
            state: String(tool.state || 'success').trim() || 'success',
            summary: String(tool.summary || '').trim(),
            args: tool.args ?? null,
            toolName: String(tool.tool_name || tool.toolName || 'Tool').trim() || 'Tool',
            history: Array.isArray(tool.history) ? tool.history : []
        };
        return isMeaningfulToolState(directState) ? directState : null;
    }
    const result = payloadMap.result && typeof payloadMap.result === 'object' ? payloadMap.result : null;
    const output = Array.isArray(result?.output) ? result.output : [];
    const toolCalls = output.filter((item) => item && item.type === 'tool_call');
    if (toolCalls.length === 0) return null;

    const history = [];
    let toolName = '';
    let args = null;
    let state = 'success';

    toolCalls.forEach((item) => {
        const itemTool = String(item.tool || '').trim();
        if (itemTool) {
            toolName = itemTool;
        }
        if (item.arguments != null) {
            args = item.arguments;
            const detail = extractToolPreview(item.arguments, '', itemTool || toolName || 'Tool');
            if (detail) {
                const displayTool = formatToolDisplayName(itemTool || toolName || 'Tool');
                const signature = `${displayTool}::${detail}`;
                const last = history[history.length - 1];
                if (!last || last.signature !== signature) {
                    history.push({
                        signature,
                        tool: displayTool,
                        detail
                    });
                }
            }
        }
        if (typeof item.output === 'string' && !item.output.trim()) {
            state = 'failure';
        }
    });

    const extractedState = {
        state,
        summary: state === 'failure' ? t('tool.unknownError') : t('tool.executionFinished'),
        args,
        toolName: toolName || 'Tool',
        history
    };
    return isMeaningfulToolState(extractedState) ? extractedState : null;
}

function isMeaningfulToolState(toolState = null) {
    if (!toolState || typeof toolState !== 'object') return false;
    if (String(toolState.summary || '').trim()) return true;
    if (String(toolState.toolName || '').trim() && String(toolState.toolName || '').trim().toLowerCase() !== 'tool') return true;
    if (Array.isArray(toolState.history) && toolState.history.some((entry) => String(entry?.tool || '').trim() || String(entry?.detail || '').trim())) return true;
    if (toolState.args != null) {
        if (typeof toolState.args === 'string') return toolState.args.trim().length > 0;
        if (typeof toolState.args === 'object') {
            try {
                const serialized = JSON.stringify(toolState.args);
                return !!serialized && serialized !== '{}' && serialized !== '[]' && serialized !== 'null';
            } catch (_) {
                return true;
            }
        }
        return true;
    }
    return false;
}

function normalizeSessionTurnSnapshot(turn = {}) {
    const raw = turn && typeof turn === 'object' ? turn : {};
    const reasoningRaw = raw.reasoning && typeof raw.reasoning === 'object' ? raw.reasoning : {};
    const toolRaw = raw.tool && typeof raw.tool === 'object' ? raw.tool : null;
    const skillsRaw = Array.isArray(raw.skills) ? raw.skills : [];
    return {
        turn_id: String(raw.turn_id || raw.turnId || '').trim(),
        status: String(raw.status || '').trim(),
        user_content: String(raw.user_content || '').trim(),
        assistant_content: String(raw.assistant_content || ''),
        processing_duration_ms: Number(raw.processing_duration_ms || reasoningRaw.processing_duration_ms || 0),
        task: raw.task && typeof raw.task === 'object' ? raw.task : null,
        reasoning: {
            state: String(reasoningRaw.state || '').trim(),
            content: String(reasoningRaw.content || raw.reasoning_content || ''),
            duration_ms: Number(reasoningRaw.duration_ms || raw.reasoning_duration_ms || 0),
            processing_duration_ms: Number(reasoningRaw.processing_duration_ms || raw.processing_duration_ms || 0),
            accumulated_ms: Number(reasoningRaw.accumulated_ms || raw.reasoning_accumulated_ms || 0),
            current_phase_ms: Number(reasoningRaw.current_phase_ms || raw.reasoning_current_phase_ms || 0)
        },
        skills: skillsRaw.map((skill) => ({
            namespace: String(skill?.namespace || skill?.name || '').trim(),
            name: String(skill?.name || '').trim(),
            display_name: String(skill?.display_name || skill?.name || '').trim()
        })).filter((skill) => skill.namespace),
        tool: toolRaw ? {
            state: String(toolRaw.state || '').trim(),
            summary: String(toolRaw.summary || '').trim(),
            args: toolRaw.args ?? null,
            tool_name: String(toolRaw.tool_name || toolRaw.toolName || '').trim(),
            history: Array.isArray(toolRaw.history) ? toolRaw.history : []
        } : null
    };
}

function buildLegacySessionViewsFromTurns(turns = []) {
    const messages = [];
    const tool_cards = {};
    turns.forEach((turn) => {
        const normalized = normalizeSessionTurnSnapshot(turn);
        if (!normalized.turn_id) return;
        messages.push({
            turn_id: normalized.turn_id,
            user_content: normalized.user_content,
            assistant_content: normalized.assistant_content,
            processing_duration_ms: normalized.processing_duration_ms,
            reasoning_content: normalized.reasoning.content,
            reasoning_duration_ms: normalized.reasoning.duration_ms,
            reasoning_accumulated_ms: normalized.reasoning.accumulated_ms,
            reasoning_current_phase_ms: normalized.reasoning.current_phase_ms
        });
        if (normalized.tool) {
            tool_cards[normalized.turn_id] = {
                state: normalized.tool.state,
                summary: normalized.tool.summary,
                args: normalized.tool.args,
                tool_name: normalized.tool.tool_name,
                history: normalized.tool.history
            };
        }
    });
    return { messages, tool_cards };
}

function getSessionSnapshotTurns(sessionUISnapshot = {}) {
    const turns = Array.isArray(sessionUISnapshot?.turns) ? sessionUISnapshot.turns : [];
    if (turns.length > 0) {
        return turns.map((turn) => normalizeSessionTurnSnapshot(turn)).filter((turn) => turn.turn_id);
    }
    const messages = Array.isArray(sessionUISnapshot?.messages) ? sessionUISnapshot.messages : [];
    return messages.map((item) => {
        const turnId = String(item?.turn_id || '').trim();
        const toolState = sessionUISnapshot?.tool_cards?.[turnId] || null;
        return normalizeSessionTurnSnapshot({
            turn_id: turnId,
            user_content: item?.user_content || '',
            assistant_content: item?.assistant_content || '',
            processing_duration_ms: item?.processing_duration_ms || 0,
            reasoning_content: item?.reasoning_content || '',
            reasoning_duration_ms: item?.reasoning_duration_ms || 0,
            reasoning_accumulated_ms: item?.reasoning_accumulated_ms || 0,
            reasoning_current_phase_ms: item?.reasoning_current_phase_ms || 0,
            tool: toolState
        });
    }).filter((turn) => turn.turn_id);
}

// ============================================================================
// i18n Translation System
// ============================================================================

function extractRuntimeErrorMessage(errorLike) {
    if (typeof errorLike === 'string') {
        return errorLike.trim();
    }
    if (errorLike && typeof errorLike === 'object' && typeof errorLike.message === 'string') {
        return errorLike.message.trim();
    }
    return '';
}

function getLocalizedRuntimeErrorMessage(errorLike) {
    const rawMessage = extractRuntimeErrorMessage(errorLike);
    if (!rawMessage) return '';

    if (rawMessage.startsWith('LM_STUDIO_AUTH_ERROR: ')) {
        return t('error.authFailed') + rawMessage.replace('LM_STUDIO_AUTH_ERROR: ', '');
    }
    if (rawMessage.startsWith('LM_STUDIO_CONTEXT_ERROR: ')) {
        return t('error.contextExceeded');
    }
    if (rawMessage.startsWith('LM_STUDIO_VISION_ERROR: ')) {
        return t('error.visionNotSupported');
    }
    return '';
}

function t(key) {
    return translateKey(config.language || 'ko', key);
}

function applyTranslations() {
    const lang = config.language || 'ko';
    applyI18nTranslations({ language: lang, root: document });
    const langSelect = document.getElementById('cfg-lang');
    if (langSelect) langSelect.value = lang;
    if (savedLibrarySearchInput) {
        savedLibrarySearchInput.placeholder = t('library.searchPlaceholder');
    }
    renderContextStrategyOptions();
    updateMessageInputPlaceholder();
    renderSavedLibraryList();
    syncTemperatureUI();
}

function setLanguage(lang) {
    config.language = lang;
    persistClientConfig();
    applyTranslations();
    renderReasoningControl();
    syncTemperatureUI();
}

// ============================================================================
// Screen Wake Lock API
// ============================================================================

// Audio Context & Wake Lock Recovery for iOS/PWA
document.addEventListener('visibilitychange', async () => {
    if (document.visibilityState === 'visible') {
        console.log('[Audio] App foregrounded, checking recovery...');

        // Re-acquire Wake Lock if it should be active
        syncWakeLock();
    }
});

// Unlock audio context on first user interaction (critical for iOS)
const unlockAudio = () => {
    // We don't use Web Audio API directly for playback (using Audio element), 
    // but this pattern helps browser policies favorable to audio
    const audio = new Audio();
    audio.play().catch(() => { });
    document.removeEventListener('touchstart', unlockAudio);
    document.removeEventListener('click', unlockAudio);
    console.log('[Audio] Audio unlocked by user interaction');
};
document.addEventListener('touchstart', unlockAudio);
document.addEventListener('click', unlockAudio);
document.addEventListener('pointerup', (event) => {
    if (event.pointerType !== 'touch') return;
    const active = document.activeElement;
    if (active instanceof HTMLElement && active.matches('button, .icon-btn')) {
        active.blur();
    }
});

function scheduleHeaderIconButtonBlur(target) {
    if (!(target instanceof HTMLElement)) return;
    if (!target.matches('#chat-header .icon-btn')) return;

    window.setTimeout(() => {
        if (document.activeElement === target) {
            target.blur();
        }
    }, 180);

    window.setTimeout(() => {
        if (document.activeElement === target) {
            target.blur();
        }
    }, 1200);
}

document.addEventListener('click', (event) => {
    const button = event.target instanceof Element
        ? event.target.closest('#chat-header .icon-btn')
        : null;
    if (button instanceof HTMLElement) {
        scheduleHeaderIconButtonBlur(button);
    }
}, true);

document.addEventListener('touchend', (event) => {
    const touch = event.target instanceof Element
        ? event.target.closest('#chat-header .icon-btn')
        : null;
    if (touch instanceof HTMLElement) {
        scheduleHeaderIconButtonBlur(touch);
    }
}, { passive: true, capture: true });

document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
        closeModelPickerModal();
        closeMermaidDiagramModal();
    }
});

/**
 * Holistic sync for Screen Wake Lock based on app state
 */
async function syncWakeLock() {
    const shouldBeActive = !!(
        AppState.chat.isGenerating
        || AppState.audio.isPlayingQueue
        || AppState.input.isSTTActive
        || AppState.audio.streamingTTSActive
    );
    if (shouldBeActive) {
        await requestWakeLock();
    } else {
        await releaseWakeLock();
    }
}

async function requestWakeLock() {
    if (!('AppState.ui.wakeLock' in navigator)) return;
    if (AppState.ui.wakeLock) return; // Already acquired

    try {
        AppState.ui.wakeLock = await navigator.wakeLock.request('screen');
        console.info('[WakeLock] Screen Wake Lock acquired');

        AppState.ui.wakeLock.addEventListener('release', () => {
            console.info('[WakeLock] Screen Wake Lock released');
            const stillBusy = !!(
                AppState.chat.isGenerating
                || AppState.audio.isPlayingQueue
                || AppState.input.isSTTActive
                || AppState.audio.streamingTTSActive
            );
            if (document.visibilityState === 'visible' && stillBusy) {
                AppState.ui.wakeLock = null;
                setTimeout(() => syncWakeLock(), 1000);
            } else {
                AppState.ui.wakeLock = null;
            }
        });
    } catch (err) {
        if (err.name !== 'NotAllowedError') {
            console.warn('[WakeLock] Request failed:', err);
        }
        AppState.ui.wakeLock = null;
    }
}

async function releaseWakeLock() {
    if (!AppState.ui.wakeLock) return;
    try {
        const lock = AppState.ui.wakeLock;
        AppState.ui.wakeLock = null;
        await lock.release();
    } catch (err) {
        console.warn('[WakeLock] Release failed:', err);
    }
}

// ============================================================================
// Settings Modal Control
// ============================================================================

/**
 * Fetch available models from LLM server and populate dropdown
 */
function fetchModels() {
    return modelController.fetchModels();
}

function openSettingsModal() {
    const result = modelController.openSettingsModal();
    refreshWebPushStatus().catch(() => {});
    return result;
}

function closeSettingsModal() {
    return modelController.closeSettingsModal();
}

function normalizeTemperatureValue(value, fallback = null) {
    if (value === null || value === undefined || value === '' || value === 'auto') {
        return fallback;
    }
    const numeric = Number(value);
    if (!Number.isFinite(numeric)) {
        return fallback;
    }
    const clamped = clampNumber(numeric, 0, 1);
    if (clamped <= 0) {
        return null;
    }
    return Math.round(clamped * 10) / 10;
}

function formatTemperatureSettingLabel(value = config.temperature) {
    const normalized = normalizeTemperatureValue(value, null);
    return normalized === null ? t('setting.temperature.auto') : normalized.toFixed(1);
}

function syncTemperatureUI() {
    const triggerLabel = document.getElementById('cfg-temp-display');
    const slider = document.getElementById('temperature-modal-slider');
    const valueEl = document.getElementById('temperature-modal-value');
    const autoBtn = document.getElementById('temperature-modal-auto');
    const normalized = normalizeTemperatureValue(config.temperature, null);
    const sliderValue = normalized === null ? 0 : normalized;
    if (triggerLabel) triggerLabel.textContent = formatTemperatureSettingLabel(normalized);
    if (slider) slider.value = String(sliderValue);
    if (valueEl) valueEl.textContent = formatTemperatureSettingLabel(normalized);
    if (autoBtn) autoBtn.classList.toggle('btn-primary', normalized === null);
}

function openTemperatureModal() {
    syncTemperatureUI();
    document.getElementById('temperature-modal')?.classList.add('active');
}

function closeTemperatureModal() {
    document.getElementById('temperature-modal')?.classList.remove('active');
}

function setTemperatureAuto() {
    config.temperature = null;
    syncTemperatureUI();
    saveConfig(false);
}

function generateTurnId() {
    return `turn-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

function getUserBubbleTheme(themeId) {
    return USER_BUBBLE_THEMES[themeId] || USER_BUBBLE_THEMES.ocean;
}

function applyUserBubbleTheme() {
    const theme = getUserBubbleTheme(config.userBubbleTheme);
    const root = document.documentElement;
    root.style.setProperty('--user-bubble-gradient', theme.gradient);
    root.style.setProperty('--user-bubble-border', theme.border);
    root.style.setProperty('--user-bubble-shadow', theme.shadow);
    root.style.setProperty('--user-text-color', theme.text);
    root.style.setProperty('--send-btn-gradient', theme.gradient);
    root.style.setProperty('--send-btn-border', theme.border);
    root.style.setProperty('--send-btn-shadow', theme.shadow);
    root.style.setProperty('--send-btn-text-color', theme.icon || theme.text);
}

function renderUserBubbleThemeOptions() {
    const host = document.getElementById('user-bubble-theme-options');
    if (!host) return;

    host.innerHTML = Object.values(USER_BUBBLE_THEMES).map((theme, index) => {
        const selected = theme.id === (config.userBubbleTheme || 'ocean');
        const textColor = escapeAttr(theme.text);
        const gradient = escapeAttr(theme.gradient);
        return `
            <button
                type="button"
                class="theme-swatch-btn ${selected ? 'is-selected' : ''}"
                role="radio"
                aria-checked="${selected ? 'true' : 'false'}"
                aria-label="Bubble theme ${index + 1}"
                data-theme-id="${theme.id}"
                onclick="selectUserBubbleTheme('${theme.id}')"
            >
                <div class="theme-swatch-preview" style="background: ${gradient}; color: ${textColor};">Aa</div>
            </button>
        `;
    }).join('');
}

function selectUserBubbleTheme(themeId) {
    if (!USER_BUBBLE_THEMES[themeId]) return;
    config.userBubbleTheme = themeId;
    applyUserBubbleTheme();
    renderUserBubbleThemeOptions();
    saveConfig(false);
}

function loadSavedTurns() {
    return savedLibraryController.loadSavedTurns();
}

function openSavedLibrary() {
    return savedLibraryController.openSavedLibrary();
}

function toggleSavedLibrary() {
    return savedLibraryController.toggleSavedLibrary();
}

function closeSavedLibrary() {
    return savedLibraryController.closeSavedLibrary();
}

function setupSavedLibrarySwipeGestures() {
    return savedLibraryController.setupSavedLibrarySwipeGestures();
}

function handleSavedLibrarySearch(value) {
    return savedLibraryController.handleSavedLibrarySearch(value);
}

function updateSavedLibrarySearchClearButton() {
    return savedLibraryController.updateSavedLibrarySearchClearButton();
}

function clearSavedLibrarySearch() {
    return savedLibraryController.clearSavedLibrarySearch();
}

function renderSavedLibraryList() {
    return savedLibraryController.renderSavedLibraryList();
}

function openSavedTurnModal(id) {
    return savedLibraryController.openSavedTurnModal(id);
}

function closeSavedTurnModal() {
    return savedLibraryController.closeSavedTurnModal();
}

function copySavedTurnResponse() {
    return savedLibraryController.copySavedTurnResponse();
}

function speakSavedTurnResponse(btn) {
    return savedLibraryController.speakSavedTurnResponse(btn);
}

function getActiveComposerBackgroundTask() {
    for (const task of AppState.ui.composerBackgroundTasks.values()) {
        if (task?.active) return task;
    }
    return null;
}

function updateComposerBackgroundTaskUI() {
    const hasBackgroundTask = !!getActiveComposerBackgroundTask();
    inputContainer?.classList.toggle('has-background-task', hasBackgroundTask && !AppState.chat.isGenerating && !AppState.ui.progress.active);
    updateMessageInputPlaceholder();
}

function setComposerBackgroundTask(id, task = {}) {
    if (!id) return;
    AppState.ui.composerBackgroundTasks.set(id, {
        id,
        active: true,
        label: task.label || '',
        abortController: task.abortController || null
    });
    updateComposerBackgroundTaskUI();
}

function clearComposerBackgroundTask(id, { abort = false } = {}) {
    if (!id) return;
    const existing = AppState.ui.composerBackgroundTasks.get(id);
    if (abort) {
        existing?.abortController?.abort?.();
    }
    AppState.ui.composerBackgroundTasks.delete(id);
    updateComposerBackgroundTaskUI();
}

function cancelComposerBackgroundTasks(reason = 'user-interrupt') {
    savedLibraryController.cancelBackgroundTasks(reason);
    for (const [id, task] of AppState.ui.composerBackgroundTasks.entries()) {
        task?.abortController?.abort?.(reason);
        AppState.ui.composerBackgroundTasks.delete(id);
    }
    updateComposerBackgroundTaskUI();
}

function isLikelyStreamDetachError(err) {
    const message = String(err?.message || err || '').toLowerCase();
    return err?.name === 'TypeError'
        || message.includes('load failed')
        || message.includes('fetch failed')
        || message.includes('failed to fetch')
        || message.includes('networkerror')
        || message.includes('network error')
        || message.includes('the network connection was lost');
}

function startEditSavedTurnTitle() {
    return savedLibraryController.startEditSavedTurnTitle();
}

function cancelEditSavedTurnTitle() {
    return savedLibraryController.cancelEditSavedTurnTitle();
}

function saveEditedSavedTurnTitle() {
    return savedLibraryController.saveEditedSavedTurnTitle();
}

function buildSavedTurnTitleRequestPayload(extra = {}) {
    const payload = {
        model_id: config.model || '',
        secondary_model: config.secondaryModel || '',
        api_token: config.apiToken || '',
        llm_mode: config.llmMode || 'standard',
        ...extra
    };
    const temperature = getConfiguredTemperature();
    if (temperature !== null) {
        payload.temperature = temperature;
    }
    return payload;
}

function saveTurn(promptText, responseText) {
    return savedLibraryController.saveTurn(promptText, responseText);
}

function deleteSavedTurn(id) {
    return savedLibraryController.deleteSavedTurn(id);
}

function refreshSavedTurnTitleById(id) {
    return savedLibraryController.refreshSavedTurnTitleById(id);
}

function getTurnDataFromAssistantButton(btn) {
    const messageEl = btn?.closest('.message.assistant');
    const turnId = messageEl?.dataset.turnId;
    if (!turnId) {
        console.warn('[SavedTurn] Missing turnId on assistant button', { button: btn, messageEl });
        return null;
    }

    const userEl = findTurnMessageElement(turnId, 'user')?.querySelector('.message-bubble');
    const responseEl = messageEl.querySelector('.markdown-body');
    const committedResponseEl = responseEl?.querySelector('.markdown-committed');
    const pendingResponseEl = responseEl?.querySelector('.markdown-pending');
    const userMessage = AppState.chat.messages.find((entry) => entry?.role === 'user' && entry?.turnId === turnId);
    const assistantMessage = [...AppState.chat.messages].reverse().find((entry) => entry?.role === 'assistant' && entry?.turnId === turnId);

    const promptText = (userEl?.innerText || userMessage?.content || '').trim();
    const responseMarkdownSource = (
        committedResponseEl?.dataset?.markdownSource
        || responseEl?.dataset?.markdownSource
        || messageEl?._streamRenderState?.committedText
        || assistantMessage?.content
        || pendingResponseEl?.dataset?.markdownSource
        || responseEl?.innerText
        || ''
    ).trim();
    console.log('[SavedTurn] Extracted turn data candidates', {
        turnId,
        hasUserElement: !!userEl,
        hasResponseElement: !!responseEl,
        hasCommittedMarkdownSource: !!committedResponseEl?.dataset?.markdownSource,
        hasStreamingCommittedText: !!messageEl?._streamRenderState?.committedText,
        userMessageLen: (userMessage?.content || '').trim().length,
        assistantMessageLen: (assistantMessage?.content || '').trim().length,
        promptLen: promptText.length,
        responseLen: responseMarkdownSource.length,
        responsePreview: responseMarkdownSource.slice(0, 120)
    });
    if (!promptText || !responseMarkdownSource) {
        console.warn('[SavedTurn] Turn data incomplete', {
            turnId,
            promptText,
            responseText: responseMarkdownSource,
            userHtml: userEl?.outerHTML || null,
            responseHtml: responseEl?.outerHTML || null
        });
        return null;
    }
    return {
        promptText,
        responseText: responseMarkdownSource
    };
}

/**
 * Handle certificate download
 */
async function downloadCertificate() {
    try {
        const response = await fetch('/api/cert/download', { credentials: 'include' });
        if (!response.ok) throw new Error('Failed to download certificate');

        const blob = await response.blob();
        const url = window.URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = 'cert.pem';
        document.body.appendChild(a);
        a.click();
        window.URL.revokeObjectURL(url);
        document.body.removeChild(a);
    } catch (err) {
        console.error('[Cert] Download failed:', err);
        alert('인증서 다운로드 실패: ' + err.message);
    }
}

// Chat State
// Audio State
// DOM Elements
const chatMessages = document.getElementById('chat-messages');
const chatRestoreOverlay = document.getElementById('chat-restore-overlay');
const AUTO_SCROLL_THRESHOLD_PX = 80;
const scrollToBottomBtn = document.getElementById('scroll-to-bottom-btn');



function readChatScrollMetrics() {
    if (!chatMessages) {
        return { ...chatScrollMetrics };
    }
    const scrollTop = chatMessages.scrollTop;
    const scrollHeight = chatMessages.scrollHeight;
    const clientHeight = chatMessages.clientHeight;
    const distanceFromBottom = scrollHeight - clientHeight - scrollTop;
    return {
        scrollTop,
        scrollHeight,
        clientHeight,
        distanceFromBottom,
        nearBottom: distanceFromBottom <= AUTO_SCROLL_THRESHOLD_PX,
        longScrollable: (scrollHeight - clientHeight) > Math.max(320, Math.round(window.innerHeight * 0.45))
    };
}

function getStreamingScrollMode() {
    const mode = String(config.streamingScrollMode || 'auto').trim().toLowerCase();
    return mode === 'label-top' ? 'label-top' : 'auto';
}

function commitChatScrollMetrics(metrics) {
    AppState.ui.scroll.metrics = metrics;
    AppState.ui.scroll.lastObservedHeight = metrics.scrollHeight;
    return AppState.ui.scroll.metrics;
}

function refreshChatScrollMetrics() {
    return commitChatScrollMetrics(readChatScrollMetrics());
}

if (chatMessages) refreshChatScrollMetrics();
const messageInput = document.getElementById('message-input');
if (messageInput) {
    messageInput.setAttribute('name', 'chat_prompt_input');
    messageInput.setAttribute('autocomplete', 'off');
    messageInput.setAttribute('autocorrect', 'off');
    messageInput.setAttribute('autocapitalize', 'none');
    messageInput.setAttribute('spellcheck', 'false');
    messageInput.setAttribute('enterkeyhint', 'send');
    messageInput.setAttribute('data-form-type', 'other');
    messageInput.setAttribute('data-lpignore', 'true');
    messageInput.setAttribute('aria-autocomplete', 'none');
}
const sendBtn = document.getElementById('send-btn');
const imagePreviewVal = document.getElementById('image-preview');
const previewContainer = document.getElementById('preview-container');
const chatProgressDock = document.getElementById('chat-progress-dock');
const inputArea = document.getElementById('input-area');
const inputContainer = document.querySelector('#input-area .input-container');
const reasoningControlBar = document.getElementById('reasoning-control-bar');
const composerReasoningSelect = document.getElementById('composer-reasoning-select');
const inlineMicBtn = document.getElementById('inline-mic-btn');
const statefulBudgetIndicator = document.getElementById('stateful-budget-indicator');
const savedLibraryView = document.getElementById('saved-library-view');
const savedLibraryList = document.getElementById('saved-library-list');
const savedLibrarySearchInput = document.getElementById('saved-library-search');
const savedTurnModal = document.getElementById('saved-turn-modal');
const savedTurnModalTitleView = document.getElementById('saved-turn-inline-title-view');
const savedTurnModalTitleEdit = document.getElementById('saved-turn-inline-title-edit');
const savedTurnModalTitleInput = document.getElementById('saved-turn-inline-title-input');
const savedTurnModalTitleSaveBtn = document.getElementById('saved-turn-inline-title-save');
const savedTurnModalTitleCancelBtn = document.getElementById('saved-turn-inline-title-cancel');
const osTTSVoiceSelect = document.getElementById('cfg-os-tts-voice');
const ttsStatusBar = document.getElementById('tts-status-bar');
let chatUIController = null;
let chatStreamingController = null;
let progressController = null;
let micController = null;
let reasoningLiveTimer = null;
let chatSessionViewEpoch = 0;

function bumpChatSessionViewEpoch() {
    chatSessionViewEpoch += 1;
    return chatSessionViewEpoch;
}

function isSessionMatchingActiveView(_sessionOrId) {
    return true;
}

function snapChatToBottomImmediate() {
    if (!chatMessages) return;
    const snap = () => {
        if (!chatMessages) return;
        chatUIController?.scrollToBottom?.(true, { immediate: true });
        chatMessages.scrollTop = Math.max(0, chatMessages.scrollHeight - chatMessages.clientHeight);
        updateScrollToBottomButton();
    };
    snap();
    window.requestAnimationFrame(() => {
        snap();
        window.requestAnimationFrame(snap);
    });
}

function isInNewChatDraftMode() {
    return false;
}

function syncTTSStatusBar() {
    if (!ttsStatusBar || !window.DKSTCards?.updateTTSStatusBar) return;
    const isActive = !!(AppState.audio.isPlayingQueue || AppState.audio.streamingTTSActive || AppState.audio.currentAudio);
    const state = !isActive
        ? 'idle'
        : (AppState.audio.playbackStatus === 'playing' ? 'playing' : 'loading');
    window.DKSTCards.updateTTSStatusBar(ttsStatusBar, {
        state,
        label: AppState.audio.activeVoiceLabel || '',
        detail: AppState.audio.activeTTSSessionLabel || '',
        t,
        onStop: () => stopAllAudio()
    });
}

function getTTSPlaybackState() {
    return {
        currentAudio: AppState.audio.currentAudio,
        currentAudioBtn: AppState.audio.currentAudioBtn,
        audioWarmup: AppState.audio.audioWarmup,
        ttsQueue: AppState.audio.ttsQueue,
        activeTTSSessionLabel: AppState.audio.activeTTSSessionLabel,
        currentAudioPlaybackController: AppState.audio.currentAudioPlaybackController,
        isPlayingQueue: AppState.audio.isPlayingQueue,
        streamingTTSActive: AppState.audio.streamingTTSActive,
        streamingTTSCommittedIndex: AppState.audio.streamingTTSCommittedIndex,
        streamingTTSBuffer: AppState.audio.streamingTTSBuffer,
        ttsSessionId: AppState.audio.ttsSessionId,
        ttsSynthesisSpeed: AppState.audio.ttsSynthesisSpeed
    };
}

function setTTSPlaybackState(patch = {}) {
    if (Object.prototype.hasOwnProperty.call(patch, 'currentAudio')) AppState.audio.currentAudio = patch.currentAudio;
    if (Object.prototype.hasOwnProperty.call(patch, 'currentAudioBtn')) AppState.audio.currentAudioBtn = patch.currentAudioBtn;
    if (Object.prototype.hasOwnProperty.call(patch, 'audioWarmup')) AppState.audio.audioWarmup = patch.audioWarmup;
    if (Object.prototype.hasOwnProperty.call(patch, 'ttsQueue')) AppState.audio.ttsQueue = patch.ttsQueue;
    if (Object.prototype.hasOwnProperty.call(patch, 'activeTTSSessionLabel')) AppState.audio.activeTTSSessionLabel = patch.activeTTSSessionLabel;
    if (Object.prototype.hasOwnProperty.call(patch, 'currentAudioPlaybackController')) AppState.audio.currentAudioPlaybackController = patch.currentAudioPlaybackController;
    if (Object.prototype.hasOwnProperty.call(patch, 'isPlayingQueue')) AppState.audio.isPlayingQueue = patch.isPlayingQueue;
    if (Object.prototype.hasOwnProperty.call(patch, 'streamingTTSActive')) AppState.audio.streamingTTSActive = patch.streamingTTSActive;
    if (Object.prototype.hasOwnProperty.call(patch, 'streamingTTSCommittedIndex')) AppState.audio.streamingTTSCommittedIndex = patch.streamingTTSCommittedIndex;
    if (Object.prototype.hasOwnProperty.call(patch, 'streamingTTSBuffer')) AppState.audio.streamingTTSBuffer = patch.streamingTTSBuffer;
    if (Object.prototype.hasOwnProperty.call(patch, 'ttsSessionId')) AppState.audio.ttsSessionId = patch.ttsSessionId;
    if (Object.prototype.hasOwnProperty.call(patch, 'ttsSynthesisSpeed')) AppState.audio.ttsSynthesisSpeed = patch.ttsSynthesisSpeed;
    if (Object.prototype.hasOwnProperty.call(patch, 'playbackStatus')) AppState.audio.playbackStatus = patch.playbackStatus;
    if (Object.prototype.hasOwnProperty.call(patch, 'activeVoiceLabel')) AppState.audio.activeVoiceLabel = patch.activeVoiceLabel;
    syncTTSStatusBar();
}

const ttsController = appTTS.createTTSController({
    refs: {
        osTTSVoiceSelect
    },
    deps: {
        getActiveStreamingMessageId: () => AppState.ui.activeStreamingMessageId,
        config,
        escapeAttr,
        escapeHtml,
        getAudioCache: () => ttsAudioCache,
        getCachedAudioPromise: (text) => ttsAudioCache.get(text),
        getPlaybackState: () => getTTSPlaybackState(),
        getSpeakableTextFromMarkdownHost: (host) => getSpeakableTextFromMarkdownHost(host),
        getToastBottomOffset,
        onCombinedQueueConsumed: (texts) => {
            texts.forEach((text) => {
                if (AppState.audio.ttsQueue[0] === text) {
                    AppState.audio.ttsQueue.shift();
                } else {
                    const idx = AppState.audio.ttsQueue.indexOf(text);
                    if (idx >= 0) AppState.audio.ttsQueue.splice(idx, 1);
                }
            });
        },
        onDetachCurrentAudioPlaybackListeners: () => detachCurrentAudioPlaybackListeners(),
        onProcessQueue: () => processTTSQueue(),
        onSetAssistantActionBarReady: (elementId) => setAssistantActionBarReady(elementId),
        onSyncCurrentAudioButtonUI: () => syncCurrentAudioButtonUI(),
        onSyncWakeLock: () => syncWakeLock(),
        setPlaybackState: (patch) => setTTSPlaybackState(patch),
        t
    }
});
const modelController = appModels.createModelController({
    refs: {
        composerReasoningSelect,
        reasoningControlBar,
        scrollToBottomBtn
    },
    deps: {
        DEFAULT_REASONING_OPTIONS,
        config,
        escapeAttr,
        escapeHtml,
        isGenerating: () => AppState.chat.isGenerating,
        normalizeContextStrategyForMode,
        normalizeReasoningValue,
        persistClientConfig,
        saveConfig,
        showToast,
        t,
        triggerHaptic,
        updateComposerLayoutMetrics,
        updateReasoningControlVisibility,
        updateScrollToBottomButton,
        updateSettingsVisibility
    }
});
const transcriptLibraryController = window.DKSTTranscriptLibrary.createTranscriptLibrary({
    list: savedLibraryList, searchInput: savedLibrarySearchInput,
    getCurrentUser: () => AppState.session.currentUser,
    t, escapeHtml, escapeAttr, showToast, fallbackCopyTextToClipboard
});
const savedLibraryController = appSavedLibrary.createSavedLibraryController({
    refs: {
        savedLibraryView,
        savedLibraryList,
        savedLibrarySearchInput,
        savedTurnModal,
        savedTurnModalTitleView,
        savedTurnModalTitleEdit,
        savedTurnModalTitleInput,
        savedTurnModalTitleSaveBtn,
        savedTurnModalTitleCancelBtn
    },
    deps: {
        transcripts: transcriptLibraryController,
        buildSavedTurnTitleRequestPayload,
        broadcastSavedTurnsChange,
        clearComposerBackgroundTask,
        escapeAttr,
        escapeHtml,
        fallbackCopyTextToClipboard,
        getCurrentUser: () => AppState.session.currentUser,
        onOpenStateChange: () => updateScrollToBottomButton(),
        renderMarkdownIntoHost,
        setComposerBackgroundTask,
        showToast,
        speakMessage,
        t,
        triggerHaptic
    }
});
const sessionController = appSession.createSessionController({
    deps: {
        buildSessionFetchOptions,
        getCurrentUser: () => AppState.session.currentUser,
        onExternalConfigSync: () => syncServerConfig({ log: true }),
        onLLMActivitySyncState: (state) => applyExternalLLMActivityState(state),
        onSavedTurnsExternalSync: () => loadSavedTurns()
    }
});

savedTurnModalTitleInput?.addEventListener('keydown', (event) => {
    if (event.key === 'Enter') {
        event.preventDefault();
        saveEditedSavedTurnTitle();
    } else if (event.key === 'Escape') {
        event.preventDefault();
        cancelEditSavedTurnTitle();
    }
});

savedLibraryList?.addEventListener('touchmove', () => {
    if (document.activeElement === savedLibrarySearchInput) {
        savedLibrarySearchInput.blur();
    }
}, { passive: true });

savedLibraryList?.addEventListener('scroll', () => {
    if (document.activeElement === savedLibrarySearchInput) {
        savedLibrarySearchInput.blur();
    }
}, { passive: true });

function updateViewportMetrics() {
    const root = document.documentElement;
    const vv = window.visualViewport;
    const visibleHeight = vv ? vv.height : window.innerHeight;
    const offsetTop = vv ? vv.offsetTop : 0;
    const occupiedBottom = vv ? Math.max(0, window.innerHeight - (vv.height + vv.offsetTop)) : 0;
    const active = document.activeElement;
    const isEditable = active instanceof HTMLElement
        && (active.matches('textarea, input, [contenteditable="true"]') || active.isContentEditable);
    const now = Date.now();
    const keyboardSignalDetected = occupiedBottom > 120;
    const wasKeyboardOpen = document.body.classList.contains('keyboard-open');

    if (keyboardSignalDetected) {
        AppState.ui.lastKeyboardViewportSignalAt = now;
    }

    const keyboardLikelyOpen = keyboardSignalDetected
        || (wasKeyboardOpen && occupiedBottom > 56)
        || (isEditable && now - AppState.ui.lastKeyboardViewportSignalAt < 420);

    root.style.setProperty('--app-height', `${Math.round(visibleHeight + offsetTop)}px`);
    root.style.setProperty('--viewport-bottom-offset', `${Math.round(occupiedBottom)}px`);
    document.body.classList.toggle('keyboard-open', keyboardLikelyOpen);
    updateComposerLayoutMetrics();
    updateScrollToBottomButton();
}

function isIOSMobileEnvironment() {
    const ua = navigator.userAgent || '';
    return /iPad|iPhone|iPod/i.test(ua)
        || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
}

function isAndroidMobileEnvironment() {
    return /Android/i.test(navigator.userAgent || '');
}

function shouldAutoDismissMobileKeyboardOnSend() {
    return config.autoDismissMobileKeyboard === true
        && (isIOSMobileEnvironment() || isAndroidMobileEnvironment());
}

function dismissMobileKeyboardAfterSend() {
    if (!shouldAutoDismissMobileKeyboardOnSend()) return;

    const activeElement = document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null;
    const editableElement = activeElement
        && (activeElement.matches('textarea, input, [contenteditable="true"]') || activeElement.isContentEditable)
        ? activeElement
        : null;
    const blurTarget = editableElement || messageInput;

    window.setTimeout(() => {
        blurTarget?.blur?.();
        updateViewportMetrics();

        if (isIOSMobileEnvironment()) {
            window.setTimeout(() => {
                window.scrollTo(0, 0);
                updateViewportMetrics();
            }, 120);
        }
    }, 0);
}

function restoreChatScrollPosition(scrollTop) {
    if (!chatMessages || !Number.isFinite(scrollTop)) return;
    const nextTop = Math.max(0, scrollTop);

    const apply = () => {
        chatMessages.scrollTop = nextTop;
        updateScrollToBottomButton();
    };

    requestAnimationFrame(() => {
        apply();
        requestAnimationFrame(apply);
    });
}

function runAfterViewportStabilizes(callback, { maxWaitMs = 420, requiredStableFrames = 2 } = {}) {
    if (typeof callback !== 'function') return () => { };

    const controller = new AbortController();
    let finished = false;
    let rafId = 0;
    let stableFrames = 0;
    let lastSignature = '';
    let timeoutId = 0;

    const getSignature = () => {
        const viewportHeight = Math.round(window.visualViewport?.height || window.innerHeight || 0);
        const viewportOffsetTop = Math.round(window.visualViewport?.offsetTop || 0);
        const scrollHeight = Math.round(chatMessages?.scrollHeight || 0);
        return `${viewportHeight}:${viewportOffsetTop}:${scrollHeight}`;
    };

    const cleanup = () => {
        controller.abort();
        if (rafId) cancelAnimationFrame(rafId);
        if (timeoutId) clearTimeout(timeoutId);
    };

    const finish = () => {
        if (finished) return;
        finished = true;
        cleanup();
    };

    const tick = () => {
        if (finished) return;
        callback();
        const signature = getSignature();
        if (signature === lastSignature) {
            stableFrames += 1;
        } else {
            stableFrames = 0;
            lastSignature = signature;
        }
        if (stableFrames >= requiredStableFrames) {
            finish();
            return;
        }
        rafId = requestAnimationFrame(tick);
    };

    if (window.visualViewport) {
        window.visualViewport.addEventListener('resize', callback, { signal: controller.signal });
        window.visualViewport.addEventListener('scroll', callback, { signal: controller.signal });
    }
    window.addEventListener('resize', callback, { passive: true, signal: controller.signal });

    timeoutId = window.setTimeout(() => {
        callback();
        finish();
    }, maxWaitMs);

    rafId = requestAnimationFrame(tick);
    return finish;
}

function scheduleInputScrollRepair(scrollTop) {
    if (!Number.isFinite(scrollTop)) return;
    runAfterViewportStabilizes(() => {
        restoreChatScrollPosition(scrollTop);
    });
}

function focusMessageInput({ preserveChatScroll = true } = {}) {
    if (!messageInput) return;
    const previousScrollTop = preserveChatScroll ? (chatMessages?.scrollTop ?? null) : null;

    requestAnimationFrame(() => {
        if (document.activeElement !== messageInput) {
            try {
                messageInput.focus({ preventScroll: true });
            } catch (_) {
                messageInput.focus();
            }
        }
        if (previousScrollTop != null) {
            restoreChatScrollPosition(previousScrollTop);
        }
    });
}

function maintainInputFocusAfterTouch() {
    if (!messageInput) return;
    if (document.activeElement === messageInput) return;
    focusMessageInput({ preserveChatScroll: true });
}

function ensureChatRestoredToLatest() {
    scrollToBottom(true, { immediate: true });
    runAfterViewportStabilizes(() => {
        scrollToBottom(true, { immediate: true });
    }, { maxWaitMs: 360, requiredStableFrames: 1 });
}

if (window.visualViewport) {
    window.visualViewport.addEventListener('resize', updateViewportMetrics);
    window.visualViewport.addEventListener('scroll', updateViewportMetrics);
}
window.addEventListener('resize', updateViewportMetrics, { passive: true });
window.addEventListener('orientationchange', updateViewportMetrics);
updateViewportMetrics();

async function unlockAudioContext() {
    return ttsController.unlockAudioContext();
}

/**
 * Update Media Session Metadata
 */
function updateMediaSessionMetadata(text) {
    return ttsController.updateMediaSessionMetadata(text);
}

function clearMediaSessionMetadata() {
    return ttsController.clearMediaSessionMetadata();
}

function readWavHeader(view) {
    return ttsController.readWavHeader(view);
}

function concatenateWavArrayBuffers(buffers) {
    return ttsController.concatenateWavArrayBuffers(buffers);
}

async function combinePlayableChunks(primaryUrl, queuedTexts, synthesisSpeed = config.ttsSpeed) {
    return ttsController.combinePlayableChunks(primaryUrl, queuedTexts, synthesisSpeed);
}


// Initialization
document.addEventListener('DOMContentLoaded', async () => {
    updateViewportMetrics();
    closeSavedLibrary();
    setupSavedLibrarySwipeGestures();
    updateMessageInputPlaceholder();
    // Check authentication first
    await checkAuth();

    // Initial Config Load
    try {
        loadConfig();
    } catch (e) {
        console.error("Config load failed, using defaults:", e);
    }
    setupWebThemeMediaListener();

    fetchModels().catch(console.warn); // Fetch models in background

    await loadVoiceStyles(); // Fetch voice styles
    initOSTTSVoiceLoading();
    await syncServerConfig({ log: true }); // Sync with server
    sessionController.setupSyncListeners();
    setupEventListeners();
    initServerControl();
    if (window.runtime?.EventsOn) {
        window.runtime.EventsOn('llm-activity', (state) => {
            AppState.chat.passive.llmBusy = !!state?.busy;
            syncGlobalLLMComposerUI();
        });
    }
    sessionController.setupLLMActivitySyncListener();

    // Setup Markdown
    marked.setOptions({
        gfm: true,
        breaks: true,
        highlight: function (code, lang) {
            const hljs = window.hljs;
            if (!hljs) return code;
            const language = lang && hljs.getLanguage(lang) ? lang : 'plaintext';
            return hljs.highlight(code, { language }).value;
        },
        langPrefix: 'hljs language-'
    });

    if (window.markdownEngineReady?.then) {
        window.markdownEngineReady.then((renderer) => {
            if (!renderer?.render) return;
            rerenderAllMarkdownHosts();
        }).catch((error) => {
            console.warn('[Markdown] remark renderer warm-up failed', error);
        });
    }

    // Initial chat restore first, then startup/health UI only if needed.
    try {
        await bootstrapInitialChatView();
    } catch (e) {
        console.warn('Initial chat bootstrap failed:', e);
    }
    startServerReconnectWatcher({ immediate: true });
    startSessionReconcileWatcher();

    // Start Location Tracking
    updateUserLocation();
    setInterval(updateUserLocation, 300000); // Update every 5 mins

    // Register Service Worker for PWA
    if ('serviceWorker' in navigator) {
        window.addEventListener('load', () => {
            navigator.serviceWorker.register('/sw.js?v=10')
                .then(reg => {
                    console.log('[PWA] Service Worker registered:', reg.scope);
                    refreshWebPushStatus().catch(() => {});
                })
                .catch(err => console.warn('[PWA] Service Worker failed:', err));
        });
        navigator.serviceWorker.addEventListener('message', (event) => {
            const payload = event.data;
            if (!payload || payload.type !== 'open-timer-session') return;
            try {
                restartChatSessionEventStream();
                scheduleForegroundSessionRefresh('push-notification-click');
            } catch (err) {
                console.warn('[PWA] Failed to refresh session on notification click:', err);
            }
        });
    }

    document.addEventListener('visibilitychange', () => {
        if (document.hidden) {
            stopSTT({ suppressAutoSend: true, forceAbort: true });
            relinquishLocalStreamOwnership('document-hidden');
            cancelComposerBackgroundTasks('document-hidden');
            clearReconnectWatchdog();
            clearForegroundSyncTimers();
            clearSessionReconcileTimer();
            stopChatSessionEventStream();
        } else {
            savedLibraryController.scheduleSavedTitleRefresh(800);
            restartChatSessionEventStream();
            scheduleForegroundSessionRefresh('visibility-visible');
            startServerReconnectWatcher({ immediate: true });
            startSessionReconcileWatcher({ immediate: true });
        }
    });

    window.addEventListener('pagehide', () => {
        stopSTT({ suppressAutoSend: true, forceAbort: true });
        relinquishLocalStreamOwnership('pagehide');
        stopChatSessionEventStream();
        clearServerReconnectWatcher();
        clearSessionReconcileTimer();
    });

    window.addEventListener('pageshow', () => {
        restartChatSessionEventStream();
        scheduleForegroundSessionRefresh('pageshow');
        startServerReconnectWatcher({ immediate: true });
        startSessionReconcileWatcher({ immediate: true });
    });

    window.addEventListener('focus', () => {
        if (!AppState.session.eventStreamConnected) {
            restartChatSessionEventStream();
        }
        scheduleForegroundSessionRefresh('focus');
    });

    window.addEventListener('online', () => {
        if (!AppState.session.eventStreamConnected) {
            restartChatSessionEventStream();
        }
        scheduleForegroundSessionRefresh('online');
        startServerReconnectWatcher({ immediate: true });
    });
});

// Current user state

function isPassiveServerSession(session = AppState.session.currentCache) {
    return !!session
        && session.Status === 'running'
        && !AppState.chat.abortController;
}

function getPassiveSyncWaitingText() {
    return t('chat.passiveSyncWaiting');
}

function getPassiveGenerationLabel(phase = '') {
    const normalized = String(phase || '').trim().toLowerCase();
    if (normalized === 'tool_call') {
        return t('chat.passiveSyncTool');
    }
    if (normalized === 'thinking') {
        return t('chat.passiveSyncThinking');
    }
    return getPassiveSyncWaitingText();
}

function syncPassiveGenerationUI(session = AppState.session.currentCache, phase = '') {
    const isPassiveRunning = isPassiveServerSession(session);
    inputContainer?.classList.toggle('is-passive-generating', isPassiveRunning);
    if (!isPassiveRunning) {
        AppState.chat.passive.placeholder = '';
        clearComposerBackgroundTask('passive-server-chat');
        updateMessageInputPlaceholder();
        return;
    }
    AppState.chat.passive.placeholder = getPassiveGenerationLabel(phase);
    setComposerBackgroundTask('passive-server-chat', {
        label: AppState.chat.passive.placeholder
    });
    updateMessageInputPlaceholder();
}

function syncGlobalLLMComposerUI(session = AppState.session.currentCache) {
    const localGenerating = !!AppState.chat.abortController;
    const sessionRunning = AppState.chat.passive.sessionLLMRunning || String(session?.Status || '').trim().toLowerCase() === 'running';
    const active = localGenerating || sessionRunning || AppState.chat.passive.llmBusy || AppState.chat.passive.externalLLMBusy;
    const passiveBusy = sessionRunning && !localGenerating;

    inputContainer?.classList.toggle('is-llm-active', active);

    if (passiveBusy) {
        AppState.chat.passive.placeholder = getPassiveGenerationLabel(AppState.chat.passive.externalLLMPhase);
        inputContainer?.classList.add('is-passive-generating');
        setComposerBackgroundTask('passive-server-chat', {
            label: AppState.chat.passive.placeholder
        });
    } else if (!isPassiveServerSession()) {
        inputContainer?.classList.remove('is-passive-generating');
        AppState.chat.passive.placeholder = '';
        clearComposerBackgroundTask('passive-server-chat');
    }

    updateMessageInputPlaceholder();

    // Ensure the send button reflects the global active state
    // We call a variant that doesn't trigger syncGlobalLLMComposerUI again to avoid loop
    updateSendButtonStateCore();
}

function applyExternalLLMActivityState(state = {}) {
    AppState.chat.passive.externalLLMBusy = !!state?.busy;
    AppState.chat.passive.externalLLMPhase = String(state?.phase || '').trim().toLowerCase();
    if (!AppState.chat.passive.externalLLMBusy && !isPassiveServerSession()) {
        AppState.chat.passive.placeholder = '';
    }
    syncGlobalLLMComposerUI();
}

function broadcastLLMActivityState(busy, phase = 'answering') {
    return sessionController.broadcastLLMActivityState(busy, phase);
}

function ensurePassiveSyncPlaceholder(turnId = '', sessionId = 'default', eventSeq = 0, phase = '') {
    const resolvedTurnId = String(turnId || `server-turn-${sessionId || 'default'}-${eventSeq || '0'}`).trim();
    if (!resolvedTurnId) return '';

    AppState.session.replay.currentTurnId = resolvedTurnId;
    const assistantId = ensureServerReplayAssistant(resolvedTurnId, sessionId, eventSeq);
    if (!assistantId) return '';

    AppState.session.replay.currentAssistantId = assistantId;

    const assistantEl = document.getElementById(assistantId);
    const existingContent = AppState.session.replay.messageBuffers.get(assistantId) || assistantEl?._streamRenderState?.committedText || '';
    const isPlaceholder = existingContent === getPassiveSyncWaitingText();
    const hasRealContent = !!existingContent && !isPlaceholder;

    if (!hasRealContent) {
        AppState.session.replay.messageBuffers.delete(assistantId);
        AppState.session.replay.reasoningBuffers.delete(assistantId);
        updateSyncedMessageContent(assistantId, getPassiveSyncWaitingText(), { animate: false });
    }

    syncPassiveGenerationUI(AppState.session.currentCache, phase);

    const actionBar = assistantEl?.querySelector('.message-actions');
    if (actionBar) {
        actionBar.hidden = true;
        actionBar.classList.remove('is-ready', 'is-pending');
    }
    return assistantId;
}

function syncSnapshotUserMessages(session = AppState.session.currentCache) {
    if (AppState.session.isRestoring) return;
    if (isInNewChatDraftMode() || !isSessionMatchingActiveView(session)) return;
    const sessionUISnapshot = getCurrentChatSessionUISnapshot(session);
    const snapshotTurns = getSessionSnapshotTurns(sessionUISnapshot);
    if (snapshotTurns.length === 0) return;

    // Never insert user-only bubbles into an unhydrated view; full turn hydration
    // will render user and assistant messages together in order.
    const hasActiveLocalTurn = !!AppState.chat.activeLocalTurnId || !!AppState.chat.activeLocalAssistantId;
    if (!hasActiveLocalTurn && !hasSubstantiveAssistantMessages() && AppState.session.eventSeq === 0) {
        return;
    }

    snapshotTurns.forEach((turn, index) => {
        const turnId = String(turn?.turn_id || '').trim();
        const userContent = String(turn?.user_content || '').trim();
        if (!turnId || !userContent) return;
        let userEl = findTurnMessageElement(turnId, 'user');
        if (!userEl) {
            userEl = createMessageElement({ role: 'user', content: userContent, turnId });
        }

        const assistantEl = findTurnMessageElement(turnId, 'assistant');
        let anchor = assistantEl?.parentNode === chatMessages ? assistantEl : null;
        if (!anchor) {
            for (let nextIndex = index + 1; nextIndex < snapshotTurns.length; nextIndex += 1) {
                const nextTurnId = String(snapshotTurns[nextIndex]?.turn_id || '').trim();
                if (!nextTurnId) continue;
                anchor = findTurnMessageElement(nextTurnId, 'user')
                    || findTurnMessageElement(nextTurnId, 'assistant');
                if (anchor?.parentNode === chatMessages) break;
                anchor = null;
            }
        }

        if (userEl.parentNode !== chatMessages) {
            if (anchor) {
                chatMessages.insertBefore(userEl, anchor);
            } else {
                chatMessages.appendChild(userEl);
            }
            updateScrollToBottomButton();
        } else if (assistantEl?.parentNode === chatMessages) {
            const children = Array.from(chatMessages.children);
            const userIndex = children.indexOf(userEl);
            const assistantIndex = children.indexOf(assistantEl);
            if (userIndex > assistantIndex) {
                chatMessages.insertBefore(userEl, assistantEl);
                updateScrollToBottomButton();
            }
        } else if (anchor && !!(userEl.compareDocumentPosition(anchor) & Node.DOCUMENT_POSITION_PRECEDING)) {
            chatMessages.insertBefore(userEl, anchor);
            updateScrollToBottomButton();
        }
        if (assistantEl?.parentNode === chatMessages) {
            placeAssistantMessageForTurn(assistantEl, turnId);
        }
        const beforeTurnIds = snapshotTurns
            .slice(index + 1)
            .map((nextTurn) => String(nextTurn?.turn_id || '').trim())
            .filter(Boolean);
        upsertChatMessageState({ role: 'user', content: userContent, turnId }, { beforeTurnIds });
    });
}

function broadcastConfigSync() {
    return sessionController.broadcastConfigSync();
}

function dismissReconnectNoticeCard() {
    const reconnectMessages = Array.from(document.querySelectorAll('.message.has-reconnect-card'));
    reconnectMessages.forEach((msgEl) => {
        if (msgEl.classList.contains('is-dismissing')) return;
        msgEl.classList.add('is-dismissing');
        window.setTimeout(() => {
            if (msgEl.parentNode) {
                msgEl.remove();
            }
        }, 320);
    });
    AppState.session.reconnectCardVisible = false;
}

function clearReconnectWatchdog() {
    if (!AppState.session.reconnectWatchdogTimer) return;
    clearTimeout(AppState.session.reconnectWatchdogTimer);
    AppState.session.reconnectWatchdogTimer = null;
}

function markChatSessionRealtimeHealthy() {
    clearReconnectWatchdog();
    dismissReconnectNoticeCard();
}

function clearForegroundSyncTimers() {
    if (!AppState.session.foregroundSyncTimers.length) return;
    AppState.session.foregroundSyncTimers.forEach((timerId) => clearTimeout(timerId));
    AppState.session.foregroundSyncTimers = [];
}

function clearServerReconnectWatcher() {
    if (!AppState.session.serverReconnectTimer) return;
    clearTimeout(AppState.session.serverReconnectTimer);
    AppState.session.serverReconnectTimer = null;
}

function clearSessionReconcileTimer() {
    if (!AppState.session.sessionReconcileTimer) return;
    clearTimeout(AppState.session.sessionReconcileTimer);
    AppState.session.sessionReconcileTimer = null;
}

function startSessionReconcileWatcher({ immediate = false } = {}) {
    clearSessionReconcileTimer();

    const tick = async () => {
        if (document.hidden || !AppState.session.currentUser) {
            clearSessionReconcileTimer();
            return;
        }

        const lastActivityAt = Number(AppState.session.eventStreamLastActivityAt || 0);
        if (AppState.session.eventStreamConnected && lastActivityAt > 0 && Date.now() - lastActivityAt > 25000) {
            console.warn('[ChatSession] SSE heartbeat timed out; reconnecting stream.');
            restartChatSessionEventStream();
        }

        try {
            // Mobile browsers can retain a half-open SSE connection across a fast
            // server restart. Always reconcile persisted events as a safety net.
            await refreshSessionStateFromServer();
        } catch (error) {
            console.warn('[ChatSession] Periodic reconciliation failed:', error);
        } finally {
            if (!document.hidden && AppState.session.currentUser) {
                AppState.session.sessionReconcileTimer = window.setTimeout(tick, 12000);
            }
        }
    };

    AppState.session.sessionReconcileTimer = window.setTimeout(tick, immediate ? 0 : 12000);
}

async function probeServerReachability() {
    const controller = typeof AbortController === 'function' ? new AbortController() : null;
    const timeoutId = controller
        ? window.setTimeout(() => controller.abort(), 3500)
        : null;

    try {
        const response = await fetch('/api/health/live', {
            method: 'GET',
            credentials: 'include',
            cache: 'no-store',
            signal: controller?.signal
        });
        return response.ok;
    } catch (_) {
        return false;
    } finally {
        if (timeoutId) clearTimeout(timeoutId);
    }
}

function hasUserMessagesWithoutAssistantMessages() {
    if (!chatMessages) return false;
    return !!chatMessages.querySelector('.message.user')
        && !chatMessages.querySelector('.message.assistant:not(.has-startup-card)');
}

async function recoverAfterServerReconnect() {
    if (AppState.session.serverReconnectRecoveryPromise) {
        return AppState.session.serverReconnectRecoveryPromise;
    }

    AppState.session.serverReconnectRecoveryPromise = (async () => {
        try {
            await checkAuth();
            if (!AppState.session.currentUser) return;

            await syncServerConfig();
            restartChatSessionEventStream();

            if (hasUserMessagesWithoutAssistantMessages()) {
                resetServerChatReplayState();
            }
            await refreshSessionStateFromServer();
            dismissReconnectNoticeCard();
        } catch (error) {
            console.warn('[Reconnect] Server recovery failed:', error);
            showReconnectNoticeCard();
        } finally {
            AppState.session.serverReconnectRecoveryPromise = null;
        }
    })();

    return AppState.session.serverReconnectRecoveryPromise;
}

function startServerReconnectWatcher({ immediate = false } = {}) {
    clearServerReconnectWatcher();

    const tick = async () => {
        const wasUnreachable = AppState.session.lastServerReachable === false;
        const reachable = await probeServerReachability();
        AppState.session.lastServerReachable = reachable;

        if (reachable && wasUnreachable) {
            await recoverAfterServerReconnect();
        }

        const delay = reachable
            ? Math.max(8000, AppState.session.serverReconnectProbeIntervalMs * 3)
            : AppState.session.serverReconnectProbeIntervalMs;
        AppState.session.serverReconnectTimer = window.setTimeout(tick, delay);
    };

    AppState.session.serverReconnectTimer = window.setTimeout(tick, immediate ? 0 : AppState.session.serverReconnectProbeIntervalMs);
}

function scheduleForegroundSessionRefresh(reason = 'foreground') {
    if (document.hidden) return;

    clearForegroundSyncTimers();
    if (!AppState.session.eventStreamConnected) {
        restartChatSessionEventStream();
    }
    armReconnectWatchdog();

    const delays = [0, 900, 2600];
    AppState.session.foregroundSyncTimers = delays.map((delay, index) => window.setTimeout(async () => {
        if (document.hidden) return;
        try {
            await refreshSessionStateFromServer();
        } catch (error) {
            console.warn(`[ChatSession] Foreground sync failed (${reason}, retry ${index + 1}/${delays.length}):`, error);
        } finally {
            if (index === delays.length - 1) {
                AppState.session.foregroundSyncTimers = [];
            }
        }
    }, delay));
}

function showReconnectNoticeCard() {
    if (AppState.session.reconnectCardVisible || hasSubstantiveChatMessages() === false) return;
    const reconnectMsg = {
        role: 'assistant',
        startup: {
            kind: 'reconnect',
            title: t('chat.reconnect.title'),
            body: t('chat.reconnect.body'),
            issues: [],
            actionLabel: t('chat.reconnect.action'),
            actionHandler: 'retryChatReconnect()'
        }
    };
    appendMessage(reconnectMsg, { skipScroll: true });
    AppState.session.reconnectCardVisible = true;
}

function armReconnectWatchdog(delay = 4200) {
    clearReconnectWatchdog();
    if (document.hidden) return;
    if (AppState.session.eventStreamConnected) return;
    AppState.session.reconnectWatchdogTimer = window.setTimeout(() => {
        AppState.session.reconnectWatchdogTimer = null;
        if (AppState.session.eventStreamConnected) return;
        showReconnectNoticeCard();
    }, Math.max(1500, delay));
}

async function retryChatReconnect() {
    dismissReconnectNoticeCard();
    restartChatSessionEventStream();
    armReconnectWatchdog(5200);
    try {
        await checkAuth();
        const results = await Promise.allSettled([
            syncCurrentChatSessionFromServer(),
            checkSystemHealth()
        ]);
        const failed = results.some((result) => result.status === 'rejected');
        if (failed) {
            showReconnectNoticeCard();
            return;
        }
        dismissReconnectNoticeCard();
    } catch (error) {
        console.warn('Manual reconnect failed:', error);
        showReconnectNoticeCard();
    } finally {
        clearReconnectWatchdog();
    }
}

function broadcastSavedTurnsChange(reason = 'updated') {
    return sessionController.broadcastSavedTurnsChange(reason);
}

function relinquishLocalStreamOwnership(reason = 'server-sync') {
    if (!AppState.chat.activeLocalTurnId && !AppState.chat.activeLocalAssistantId && !AppState.chat.isGenerating) return false;
    console.info('[ChatSession] Relinquishing local stream ownership:', reason, {
        turnId: AppState.chat.activeLocalTurnId,
        assistantId: AppState.chat.activeLocalAssistantId
    });
    AppState.chat.activeLocalTurnId = '';
    AppState.chat.activeLocalAssistantId = '';
    AppState.chat.locallyRenderedTurnIds = new Set();
    AppState.chat.isGenerating = false;
    broadcastLLMActivityState(false, 'finished');
    AppState.session.localStreamOwnershipReleased = true;
    hideProgressDock();
    updateSendButtonState();
    return true;
}

async function ensureLastSessionCacheLoaded(force = false) {
    if (force) {
        AppState.session.lastFetchPromise = null;
    } else if (AppState.session.lastCache) {
        return AppState.session.lastCache;
    }

    if (!AppState.session.lastFetchPromise) {
        AppState.session.lastFetchPromise = fetchLastSession()
            .then((data) => {
                AppState.session.lastCache = data;
                return data;
            })
            .finally(() => {
                AppState.session.lastFetchPromise = null;
            });
    }

    return AppState.session.lastFetchPromise;
}

async function refreshSessionStateFromServer() {
    if (AppState.session.refreshPromise) {
        AppState.session.pendingRefresh = true;
        return AppState.session.refreshPromise;
    }

    AppState.session.refreshPromise = (async () => {
        try {
            do {
                AppState.session.pendingRefresh = false;

                if (!AppState.session.currentUser) {
                    await checkAuth();
                }
                if (!AppState.session.currentUser) return;

                await syncCurrentChatSessionFromServer();
            } while (AppState.session.pendingRefresh);

            markChatSessionRealtimeHealthy();
        } catch (error) {
            console.warn('Session refresh failed:', error);
            clearReconnectWatchdog();
            showReconnectNoticeCard();
            throw error;
        } finally {
            AppState.session.refreshPromise = null;
        }
    })();

    return AppState.session.refreshPromise;
}

async function bootstrapInitialChatView() {
    if (AppState.session.didInitialBootstrap) return;
    AppState.session.didInitialBootstrap = true;

    let restoredFromSession = false;
    try {
        await syncCurrentChatSessionFromServer();
        restoredFromSession = hasSubstantiveChatMessages();
    } catch (e) {
        console.warn('Initial chat session sync failed:', e);
    }

    startChatSessionEventStream();

    await checkSystemHealth();
}

// Location Tracking
function updateUserLocation() {
    if (!navigator.geolocation) {
        console.warn("[Location] Geolocation not supported");
        return;
    }
    navigator.geolocation.getCurrentPosition(
        (position) => {
            const { latitude, longitude, accuracy } = position.coords;
            // Format loosely: "Lat: 37.5, Lon: 127.0 (Acc: 10m)"
            // Or JSON:
            AppState.ui.location.currentUserLocation = JSON.stringify({
                lat: latitude,
                lon: longitude,
                acc: accuracy
            });
            console.log("[Location] Updated:", AppState.ui.location.currentUserLocation);
            AppState.ui.location.lastErrorMessage = '';
        },
        (err) => {
            const nextMessage = String(err?.message || 'Unknown geolocation error');
            if (nextMessage !== AppState.ui.location.lastErrorMessage) {
                console.warn("[Location] Error:", nextMessage);
                AppState.ui.location.lastErrorMessage = nextMessage;
            }
            AppState.ui.location.currentUserLocation = null;
        },
        { enableHighAccuracy: false, timeout: 10000, maximumAge: 600000 } // 10 min cache
    );
}

// Check authentication status
async function checkAuth() {
    try {
        const response = await fetch('/api/auth/check', buildSessionFetchOptions());
        const data = await response.json();

        if (!data.authenticated) {
            stopChatSessionEventStream();
            localStorage.removeItem('sessionToken');
            window.location.href = '/login.html';
            return;
        }

        AppState.session.currentUser = {
            id: data.user_id,
            role: data.role
        };

        loadSavedTurns();

        // Show admin features if admin
        if (AppState.session.currentUser.role === 'admin') {
            const adminSection = document.getElementById('admin-section');
            if (adminSection) adminSection.style.display = 'block';
            loadUserList();
        }
    } catch (e) {
        console.error('Auth check failed:', e);
        // Don't redirect on network error (might be running in Wails)
    }
}

// Load user list for admin
async function loadUserList() {
    try {
        const response = await fetch('/api/users');
        if (!response.ok) return;

        const users = await response.json();
        const listEl = document.getElementById('user-list');
        if (!listEl) return;

        listEl.innerHTML = users.map(u => `
            <div class="user-item">
                <span>${u.id} (${u.role})</span>
                ${u.id !== AppState.session.currentUser.id ? `<button class="icon-btn" onclick="deleteUser('${u.id}')" title="Delete"><span class="material-icons-round">delete</span></button>` : ''}
            </div>
        `).join('');
    } catch (e) {
        console.error('Failed to load users:', e);
    }
}

// Add user
async function addUser() {
    const id = prompt('Enter username:');
    if (!id) return;

    const password = prompt('Enter password:');
    if (!password) return;

    const role = confirm('Grant admin privileges?') ? 'admin' : 'user';

    try {
        const response = await fetch('/api/users/add', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ id, password, role })
        });

        if (response.ok) {
            loadUserList();
            alert('User added successfully');
        } else {
            alert('Failed to add user');
        }
    } catch (e) {
        alert('Error: ' + e.message);
    }
}

// Delete user
async function deleteUser(id) {
    if (!confirm(`Delete user "${id}"?`)) return;

    try {
        const response = await fetch('/api/users/delete', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ id })
        });

        if (response.ok) {
            loadUserList();
        } else {
            alert('Failed to delete user');
        }
    } catch (e) {
        alert('Error: ' + e.message);
    }
}

// Logout
async function logout() {
    try {
        stopChatSessionEventStream();
        localStorage.removeItem('sessionToken');
        await fetch('/api/logout', buildSessionFetchOptions({ method: 'POST' }));
        window.location.href = '/login.html';
    } catch (e) {
        console.error('Logout failed:', e);
    }
}

async function logoutCurrentDevice() {
    const confirmation = t('action.logoutCurrentDevice') === '현재 기기 로그아웃'
        ? '현재 기기에서만 로그아웃할까요? 다른 기기의 로그인 상태는 유지됩니다.'
        : 'Log out only on this device? Other devices will stay signed in.';
    if (!confirm(confirmation)) return;
    return logout();
}

async function logoutAllSessions() {
    const confirmation = t('action.logoutAllSessions') === '모든 위치에서 로그아웃'
        ? '이 계정의 모든 로그인 유지 세션을 해제하고, 모든 위치에서 로그아웃할까요?'
        : 'Log out this account from every device and browser now?';
    if (!confirm(confirmation)) return;

    try {
        stopChatSessionEventStream();
        const response = await fetch('/api/logout-all-sessions', buildSessionFetchOptions({ method: 'POST' }));
        if (!response.ok) {
            throw new Error(`HTTP ${response.status}`);
        }
        localStorage.removeItem('sessionToken');
        window.location.href = '/login.html';
    } catch (e) {
        console.error('Logout all sessions failed:', e);
        alert(`Logout failed: ${e.message}`);
    }
}

// Server state

// Initialize server control and check status
async function initServerControl() {
    // Check if Wails runtime is available
    if (typeof window.go === 'undefined') {
        console.log('Wails runtime not detected. Running in web mode.');
        const serverControl = document.querySelector('.server-control');
        if (serverControl) {
            serverControl.style.display = 'none';
        }
        // Web mode: do not add is-desktop class
        return;
    }

    // Desktop mode: add class to show desktop-only elements
    document.body.classList.add('is-desktop');

    // Get initial server status
    try {
        const status = await window.go.core.App.GetServerStatus();
        updateServerUI(status.running, status.port);
    } catch (e) {
        console.error('Failed to get server status:', e);
    }
}

// Toggle server start/stop
async function toggleServer() {
    if (typeof window.go === 'undefined') {
        alert('Wails runtime not available.');
        return;
    }

    const port = document.getElementById('server-port').value;
    const btn = document.getElementById('server-toggle-btn');
    btn.disabled = true;

    try {
        if (AppState.session.serverRunning) {
            await window.go.core.App.StopServer();
            updateServerUI(false, port);
        } else {
            // Also update LLM endpoint
            // const llmEndpoint = document.getElementById('cfg-api').value; // UI Element removed
            await window.go.core.App.SetLLMEndpoint(config.apiEndpoint);
            await window.go.core.App.StartServer(port);
            updateServerUI(true, port);
        }
    } catch (e) {
        alert('Server error: ' + e.message);
    } finally {
        btn.disabled = false;
    }
}

// Update server status UI
function updateServerUI(running, port) {
    AppState.session.serverRunning = running;
    const statusEl = document.getElementById('server-status');
    const dot = statusEl.querySelector('.status-dot');
    const text = statusEl.querySelector('span:last-child');
    const btn = document.getElementById('server-toggle-btn');

    if (running) {
        dot.className = 'status-dot running';
        text.textContent = `Server: Running on :${port}`;
        btn.innerHTML = '<span class="material-icons-round">stop</span> Stop Server';
    } else {
        dot.className = 'status-dot stopped';
        text.textContent = 'Server: Stopped';
        btn.innerHTML = '<span class="material-icons-round">play_arrow</span> Start Server';
    }
}

function loadConfig() {
    const saved = localStorage.getItem('appConfig');
    if (saved) {
        try {
            // Keep the original config object reference so controllers created
            // before loadConfig() continue observing the latest settings.
            const savedConfig = JSON.parse(saved);
            if (savedConfig && typeof savedConfig === 'object') {
                let configMigrated = false;
                if (!Object.prototype.hasOwnProperty.call(savedConfig, 'webTheme') && savedConfig.theme) {
                    savedConfig.webTheme = savedConfig.theme;
                    configMigrated = true;
                }
                if ((parseInt(savedConfig.ttsChunkingVersion, 10) || 0) < 2) {
                    if ((parseInt(savedConfig.chunkSize, 10) || 100) === 100) {
                        savedConfig.chunkSize = 300;
                    }
                    savedConfig.ttsChunkingVersion = 2;
                    configMigrated = true;
                }
                if ((parseInt(savedConfig.ttsSpeedVersion, 10) || 0) < 2) {
                    if (!Object.prototype.hasOwnProperty.call(savedConfig, 'ttsSpeed')
                        || Number(savedConfig.ttsSpeed) === 1.1) {
                        savedConfig.ttsSpeed = 0.9;
                    }
                    savedConfig.ttsSpeedVersion = 2;
                    configMigrated = true;
                }
                if (configMigrated) {
                    localStorage.setItem('appConfig', JSON.stringify(savedConfig));
                }
                Object.assign(config, savedConfig);
            }
        } catch (e) {
            console.error('Failed to parse saved config:', e);
            // Optional: localStorage.removeItem('appConfig');
        }
    }

    config.webTheme = normalizeWebTheme(config.webTheme);
    applyWebTheme({ forceMermaid: true });
    config.ttsEngine = ['supertonic', 'supertonic-mlx', 'supertonic-ondevice', 'libra-tts', 'phonon-40m', 'phonon-40m-ondevice', 'os'].includes(config.ttsEngine)
        ? config.ttsEngine
        : 'supertonic';
    config.temperature = normalizeTemperatureValue(config.temperature, null);
    delete config.maxTokens;
    config.reasoning = normalizeReasoningValue(config.reasoning);
    config.showReasoningControl = config.showReasoningControl !== false;
    config.forceShowReasoningControl = config.forceShowReasoningControl === true;
    config.autoDismissMobileKeyboard = config.autoDismissMobileKeyboard === true;
    config.hapticsEnabled = config.hapticsEnabled !== false;
    config.ttsLang = String(config.ttsLang || config.language || 'ko').trim() || 'ko';
    config.ttsSpeed = Math.max(0.7, Math.min(2.0, Number(config.ttsSpeed) || 0.9));
    config.osTtsRate = Number(config.osTtsRate) > 0 ? Number(config.osTtsRate) : 1.0;
    config.osTtsPitch = Number(config.osTtsPitch) >= 0 ? Number(config.osTtsPitch) : 1.0;
    config.ttsSteps = Math.max(1, Math.min(20, parseInt(config.ttsSteps, 10) || 5));
    config.ttsThreads = Math.max(1, Math.min(4, parseInt(config.ttsThreads, 10) || 4));
    config.sttMethod = ['local', 'qwen3-asr', 'cohere-transcribe-2.0-nano', 'cohere-transcribe-2.0'].includes(config.sttMethod) ? config.sttMethod : 'browser';
    config.sttTranscriptMode = config.sttTranscriptMode === 'verbatim' ? 'verbatim' : 'clean';
    config.sttAudioCodec = config.sttAudioCodec === 'adpcm' ? 'adpcm' : 'pcm';
    config.sttContinuous = config.sttContinuous === true;
    config.voiceInputAutoTTS = config.voiceInputAutoTTS !== false;
    config.contextStrategy = normalizeContextStrategyForMode(config.llmMode, config.contextStrategy);
    config.enableTools = enforceToolPolicyForMode(config.llmMode);

    // Update UI
    const cfgApi = document.getElementById('cfg-api');
    if (cfgApi) cfgApi.value = config.apiEndpoint;
    document.getElementById('cfg-model').value = config.model;
    const secondaryModelEl = document.getElementById('cfg-secondary-model');
    if (secondaryModelEl) secondaryModelEl.value = config.secondaryModel || '';
    document.getElementById('cfg-hide-think').checked = config.hideThink;
    const keepPreambleEl = document.getElementById('cfg-keep-tool-preamble');
    if (keepPreambleEl) keepPreambleEl.checked = !!config.keepToolPreamble;
    document.getElementById('cfg-show-reasoning-control').checked = config.showReasoningControl;
    document.getElementById('cfg-force-show-reasoning-control').checked = config.forceShowReasoningControl;
    document.getElementById('cfg-history').value = config.historyCount;
    const apiTokenEl = document.getElementById('cfg-api-token');
    if (apiTokenEl) apiTokenEl.value = config.apiToken || '';
    document.getElementById('cfg-llm-mode').value = config.llmMode || 'standard';
    renderContextStrategyOptions();
    document.getElementById('cfg-context-strategy').value = config.contextStrategy;
    const toolsEl = document.getElementById('cfg-enable-tools');
    if (toolsEl) toolsEl.checked = config.enableTools || false;
    updateSettingsVisibility(); // Update UI visibility based on mode
    renderReasoningControl();

    // Load Memory Setting
    const memEl = document.getElementById('setting-enable-memory');
    if (memEl) memEl.checked = config.enableMemory || false;
    const memControls = document.getElementById('memory-controls');
    if (memControls) memControls.style.display = config.enableMemory ? 'block' : 'none';
    const statefulTurnLimitEl = document.getElementById('cfg-stateful-turn-limit');
    if (statefulTurnLimitEl) statefulTurnLimitEl.value = parseInt(config.statefulTurnLimit, 10) || DEFAULT_STATEFUL_TURN_LIMIT;
    const statefulCharBudgetEl = document.getElementById('cfg-stateful-char-budget');
    if (statefulCharBudgetEl) statefulCharBudgetEl.value = parseInt(config.statefulCharBudget, 10) || DEFAULT_STATEFUL_CHAR_BUDGET;
    const statefulTokenBudgetEl = document.getElementById('cfg-stateful-token-budget');
    if (statefulTokenBudgetEl) statefulTokenBudgetEl.value = parseInt(config.statefulTokenBudget, 10) || DEFAULT_STATEFUL_TOKEN_BUDGET;

    document.getElementById('cfg-auto-tts').checked = config.autoTTS || false;
    const sttMethodEl = document.getElementById('cfg-stt-method');
    if (sttMethodEl) sttMethodEl.value = config.sttMethod;
    const sttTranscriptModeEl = document.getElementById('cfg-stt-transcript-mode');
    if (sttTranscriptModeEl) sttTranscriptModeEl.value = config.sttTranscriptMode;
    const sttTranscriptModeContainer = document.getElementById('container-stt-transcript-mode');
    if (sttTranscriptModeContainer) {
        sttTranscriptModeContainer.style.display = ['cohere-transcribe-2.0-nano', 'cohere-transcribe-2.0'].includes(config.sttMethod) ? 'block' : 'none';
    }
    const sttAudioCodecEl = document.getElementById('cfg-stt-audio-codec');
    if (sttAudioCodecEl) sttAudioCodecEl.value = config.sttAudioCodec;
    const sttContinuousEl = document.getElementById('cfg-stt-continuous');
    if (sttContinuousEl) sttContinuousEl.checked = config.sttContinuous;
    const voiceInputAutoTTSEl = document.getElementById('cfg-voice-input-auto-tts');
    if (voiceInputAutoTTSEl) voiceInputAutoTTSEl.checked = config.voiceInputAutoTTS !== false;
    document.getElementById('cfg-tts-engine').value = config.ttsEngine || 'supertonic';
    const libraVoiceEl = document.getElementById('cfg-libra-voice');
    if (libraVoiceEl) libraVoiceEl.value = config.libraVoice || 'nina';
    const libraStyleEl = document.getElementById('cfg-libra-style');
    if (libraStyleEl) libraStyleEl.value = config.libraStyle || '';
    const libraPaceEl = document.getElementById('cfg-libra-pace');
    if (libraPaceEl) libraPaceEl.value = config.libraPace || 'normal';
    const phononDeviceEl = document.getElementById('cfg-phonon-device');
    if (phononDeviceEl) phononDeviceEl.value = config.phononDevice || 'auto';
    document.getElementById('cfg-tts-lang').value = config.ttsLang;
    document.getElementById('cfg-enable-embeddings').checked = config.enableEmbeddings || false;
    const chunkSizeEl = document.getElementById('cfg-chunk-size');
    if (chunkSizeEl) chunkSizeEl.value = config.chunkSize || 300;
    document.getElementById('cfg-system-prompt').value = config.systemPrompt || 'You are a helpful AI assistant.';
    if (config.ttsVoice) document.getElementById('cfg-tts-voice').value = String(config.ttsVoice).replace(/\.json$/i, '');
    document.getElementById('cfg-tts-speed').value = config.ttsSpeed || 0.9;
    document.getElementById('speed-val').textContent = config.ttsSpeed || 0.9;
    document.getElementById('cfg-tts-steps').value = config.ttsSteps || 5;
    document.getElementById('steps-val').textContent = config.ttsSteps || 5;
    document.getElementById('cfg-tts-threads').value = config.ttsThreads || 4;
    document.getElementById('threads-val').textContent = config.ttsThreads || 4;
    document.getElementById('cfg-os-tts-rate').value = config.osTtsRate || 1.0;
    document.getElementById('os-rate-val').textContent = config.osTtsRate || 1.0;
    document.getElementById('cfg-os-tts-pitch').value = config.osTtsPitch || 1.0;
    document.getElementById('os-pitch-val').textContent = config.osTtsPitch || 1.0;
    let format = config.ttsFormat || 'wav';
    if (format === 'mp3') format = 'mp3-high'; // Legacy mapping
    document.getElementById('cfg-tts-format').value = format;
    populateOSTTSVoiceList();
    if (config.osTtsVoiceURI && osTTSVoiceSelect && ttsController.isVoicesReady()) {
        osTTSVoiceSelect.value = config.osTtsVoiceURI;
    }
    syncOSTTSVoiceConfigFromSelection();
    updateTTSSettingsVisibility();

    // Mic Layout
    document.getElementById('cfg-mic-layout').value = config.micLayout || 'none';
    AppState.ui.micLayout = config.micLayout;

    config.userBubbleTheme = USER_BUBBLE_THEMES[config.userBubbleTheme] ? config.userBubbleTheme : 'ocean';
    config.streamingScrollMode = ['auto', 'label-top'].includes(config.streamingScrollMode) ? config.streamingScrollMode : 'auto';
    config.markdownRenderMode = ['fast', 'balanced', 'final'].includes(config.markdownRenderMode) ? config.markdownRenderMode : 'fast';
    applyUserBubbleTheme();
    renderUserBubbleThemeOptions();
    const streamingScrollModeEl = document.getElementById('cfg-streaming-scroll-mode');
    if (streamingScrollModeEl) streamingScrollModeEl.value = config.streamingScrollMode;
    const markdownRenderModeEl = document.getElementById('cfg-markdown-render-mode');
    if (markdownRenderModeEl) markdownRenderModeEl.value = config.markdownRenderMode;
    const autoDismissKeyboardEl = document.getElementById('cfg-auto-dismiss-mobile-keyboard');
    if (autoDismissKeyboardEl) autoDismissKeyboardEl.checked = config.autoDismissMobileKeyboard === true;
    const hapticsEl = document.getElementById('cfg-enable-haptics');
    if (hapticsEl) hapticsEl.checked = config.hapticsEnabled;
    syncHapticsPreference();

    // Language selector
    document.getElementById('cfg-lang').value = config.language || 'ko';

    // Update header with model name
    updateHeaderModelDisplay();
    renderModelPickerModal();

    applyChatFontSize();
    updateComposerLayoutMetrics();

    // Apply i18n translations
    // Apply i18n translations
    applyTranslations();
    syncTemperatureUI();

    // Initialize System Prompt Presets (loads from external file)
    loadSystemPrompts();

    // Initialize App Config Snapshots

    // Setup settings listeners
    setupSettingsListeners();
}

function updateSettingsVisibility() {
    const mode = document.getElementById('cfg-llm-mode').value;
    const tokenContainer = document.getElementById('container-api-token');
    const historyContainer = document.getElementById('container-history');
    const contextStrategyContainer = document.getElementById('container-context-strategy');
    const toolsContainer = document.getElementById('container-enable-tools');
    const memContainer = document.getElementById('container-enable-memory');
    const statefulBudgetContainer = document.getElementById('container-stateful-budget');
    const embeddingSection = document.getElementById('container-embedding-section');
    const forceReasoningContainer = document.getElementById('container-force-show-reasoning-control');
    const micLayoutValue = document.getElementById('cfg-mic-layout')?.value || config.micLayout || 'none';
    const showReasoningControl = document.getElementById('cfg-show-reasoning-control')?.checked ?? config.showReasoningControl;
    config.llmMode = mode;
    renderContextStrategyOptions();
    config.contextStrategy = normalizeContextStrategyForMode(mode, document.getElementById('cfg-context-strategy')?.value || config.contextStrategy);
    config.enableTools = enforceToolPolicyForMode(mode);
    const contextStrategyEl = document.getElementById('cfg-context-strategy');
    if (contextStrategyEl) {
        contextStrategyEl.value = config.contextStrategy;
    }

    const showToken = true;
    const showHistory = usesHistoryConversationContext();
    const showTools = true;
    const showStatefulBudget = usesStatefulConversationContext();
    const showEmbeddingSettings = usesRetrievalConversationContext();
    const voiceInputAutoTTSContainer = document.getElementById('container-voice-input-auto-tts');
    const sttTranscriptModeContainer = document.getElementById('container-stt-transcript-mode');
    const sttMethodValue = document.getElementById('cfg-stt-method')?.value || config.sttMethod || 'browser';
    const toolsEl = document.getElementById('cfg-enable-tools');
    if (toolsEl) {
        toolsEl.checked = config.enableTools;
    }

    if (tokenContainer) tokenContainer.style.display = showToken ? 'block' : 'none';
    if (historyContainer) historyContainer.style.display = showHistory ? 'block' : 'none';
    if (contextStrategyContainer) contextStrategyContainer.style.display = 'block';
    if (toolsContainer) toolsContainer.style.display = showTools ? 'block' : 'none';
    if (statefulBudgetContainer) statefulBudgetContainer.style.display = showStatefulBudget ? 'block' : 'none';
    if (embeddingSection) embeddingSection.style.display = showEmbeddingSettings ? 'block' : 'none';
    if (forceReasoningContainer) forceReasoningContainer.style.display = showReasoningControl ? 'block' : 'none';
    if (voiceInputAutoTTSContainer) voiceInputAutoTTSContainer.style.display = micLayoutValue !== 'none' ? 'block' : 'none';
    if (sttTranscriptModeContainer) sttTranscriptModeContainer.style.display = ['cohere-transcribe-2.0-nano', 'cohere-transcribe-2.0'].includes(sttMethodValue) ? 'block' : 'none';

    if (memContainer) memContainer.style.display = usesRetrievalConversationContext() ? 'block' : 'none';
}

function renderContextStrategyOptions() {
    return modelController.renderContextStrategyOptions();
}

function setupSettingsListeners() {
    // Save button explicit handler
    const saveBtn = document.getElementById('save-cfg-btn');
    if (saveBtn) {
        saveBtn.onclick = () => saveConfig(true);
    }

    // Sliders: update label on input, save on change
    const sliders = [
        { id: 'cfg-tts-speed', val: 'speed-val' },
        { id: 'cfg-tts-steps', val: 'steps-val' },
        { id: 'cfg-tts-threads', val: 'threads-val' },
        { id: 'cfg-os-tts-rate', val: 'os-rate-val' },
        { id: 'cfg-os-tts-pitch', val: 'os-pitch-val' }
    ];

    sliders.forEach(item => {
        const el = document.getElementById(item.id);
        const valEl = document.getElementById(item.val);
        if (el) {
            el.oninput = () => { if (valEl) valEl.textContent = el.value; };
            el.onchange = () => saveConfig(false);
        }
    });

    const cfgModelEl = document.getElementById('cfg-model');
    if (cfgModelEl) {
        cfgModelEl.onchange = () => {
            config.model = cfgModelEl.value.trim();
            modelController.syncLLMModeForModel(config.model);
            modelController.updateHeaderModelDisplay();
            saveConfig(false);
        };
    }

    // Selects & Inputs: save on change
    const autoSaveIds = ['cfg-api', 'cfg-tts-lang', 'cfg-tts-voice', 'cfg-libra-voice', 'cfg-libra-style', 'cfg-libra-pace', 'cfg-phonon-voice', 'cfg-phonon-device', 'cfg-os-tts-voice', 'cfg-tts-format', 'cfg-chunk-size', 'cfg-system-prompt', 'cfg-llm-mode', 'cfg-context-strategy', 'cfg-show-reasoning-control', 'cfg-force-show-reasoning-control', 'cfg-stateful-turn-limit', 'cfg-stateful-char-budget', 'cfg-stateful-token-budget', 'cfg-secondary-model', 'cfg-tts-engine', 'cfg-web-theme', 'cfg-streaming-scroll-mode', 'cfg-markdown-render-mode', 'cfg-auto-dismiss-mobile-keyboard', 'cfg-enable-haptics', 'cfg-mic-layout', 'cfg-stt-method', 'cfg-stt-transcript-mode', 'cfg-stt-continuous'];
    autoSaveIds.forEach(id => {
        const el = document.getElementById(id);
        if (el) el.onchange = () => saveConfig(false);
    });
    const temperatureSlider = document.getElementById('temperature-modal-slider');
    if (temperatureSlider) {
        temperatureSlider.oninput = () => {
            config.temperature = normalizeTemperatureValue(temperatureSlider.value, null);
            syncTemperatureUI();
        };
        temperatureSlider.onchange = () => saveConfig(false);
    }

    if (composerReasoningSelect) {
        composerReasoningSelect.onchange = () => {
            config.reasoning = normalizeReasoningValue(composerReasoningSelect.value);
            persistClientConfig();
            renderReasoningControl();
        };
    }

    // Enable Memory Checkbox
    const memCheck = document.getElementById('setting-enable-memory');
    if (memCheck) {
        memCheck.onchange = () => {
            config.enableMemory = memCheck.checked;
            const controls = document.getElementById('memory-controls');
            if (controls) controls.style.display = config.enableMemory ? 'block' : 'none';
            saveConfig(false);
        };
    }

    // Memory Buttons
    const openMemBtn = document.getElementById('btn-open-memory');
    if (openMemBtn) {
        openMemBtn.onclick = async () => {
            const uid = (typeof AppState.session.currentUser !== 'undefined' && AppState.session.currentUser) ? AppState.session.currentUser.id : "default";
            try {
                const err = await window.go.core.App.OpenMemoryFolder(uid);
                if (err) alert(err);
            } catch (e) {
                alert("Error opening folder: " + e);
            }
        };
    }

    const resetMemBtn = document.getElementById('btn-reset-memory');
    if (resetMemBtn) {
        resetMemBtn.onclick = async () => {
            const confirmation = t('setting.memory.reset.confirm') || "Are you sure you want to reset your personal memory? This cannot be undone.";
            if (!confirm(confirmation)) return;
            const uid = (typeof AppState.session.currentUser !== 'undefined' && AppState.session.currentUser) ? AppState.session.currentUser.id : "default";
            try {
                const res = await window.go.core.App.ResetMemory(uid);
                alert(t('setting.memory.reset.success') || res);
            } catch (e) {
                alert("Error resetting memory: " + e);
            }
        };
    }
}

// 시스템 프롬프트 프리셋 (외부 파일에서 로드)

async function loadSystemPrompts() {
    try {
        if (window.go && window.go.main && window.go.core.App) {
            AppState.ui.systemPromptPresets = await window.go.core.App.GetSystemPrompts();
        } else {
            const res = await fetch('/api/prompts');
            if (res.ok) AppState.ui.systemPromptPresets = await res.json();
        }
        console.log(`[Prompts] Loaded ${AppState.ui.systemPromptPresets.length} system prompts.`);
        initSystemPromptPresets(); // Re-initialize dropdown with loaded data
    } catch (e) {
        console.error("Failed to load system prompts:", e);
        AppState.ui.systemPromptPresets = [{ title: "Default", prompt: "You are a helpful AI assistant." }];
    }
}

function applySystemPromptPreset(key) {
    const preset = AppState.ui.systemPromptPresets.find(p => p.title === key);
    if (preset) {
        document.getElementById('cfg-system-prompt').value = preset.prompt;
    }
}

function initSystemPromptPresets() {
    const selector = document.getElementById('cfg-system-prompt-preset');
    if (!selector) return;

    // Clear existing options (except first)
    while (selector.options.length > 1) {
        selector.remove(1);
    }

    for (const preset of AppState.ui.systemPromptPresets) {
        const option = document.createElement('option');
        option.value = preset.title;
        option.textContent = preset.title;
        selector.appendChild(option);
    }
}

// 외부 파일(system_prompts.json) 새로고침
async function reloadExternalFiles() {
    try {
        await loadSystemPrompts();
        await fetchModels(); // Reload models
        showToast(t('action.reload') + ' ✓');
    } catch (e) {
        console.error("Failed to reload external files:", e);
        showToast('Reload failed');
    }
}

function saveConfig(closeModal = true) {
    const previousVoice = config.ttsVoice;
    const previousEngine = config.ttsEngine;
    const previousLibraVoice = config.libraVoice;
    const previousLibraStyle = config.libraStyle;
    const previousLibraPace = config.libraPace;
    const previousPhononVoice = config.phononVoice;
    const previousPhononDevice = config.phononDevice;
    const cfgApiEl = document.getElementById('cfg-api');
    // Sanitize Endpoint: Trim whitespace and trailing slash
    let endpoint = cfgApiEl ? cfgApiEl.value.trim() : config.apiEndpoint;
    if (endpoint.endsWith('/')) {
        endpoint = endpoint.slice(0, -1);
    }
    config.apiEndpoint = endpoint;

    config.model = document.getElementById('cfg-model').value.trim();
    config.secondaryModel = document.getElementById('cfg-secondary-model')?.value?.trim() || '';
    config.hideThink = document.getElementById('cfg-hide-think').checked;
    const keepPreambleEl = document.getElementById('cfg-keep-tool-preamble');
    if (keepPreambleEl) config.keepToolPreamble = keepPreambleEl.checked;
    config.showReasoningControl = document.getElementById('cfg-show-reasoning-control').checked;
    config.forceShowReasoningControl = document.getElementById('cfg-force-show-reasoning-control').checked;
    config.temperature = normalizeTemperatureValue(config.temperature, null);
    delete config.maxTokens;
    config.historyCount = parseInt(document.getElementById('cfg-history').value);

    // Save app tool setting
    const toolsEl = document.getElementById('cfg-enable-tools');
    config.enableTools = toolsEl ? toolsEl.checked : false;

    // Save Memory setting
    const memEl = document.getElementById('setting-enable-memory');
    config.enableMemory = memEl ? memEl.checked : false;

    config.autoTTS = document.getElementById('cfg-auto-tts').checked;
    const voiceInputAutoTTSEl = document.getElementById('cfg-voice-input-auto-tts');
    config.voiceInputAutoTTS = voiceInputAutoTTSEl ? voiceInputAutoTTSEl.checked : true;
    const selectedSTTMethod = document.getElementById('cfg-stt-method')?.value;
    const nextSTTMethod = ['local', 'qwen3-asr', 'cohere-transcribe-2.0-nano', 'cohere-transcribe-2.0'].includes(selectedSTTMethod) ? selectedSTTMethod : 'browser';
    const nextSTTContinuous = document.getElementById('cfg-stt-continuous')?.checked === true;
    if (nextSTTMethod !== config.sttMethod || nextSTTContinuous !== config.sttContinuous) {
        stopSTT({ suppressAutoSend: true, forceAbort: true });
    }
    config.sttMethod = nextSTTMethod;
    config.sttTranscriptMode = document.getElementById('cfg-stt-transcript-mode')?.value === 'verbatim' ? 'verbatim' : 'clean';
    config.sttAudioCodec = document.getElementById('cfg-stt-audio-codec')?.value === 'adpcm' ? 'adpcm' : 'pcm';
    config.sttContinuous = nextSTTContinuous;
    config.ttsEngine = document.getElementById('cfg-tts-engine').value || 'supertonic';
    config.ttsLang = document.getElementById('cfg-tts-lang').value;
    config.enableEmbeddings = document.getElementById('cfg-enable-embeddings').checked;
    config.embeddingProvider = 'local';

    // API Token handling - skip if element not present (web.html removed it)
    const apiTokenEl = document.getElementById('cfg-api-token');
    if (apiTokenEl) {
        const rawToken = apiTokenEl.value.trim();
        if (rawToken && !rawToken.startsWith('***') && !rawToken.includes('...')) {
            config.apiToken = rawToken;
        } else if (rawToken === '') {
            config.apiToken = '';
        }
    }

    config.llmMode = document.getElementById('cfg-llm-mode').value;
    config.contextStrategy = normalizeContextStrategyForMode(config.llmMode, document.getElementById('cfg-context-strategy')?.value);
    config.enableTools = enforceToolPolicyForMode(config.llmMode);
    config.reasoning = normalizeReasoningValue(config.reasoning);
    config.statefulTurnLimit = Math.max(1, parseInt(document.getElementById('cfg-stateful-turn-limit')?.value, 10) || DEFAULT_STATEFUL_TURN_LIMIT);
    config.statefulCharBudget = Math.max(1000, parseInt(document.getElementById('cfg-stateful-char-budget')?.value, 10) || DEFAULT_STATEFUL_CHAR_BUDGET);
    config.statefulTokenBudget = Math.max(1000, parseInt(document.getElementById('cfg-stateful-token-budget')?.value, 10) || DEFAULT_STATEFUL_TOKEN_BUDGET);
    config.micLayout = document.getElementById('cfg-mic-layout').value;
    config.webTheme = normalizeWebTheme(document.getElementById('cfg-web-theme')?.value || config.webTheme);
    config.userBubbleTheme = USER_BUBBLE_THEMES[config.userBubbleTheme] ? config.userBubbleTheme : 'ocean';
    config.streamingScrollMode = document.getElementById('cfg-streaming-scroll-mode')?.value === 'label-top' ? 'label-top' : 'auto';
    config.markdownRenderMode = document.getElementById('cfg-markdown-render-mode')?.value || 'fast';
    config.autoDismissMobileKeyboard = document.getElementById('cfg-auto-dismiss-mobile-keyboard')?.checked === true;
    config.hapticsEnabled = document.getElementById('cfg-enable-haptics')?.checked !== false;
    config.chatFontSize = Math.max(12, Math.min(24, parseInt(config.chatFontSize, 10) || 16));

    const chunkSizeEl = document.getElementById('cfg-chunk-size');
    if (chunkSizeEl) config.chunkSize = parseInt(chunkSizeEl.value, 10) || 300;
    config.systemPrompt = document.getElementById('cfg-system-prompt').value.trim() || 'You are a helpful AI assistant.';
    config.ttsVoice = document.getElementById('cfg-tts-voice').value;
    const libraVoiceSaveEl = document.getElementById('cfg-libra-voice');
    if (libraVoiceSaveEl) config.libraVoice = libraVoiceSaveEl.value || 'nina';
    const libraStyleSaveEl = document.getElementById('cfg-libra-style');
    if (libraStyleSaveEl) config.libraStyle = libraStyleSaveEl.value || '';
    const libraPaceSaveEl = document.getElementById('cfg-libra-pace');
    if (libraPaceSaveEl) config.libraPace = libraPaceSaveEl.value || 'normal';
    const phononVoiceSaveEl = document.getElementById('cfg-phonon-voice');
    if (phononVoiceSaveEl) config.phononVoice = phononVoiceSaveEl.value || 'default';
    const phononDeviceSaveEl = document.getElementById('cfg-phonon-device');
    if (phononDeviceSaveEl) config.phononDevice = phononDeviceSaveEl.value || 'auto';
    config.ttsSpeed = Math.max(0.7, Math.min(2.0, parseFloat(document.getElementById('cfg-tts-speed').value) || 0.9));
    config.ttsSteps = Math.max(1, Math.min(20, parseInt(document.getElementById('cfg-tts-steps').value, 10) || 5));
    config.ttsThreads = Math.max(1, Math.min(4, parseInt(document.getElementById('cfg-tts-threads').value, 10) || 4));
    config.ttsFormat = document.getElementById('cfg-tts-format').value;
    config.osTtsRate = parseFloat(document.getElementById('cfg-os-tts-rate').value) || 1.0;
    config.osTtsPitch = parseFloat(document.getElementById('cfg-os-tts-pitch').value) || 1.0;

    // Update visibility immediately
    updateSettingsVisibility();
    updateTTSSettingsVisibility();
    
    if (
        config.ttsVoice !== previousVoice ||
        config.ttsEngine !== previousEngine ||
        config.libraVoice !== previousLibraVoice ||
        config.libraStyle !== previousLibraStyle ||
        config.libraPace !== previousLibraPace ||
        config.phononVoice !== previousPhononVoice ||
        config.phononDevice !== previousPhononDevice
    ) {
        clearTTSAudioCache();
    }
    
    AppState.ui.micLayout = config.micLayout;
    applyWebTheme({ rerenderMermaid: true });
    applyUserBubbleTheme();
    applyChatFontSize();
    syncHapticsPreference();
    renderReasoningControl();

    if (osTTSVoiceSelect) {
        config.osTtsVoiceURI = osTTSVoiceSelect.value || '';
        const selectedVoice = ttsController.getVoices().find((voice) => voice.voiceURI === config.osTtsVoiceURI) || null;
        config.osTtsVoiceName = selectedVoice?.name || '';
        config.osTtsVoiceLang = selectedVoice?.lang || '';
    }

    persistClientConfig();

    // Sync configs to server
    if (window.go && window.go.main && window.go.core.App) {
        window.go.core.App.SetLLMEndpoint(config.apiEndpoint).catch(console.error);
        window.go.core.App.SetLLMApiToken(config.apiToken).catch(console.error);
        window.go.core.App.SetLLMMode(config.llmMode).catch(console.error);
        if (window.go.core.App.SetEnableTools) {
            Promise.resolve(window.go.core.App.SetEnableTools(config.enableTools)).catch(console.error);
        }
        window.go.core.App.SetServerTTSConfig({
            engine: config.ttsEngine,
            voiceStyle: config.ttsVoice,
            speed: config.ttsSpeed,
            threads: config.ttsThreads,
            libraVoice: config.libraVoice || 'nina',
            libraStyle: config.libraStyle || '',
            libraPace: config.libraPace || 'normal',
            phononVoice: config.phononVoice || 'default',
            phononDevice: config.phononDevice || 'auto',
            osVoiceURI: config.osTtsVoiceURI,
            osVoiceName: config.osTtsVoiceName,
            osVoiceLang: config.osTtsVoiceLang,
            osRate: config.osTtsRate,
            osPitch: config.osTtsPitch
        }).catch(console.error);
        window.go.core.App.SetEmbeddingModelConfig({
            provider: config.embeddingProvider,
            modelId: config.embeddingModelId,
            enabled: config.enableEmbeddings,
            useJevDecisions: config.useJevDecisions === true
        }).catch(console.error);

    }

    // Also try fetch for web mode or as backup
    // Build config payload - only include api_token if it was explicitly changed by user
    const isRoutedModel = String(config.model || '').startsWith('@llm/');
    const configPayload = {
        api_endpoint: config.apiEndpoint,
        secondary_model: config.secondaryModel,
        ...(isRoutedModel ? {} : { llm_mode: config.llmMode }),
        context_strategy: config.contextStrategy,
        enable_tools: config.enableTools,
        enable_memory: config.enableMemory,
        stateful_turn_limit: config.statefulTurnLimit,
        stateful_char_budget: config.statefulCharBudget,
        stateful_token_budget: config.statefulTokenBudget,
        embedding_config: {
            provider: config.embeddingProvider,
            modelId: config.embeddingModelId,
            enabled: config.enableEmbeddings,
            useJevDecisions: config.useJevDecisions === true
        }
    };

    // Only include api_token if element exists and has a valid non-masked value
    const apiTokenElForPost = document.getElementById('cfg-api-token');
    if (apiTokenElForPost) {
        const tokenVal = apiTokenElForPost.value.trim();
        if (tokenVal && !tokenVal.startsWith('***') && !tokenVal.includes('...')) {
            configPayload.api_token = tokenVal;
        } else if (tokenVal === '') {
            // Explicitly clearing token
            configPayload.api_token = '';
        }
        // If masked (***...), don't include api_token at all - preserve server value
    }

    fetch('/api/config', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(configPayload)
    }).then(r => {
        if (!r.ok) console.warn('Failed to sync settings');
        broadcastConfigSync();
    }).catch(e => console.warn('Sync error:', e));


    // Update header model name
    updateHeaderModelDisplay();
    renderModelPickerModal();

    // Trigger explicit model load via backend
    if (config.model && config.apiEndpoint && config.apiEndpoint.includes('localhost')) {
        // Only try to auto-load if it looks like a local server (speed optimization)
        // Or we can just try always. Let's try always but non-blocking.
        fetch('/api/models', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                model: config.model,
                mode: config.llmMode || 'standard'
            })
        }).then(async r => {
            if (r.ok) {
                console.log('[Model] Explicitly loaded:', config.model);
            } else {
                console.warn('[Model] Load skipped/failed:', await r.text());
            }
        }).catch(e => console.error('[Model] Load req error:', e));
    }

    // Close modal only if requested
    if (closeModal) {
        closeSettingsModal();
    }
    showToast(t('action.save') + ' ✓');
}

function applyChatFontSize() {
    const root = document.documentElement;
    const fontSize = Math.max(12, Math.min(24, parseInt(config.chatFontSize, 10) || 16));
    const lineHeight = fontSize >= 20 ? 1.7 : 1.6;

    config.chatFontSize = fontSize;
    root.style.setProperty('--chat-font-size', `${fontSize}px`);
    root.style.setProperty('--chat-line-height', String(lineHeight));

    if (typeof autoResizeInput === 'function') {
        autoResizeInput();
    }
}

async function fetchLastSession() {
    return sessionController.fetchLastSession();
}

async function fetchCurrentChatSession() {
    return sessionController.fetchCurrentChatSession(null);
}

async function fetchCurrentChatSessionEvents(afterSeq = 0, limit = 400) {
    return sessionController.fetchCurrentChatSessionEvents(afterSeq, limit, null);
}

async function fastForwardChatSessionEvents(limit = 400) {
    if (!AppState.session.currentUser) return;
    if (isInNewChatDraftMode()) return;

    const result = await fetchCurrentChatSessionEvents(AppState.session.eventSeq, limit);
    if (result.session) {
        applyCurrentChatSessionSnapshot(result.session);
    }
    if (Array.isArray(result.items)) {
        for (const entry of result.items) {
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
        }
    }

    const totalCount = Number(result.totalCount || 0);
    let loadedCount = Array.isArray(result.items) ? result.items.length : 0;
    let afterSeq = loadedCount > 0
        ? Number(result.items[result.items.length - 1].EventSeq || AppState.session.eventSeq)
        : AppState.session.eventSeq;

    while (loadedCount < totalCount) {
        const page = await fetchCurrentChatSessionEvents(afterSeq, limit);
        if (page.session) {
            applyCurrentChatSessionSnapshot(page.session);
        }
        const pageItems = Array.isArray(page.items) ? page.items : [];
        if (pageItems.length === 0) break;
        for (const entry of pageItems) {
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
        }
        loadedCount += pageItems.length;
        afterSeq = Number(pageItems[pageItems.length - 1].EventSeq || afterSeq);
    }
}

function stopChatSessionPolling() {
    if (AppState.session.pollTimer) {
        clearTimeout(AppState.session.pollTimer);
        AppState.session.pollTimer = null;
    }
}

function clearChatSessionEventStreamRetry() {
    if (AppState.session.eventStreamRetryTimer) {
        clearTimeout(AppState.session.eventStreamRetryTimer);
        AppState.session.eventStreamRetryTimer = null;
    }
}

function stopChatSessionEventStream() {
    clearChatSessionEventStreamRetry();
    AppState.session.eventStreamConnected = false;
    if (AppState.session.eventStreamSource) {
        sessionController.closeCurrentChatSessionEventStream(AppState.session.eventStreamSource);
        AppState.session.eventStreamSource = null;
    }
}

function restartChatSessionEventStream() {
    stopChatSessionEventStream();
    startChatSessionEventStream();
}

function scheduleChatSessionEventStreamReconnect(delay = 1200) {
    if (!AppState.session.currentUser || isInNewChatDraftMode()) return;
    clearChatSessionEventStreamRetry();
    AppState.session.eventStreamRetryTimer = window.setTimeout(() => {
        AppState.session.eventStreamRetryTimer = null;
        if (isInNewChatDraftMode()) return;
        startChatSessionEventStream();
    }, Math.max(300, Number(delay) || 1200));
}

function shouldDeferLiveChatSessionEvent(entry = null) {
    if (!entry || typeof entry !== 'object') return false;
    if (AppState.session.isRestoring) return true;
    if (AppState.chat.activeLocalTurnId || AppState.chat.activeLocalAssistantId) return false;
    if (AppState.session.eventSeq > 0) return false;
    if (hasSubstantiveAssistantMessages()) return false;
    const eventType = String(entry.EventType || '').trim();
    return eventType !== '' && eventType !== 'session.cleared';
}

function startChatSessionEventStream() {
    if (!AppState.session.currentUser || isInNewChatDraftMode()) return;
    if (AppState.session.eventStreamSource) return;

    const streamEpoch = chatSessionViewEpoch;
    const isStaleStream = () => (
        source !== AppState.session.eventStreamSource
        || streamEpoch !== chatSessionViewEpoch
    );
    const source = sessionController.openCurrentChatSessionEventStream({
        afterSeq: AppState.session.eventSeq,
        onOpen: () => {
            if (isStaleStream()) return;
            AppState.session.eventStreamConnected = true;
            AppState.session.eventStreamLastErrorAt = 0;
            AppState.session.eventStreamLastActivityAt = Date.now();
            clearChatSessionEventStreamRetry();
            markChatSessionRealtimeHealthy();
        },
        onSession: (payload) => {
            if (isStaleStream()) return;
            AppState.session.eventStreamConnected = true;
            AppState.session.eventStreamLastActivityAt = Date.now();
            markChatSessionRealtimeHealthy();
            if (payload?.has_session) {
                if (!isSessionMatchingActiveView(payload.session)) return;
                applyCurrentChatSessionSnapshot(payload.session || null);
            } else {
                applyCurrentChatSessionSnapshot(null);
            }
        },
        onEvent: (entry) => {
            if (isStaleStream()) return;
            if (!entry || typeof entry !== 'object') return;
            if (!isSessionMatchingActiveView(entry.SessionID)) return;
            if (shouldDeferLiveChatSessionEvent(entry)) {
                syncCurrentChatSessionFromServer().catch((error) => {
                    console.warn('Deferred live chat event sync failed:', error);
                });
                return;
            }
            AppState.session.eventStreamConnected = true;
            AppState.session.eventStreamLastActivityAt = Date.now();
            markChatSessionRealtimeHealthy();
            dismissStartupCards();
            applyCurrentChatSessionEvent(entry);
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
        },
        onHeartbeat: () => {
            if (isStaleStream()) return;
            AppState.session.eventStreamConnected = true;
            AppState.session.eventStreamLastActivityAt = Date.now();
            markChatSessionRealtimeHealthy();
        },
        onError: (_event, payload) => {
            if (isStaleStream()) return;
            const now = Date.now();
            const wasConnected = AppState.session.eventStreamConnected;
            AppState.session.eventStreamConnected = false;
            if (payload?.message) {
                console.warn('Chat session SSE payload error:', payload.message);
            }
            if (source.readyState === EventSource.CLOSED) {
                stopChatSessionEventStream();
                scheduleChatSessionEventStreamReconnect(wasConnected ? 900 : 1800);
                scheduleChatSessionPolling(500);
                armReconnectWatchdog(wasConnected ? 3000 : 5200);
                return;
            }
            if (!AppState.session.eventStreamLastErrorAt || now - AppState.session.eventStreamLastErrorAt > 1000) {
                AppState.session.eventStreamLastErrorAt = now;
                scheduleChatSessionPolling(500);
                armReconnectWatchdog(wasConnected ? 3200 : 5200);
            }
        }
    });

    if (!source) {
        scheduleChatSessionPolling(900);
        return;
    }

    AppState.session.eventStreamSource = source;
}

function scheduleChatSessionPolling(delay = 1000) {
    stopChatSessionPolling();
    if (isInNewChatDraftMode() || AppState.session.eventStreamConnected) {
        return;
    }
    AppState.session.pollTimer = window.setTimeout(() => {
        AppState.session.pollTimer = null;
        syncCurrentChatSessionFromServer().catch((error) => {
            console.warn('Failed to sync chat session from server:', error);
        });
    }, Math.max(200, delay));
}

function resetServerChatReplayState() {
    AppState.session.eventSeq = 0;
    AppState.session.clearedAt = '';
    AppState.session.replay.currentTurnId = '';
    AppState.session.replay.currentAssistantId = '';
    AppState.session.replay.messageBuffers = new Map();
    AppState.session.replay.reasoningBuffers = new Map();
}

function extractSessionClearedAt(session) {
    if (!session || !session.ClearedAt) return '';
    const raw = session.ClearedAt;
    if (typeof raw === 'string') return raw;
    if (typeof raw === 'object') {
        if (raw.Valid === true && raw.Time) return String(raw.Time);
        if (raw.time) return String(raw.time);
    }
    return '';
}

function getCurrentChatSessionUISnapshot(session = null) {
    const raw = String((session?.UIStateJSON ?? AppState.session.currentCache?.UIStateJSON ?? '')).trim();
    if (!raw) return { tool_cards: {}, messages: [], turns: [], last_event_seq: 0 };
    try {
        const parsed = JSON.parse(raw);
        const turns = Array.isArray(parsed?.turns) ? parsed.turns.map((turn) => normalizeSessionTurnSnapshot(turn)).filter((turn) => turn.turn_id) : [];
        const legacyFromTurns = turns.length > 0 ? buildLegacySessionViewsFromTurns(turns) : null;
        return {
            tool_cards: legacyFromTurns?.tool_cards || (parsed?.tool_cards && typeof parsed.tool_cards === 'object' ? parsed.tool_cards : {}),
            messages: legacyFromTurns?.messages || (Array.isArray(parsed?.messages) ? parsed.messages : []),
            turns,
            last_event_seq: Number(parsed?.last_event_seq || 0)
        };
    } catch (_) {
        return { tool_cards: {}, messages: [], turns: [], last_event_seq: 0 };
    }
}

function hydrateChatSessionUISnapshot(sessionSnapshot = null) {
    const sessionUISnapshot = getCurrentChatSessionUISnapshot(sessionSnapshot);
    const snapshotTurns = getSessionSnapshotTurns(sessionUISnapshot);
    if (snapshotTurns.length === 0) return false;
    const passiveRunningSession = isPassiveServerSession(sessionSnapshot);
    const lastItem = snapshotTurns[snapshotTurns.length - 1];
    const pendingTurnId = (passiveRunningSession && lastItem && !lastItem.task && lastItem.skills.length === 0 && !hasAssistantSnapshotContent(lastItem.assistant_content, lastItem.reasoning.content, lastItem.tool))
        ? String(lastItem.turn_id).trim()
        : '';

    AppState.chat.messages = [];

    const fragment = document.createDocumentFragment();
    let lastTurnId = '';
    let lastAssistantId = '';

    snapshotTurns.forEach((item, index) => {
        const turnId = String(item?.turn_id || `snapshot-turn-${index + 1}`);
        const assistantId = buildServerAssistantMessageId(turnId, `snapshot-turn-${index + 1}`);
        const snapshotToolState = item.tool || sessionUISnapshot.tool_cards?.[turnId] || null;
        const waitingForRemoteReply = passiveRunningSession && turnId === pendingTurnId;
        const hasAssistantContent = waitingForRemoteReply || !!item.task || item.skills.length > 0 || hasAssistantSnapshotContent(item?.assistant_content, item?.reasoning?.content, snapshotToolState);
        lastTurnId = turnId;
        if (hasAssistantContent) {
            lastAssistantId = assistantId;
        }

        if (item?.user_content || (Array.isArray(item?.attachments) && item.attachments.length > 0)) {
            const existingUser = findTurnMessageElement(turnId, 'user');
            const firstAttachmentUrl = Array.isArray(item?.attachments) && item.attachments[0]?.id
                ? `/api/chat-attachments/${encodeURIComponent(String(item.attachments[0].id))}`
                : (item?.attachments?.[0]?.url || '');
            if (!existingUser) {
                appendMessage({
                    role: 'user',
                    content: item.user_content || '',
                    image: firstAttachmentUrl || undefined,
                    turnId
                }, { parent: fragment, skipScroll: true });
            }
            upsertChatMessageState({ role: 'user', content: item.user_content || '', image: firstAttachmentUrl || undefined, turnId });
        }
        if (hasAssistantContent) {
            const existingAssistant = findTurnMessageElement(turnId, 'assistant')
                || document.getElementById(assistantId);
            if (!existingAssistant) {
                appendMessage({ role: 'assistant', content: '', id: assistantId, turnId }, { parent: fragment, skipScroll: true });
            }
        }
    });

    if (fragment.childNodes.length > 0) {
        chatMessages.appendChild(fragment);
    }
    updateChatSessionRestoreProgress(snapshotTurns.length, snapshotTurns.length);

    snapshotTurns.forEach((item, index) => {
        const turnId = String(item?.turn_id || `snapshot-turn-${index + 1}`);
        const assistantId = buildServerAssistantMessageId(turnId, `snapshot-turn-${index + 1}`);
        const waitingForRemoteReply = passiveRunningSession && turnId === pendingTurnId;
        let assistantText = String(item?.assistant_content || '');
        let reasoningText = String(item?.reasoning?.content || '');
        let reasoningDuration = getSnapshotReasoningDuration(item);
        const processingDuration = getSnapshotProcessingDuration(item);
        const snapshotToolState = item.tool || sessionUISnapshot.tool_cards?.[turnId] || null;

        // Fallback: If no reasoning_content is explicitly defined but <think> exists in the text
        if (!reasoningText && assistantText.includes('<think>')) {
            const parts = assistantText.split(/<think>([\s\S]*?)<\/think>/);
            if (parts.length >= 3) {
                reasoningText = parts[1].trim();
            } else {
                const openParts = assistantText.split('<think>');
                if (openParts.length > 1) reasoningText = openParts[openParts.length - 1].trim();
            }
        }

        // Fallback: If no reasoning_content is explicitly defined but Gemma 4 reasoning channel exists
        const gemmaStartRegex = /<\|channel(?:\||>)?\s*thought/i;
        if (!reasoningText && gemmaStartRegex.test(assistantText)) {
            const startMatch = assistantText.match(gemmaStartRegex);
            const startIndex = startMatch.index + startMatch[0].length;
            const remainingText = assistantText.slice(startIndex);
            const gemmaEndRegex = /<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)/i;
            const endMatch = remainingText.match(gemmaEndRegex);
            if (endMatch) {
                reasoningText = remainingText.slice(0, endMatch.index).trim();
            } else {
                reasoningText = remainingText.trim();
            }
        }

        if (!waitingForRemoteReply && !item.task && item.skills.length === 0 && !hasAssistantSnapshotContent(assistantText, reasoningText, snapshotToolState)) {
            return;
        }

        ensureAssistantMessageElement(assistantId, turnId);
        if (waitingForRemoteReply) {
            ensurePassiveSyncPlaceholder(turnId, sessionSnapshot?.ID || 'default', sessionUISnapshot.last_event_seq || 0);
        }
        renderAppliedSkills(assistantId, item.skills);
        renderDesktopTask(assistantId, item.task);
        if (reasoningText && !config.hideThink) {
            AppState.session.replay.reasoningBuffers.set(assistantId, reasoningText);
            const card = ensureReasoningCard(assistantId);
            const titleEl = card?.querySelector('.reasoning-title');
            const metaEl = card?.querySelector('.section-meta');
            const bodyEl = card?.querySelector('.reasoning-body');
            if (card) {
                card.classList.remove('failed');
                card.classList.add('completed');
                card.dataset.collapsed = 'true';
                card.dataset.userExpanded = 'false';
                card.classList.add('collapsed');
                card.dataset.finalized = 'true';
                card.dataset.durationMs = String(Math.max(0, reasoningDuration));
                card.dataset.baseElapsedMs = String(Math.max(0, reasoningDuration));
                card.dataset.baseSyncedAt = String(Date.now());
                card.dataset.accumulatedDurationMs = String(Math.max(0, reasoningDuration));
                if (titleEl) {
                    titleEl.classList.remove('is-live');
                    titleEl.textContent = formatThoughtDuration(Math.max(0, reasoningDuration));
                }
                if (metaEl) {
                    metaEl.textContent = t('status.done');
                    metaEl.classList.remove('is-live');
                }
                if (bodyEl) bodyEl.textContent = reasoningText;
            }
        }
        if (isMeaningfulToolState(snapshotToolState)) {
            const toolName = snapshotToolState.tool_name || snapshotToolState.toolName || 'Tool';
            ensureToolCard(assistantId, toolName);
            setToolCardState(assistantId, snapshotToolState.state, snapshotToolState.summary, snapshotToolState.args, toolName);
            const card = getActiveToolCard(assistantId);
            if (card) {
                card._history = Array.isArray(snapshotToolState.history) ? [...snapshotToolState.history] : [];
                const historyEl = card.querySelector('.tool-card-history');
                renderToolHistory(card, historyEl, snapshotToolState.state);
            }
        }
        if (processingDuration > 0 || reasoningText || isMeaningfulToolState(snapshotToolState) || item.skills.length > 0) {
            finalizeActivityShell(assistantId, { durationMs: Math.max(0, processingDuration), outcome: 'done', force: true });
        }
        AppState.session.replay.messageBuffers.set(assistantId, assistantText);
        finalizeMessageContent(assistantId, assistantText);
        finalizeAssistantStatusCards(assistantId, 'done');
        setAssistantActionBarReady(assistantId);
        const turnStatus = String(item?.status || '').trim().toLowerCase();
        const turnIncomplete = turnStatus !== '' && turnStatus !== 'completed';
        upsertChatMessageState({ role: 'assistant', content: assistantText, turnId, incomplete: turnIncomplete });
    });

    AppState.session.replay.currentTurnId = lastTurnId;
    AppState.session.replay.currentAssistantId = lastAssistantId;
    return true;
}

function isActiveLocalTurn(turnId = '') {
    return !!turnId && !!AppState.chat.activeLocalTurnId && turnId === AppState.chat.activeLocalTurnId;
}

function hasSubstantiveChatMessages() {
    if (!chatMessages) return false;
    return !!chatMessages.querySelector(
        '.message.user, .message.assistant:not(.has-startup-card), .message.system'
    );
}

function hasSubstantiveAssistantMessages() {
    if (!chatMessages) return false;
    return !!chatMessages.querySelector('.message.assistant:not(.has-startup-card)');
}

function hasRestorableChatEvents(items = []) {
    return Array.isArray(items) && items.some((entry) => {
        const eventType = String(entry?.EventType || '').trim();
        return eventType && eventType !== 'session.cleared';
    });
}

function buildServerAssistantMessageId(turnId = '', fallbackKey = '') {
    const key = String(turnId || fallbackKey || 'default').trim();
    return `server-assistant-${key}`;
}

function getChatMessageElements() {
    if (!chatMessages) return [];
    return Array.from(chatMessages.children).filter((node) => (
        node instanceof HTMLElement
        && node.classList.contains('message')
    ));
}

function findTurnMessageElement(turnId = '', role = '') {
    const resolvedTurnId = String(turnId || '').trim();
    if (!resolvedTurnId || !chatMessages) return null;
    return getChatMessageElements().find((node) => {
        if (String(node.dataset?.turnId || '').trim() !== resolvedTurnId) return false;
        return !role || node.classList.contains(role);
    }) || null;
}

function findAssistantInsertAnchorForTurn(turnId = '', movingEl = null) {
    const resolvedTurnId = String(turnId || '').trim();
    if (!resolvedTurnId || !chatMessages) return null;
    const nodes = getChatMessageElements();
    const userIndex = nodes.findIndex((node) => (
        node.classList.contains('user')
        && String(node.dataset?.turnId || '').trim() === resolvedTurnId
    ));
    if (userIndex < 0) return null;

    for (let i = userIndex + 1; i < nodes.length; i += 1) {
        const node = nodes[i];
        if (node === movingEl) continue;
        const nodeTurnId = String(node.dataset?.turnId || '').trim();
        if (nodeTurnId && nodeTurnId !== resolvedTurnId) {
            return node;
        }
    }
    return null;
}

function placeAssistantMessageForTurn(assistantEl, turnId = '') {
    const resolvedTurnId = String(turnId || assistantEl?.dataset?.turnId || '').trim();
    if (!assistantEl || !chatMessages || !resolvedTurnId) return false;
    const userEl = findTurnMessageElement(resolvedTurnId, 'user');
    if (!userEl) return false;

    const anchor = findAssistantInsertAnchorForTurn(resolvedTurnId, assistantEl);
    if (anchor) {
        if (assistantEl.nextSibling !== anchor) {
            chatMessages.insertBefore(assistantEl, anchor);
        }
        return true;
    }

    const nodes = getChatMessageElements();
    const userIndex = nodes.indexOf(userEl);
    let lastSameTurnEl = userEl;
    for (let i = userIndex + 1; i < nodes.length; i += 1) {
        const node = nodes[i];
        if (node === assistantEl) continue;
        const nodeTurnId = String(node.dataset?.turnId || '').trim();
        if (nodeTurnId && nodeTurnId !== resolvedTurnId) break;
        if (nodeTurnId === resolvedTurnId) lastSameTurnEl = node;
    }
    if (lastSameTurnEl.nextSibling !== assistantEl) {
        lastSameTurnEl.after(assistantEl);
    }
    return true;
}

function upsertChatMessageState(entry, options = {}) {
    if (!entry?.role) return;
    if (!Array.isArray(AppState.chat.messages)) {
        AppState.chat.messages = [];
    }
    upsertChatMessageInArray(AppState.chat.messages, entry, options);
}

function hasAssistantSnapshotContent(assistantText = '', reasoningText = '', toolState = null) {
    if (String(assistantText || '').trim()) return true;
    if (String(reasoningText || '').trim() && !config.hideThink) return true;
    return isMeaningfulToolState(toolState);
}

function findAssistantMessageByTurnId(turnId = '') {
    return findTurnMessageElement(turnId, 'assistant');
}

function cleanupAssistantMessagesForTurn(turnId = '', preferredId = '') {
    const resolvedTurnId = String(turnId || '').trim();
    if (!resolvedTurnId || !chatMessages) return;
    const nodes = getChatMessageElements().filter((node) => (
        node.classList.contains('assistant')
        && String(node.dataset?.turnId || '').trim() === resolvedTurnId
    ));
    if (nodes.length <= 1) {
        if (nodes[0]) placeAssistantMessageForTurn(nodes[0], resolvedTurnId);
        return;
    }

    let keepNode = preferredId ? document.getElementById(preferredId) : null;
    if (!keepNode || !nodes.includes(keepNode)) {
        keepNode = [...nodes].reverse().find((node) => !isAssistantMessageVisiblyEmpty(node)) || nodes[nodes.length - 1];
    }

    nodes.forEach((node) => {
        if (node === keepNode) return;
        if (isAssistantMessageVisiblyEmpty(node) || keepNode) {
            node.remove();
        }
    });
    placeAssistantMessageForTurn(keepNode, resolvedTurnId);
}

function ensureServerReplayAssistant(turnId, sessionId, seq) {
    const resolvedTurnId = String(turnId || '').trim();
    const fallbackKey = `server-turn-${sessionId || 'default'}-${seq || '0'}`;
    const messageId = buildServerAssistantMessageId(resolvedTurnId, fallbackKey);
    const existingByTurn = findAssistantMessageByTurnId(resolvedTurnId || fallbackKey);
    if (existingByTurn) {
        if (!existingByTurn.id) {
            existingByTurn.id = messageId;
        }
        placeAssistantMessageForTurn(existingByTurn, resolvedTurnId || fallbackKey);
        AppState.session.replay.currentAssistantId = existingByTurn.id || messageId;
        cleanupAssistantMessagesForTurn(resolvedTurnId || fallbackKey, AppState.session.replay.currentAssistantId);
        return AppState.session.replay.currentAssistantId;
    }
    const stableMessageId = messageId;
    AppState.session.replay.currentAssistantId = stableMessageId;
    if (!document.getElementById(stableMessageId)) {
        ensureAssistantMessageElement(stableMessageId, resolvedTurnId || fallbackKey);
    }
    cleanupAssistantMessagesForTurn(resolvedTurnId || fallbackKey, stableMessageId);
    return stableMessageId;
}

function applyCurrentChatSessionSnapshot(session) {
    if (session && AppState.session.currentCache && AppState.session.currentCache.ID !== session.ID) {
        resetServerChatReplayState();
    }
    if (!session) {
        AppState.session.currentCache = null;
        AppState.chat.passive.sessionLLMRunning = false;
        syncGlobalLLMComposerUI(null);
        if (!AppState.chat.abortController && AppState.chat.isGenerating) {
            AppState.chat.isGenerating = false;
            updateSendButtonState();
            hideProgressDock();
        }
        return;
    }

    const nextClearedAt = extractSessionClearedAt(session);
    if (nextClearedAt && nextClearedAt !== AppState.session.clearedAt) {
        const hasActiveLocalTurn = !!AppState.chat.activeLocalTurnId || !!AppState.chat.activeLocalAssistantId;
        const snapshotTurns = getSessionSnapshotTurns(getCurrentChatSessionUISnapshot(session));
        if (!hasActiveLocalTurn && snapshotTurns.length === 0) {
            resetChatViewState();
            AppState.session.eventSeq = 0;
        }
        AppState.session.clearedAt = nextClearedAt;
    } else if (!nextClearedAt && AppState.session.clearedAt) {
        AppState.session.clearedAt = '';
    }

    AppState.session.currentCache = session;
    AppState.chat.passive.sessionLLMRunning = String(session?.Status || '').trim().toLowerCase() === 'running';
    if (!AppState.session.isRestoring) {
        syncSnapshotUserMessages(session);
    }
    syncGlobalLLMComposerUI();

    const serverGenerating = session.Status === 'running';
    if (!AppState.chat.abortController && AppState.chat.isGenerating !== serverGenerating) {
        AppState.chat.isGenerating = serverGenerating;
        updateSendButtonState();
    }
    if (!serverGenerating) {
        clearComposerBackgroundTask('server-chat-detached');
        hideProgressDock();
    }

    if (config.llmMode === 'stateful') {
        AppState.chat.stateful.lastResponseId = session.LastResponseID || null;
        AppState.chat.stateful.summary = session.SummaryText || '';
        AppState.chat.stateful.turnCount = Number(session.TurnCount || 0);
        AppState.chat.stateful.estimatedChars = Number(session.EstimatedChars || 0);
        AppState.chat.stateful.lastInputTokens = Number(session.LastInputTokens || 0);
        AppState.chat.stateful.lastOutputTokens = Number(session.LastOutputTokens || 0);
        AppState.chat.stateful.peakInputTokens = Number(session.PeakInputTokens || 0);
        updateStatefulBudgetIndicator();
    }

    syncPassiveGenerationUI(session);
}

function applyCurrentChatSessionEvent(entry) {
    if (!entry?.EventType) return;
    // Polling and SSE can deliver the same persisted event concurrently.
    const eventSeq = Number(entry.EventSeq || 0);
    if (eventSeq > 0 && eventSeq <= AppState.session.eventSeq) return;

    let payload = {};
    try {
        payload = JSON.parse(entry.PayloadJSON || '{}');
    } catch (_) {
        payload = {};
    }

    const sessionId = entry.SessionID || 'default';
    const entryTurnId = String(entry.TurnID || payload.turn_id || '').trim();
    // Older clients left some completion events unassigned. They cannot update
    // whichever turn happens to be visible when they are replayed.
    if (!entryTurnId && ['chat.end', 'request.complete', 'generation.finished'].includes(entry.EventType)) return;
    const isLocalActiveTurn = isActiveLocalTurn(entryTurnId);
    const isPassiveRunning = !isLocalActiveTurn && isPassiveServerSession(AppState.session.currentCache);

    if (isLocalActiveTurn) {
        switch (entry.EventType) {
            case 'message.created':
            case 'prompt_processing.progress':
            case 'model_load.start':
            case 'model_load.progress':
            case 'model_load.end':
                return;
            default:
                break;
        }
    }

    if (!isLocalActiveTurn && !isPassiveRunning) {
        switch (entry.EventType) {
            case 'message.delta':
            case 'reasoning.start':
            case 'reasoning.delta':
            case 'reasoning.end':
            case 'skill.applied':
            case 'task.progress':
            case 'task.confirmation_required':
            case 'task.preview':
            case 'tool_call.start':
            case 'tool_call.arguments':
            case 'tool_call.success':
            case 'tool_call.failure':
            case 'prompt_processing.progress':
            case 'model_load.start':
            case 'model_load.progress':
            case 'model_load.end':
                return;
            default:
                break;
        }
    }

    const assistantScopedEvents = new Set([
        'message.delta',
        'reasoning.start',
        'reasoning.delta',
        'reasoning.end',
        'skill.applied',
        'task.progress',
        'task.confirmation_required',
        'task.preview',
        'tool_call.start',
        'tool_call.arguments',
        'tool_call.success',
        'tool_call.failure',
        'chat.end',
        'request.complete'
    ]);
    if (!isLocalActiveTurn && entryTurnId && assistantScopedEvents.has(entry.EventType)) {
        AppState.session.replay.currentTurnId = entryTurnId;
        AppState.session.replay.currentAssistantId = ensureServerReplayAssistant(entryTurnId, sessionId, entry.EventSeq);
    }

    switch (entry.EventType) {
        case 'task.progress':
        case 'task.confirmation_required': {
            const id = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (id && payload.task) renderDesktopTask(id, payload.task);
            break;
        }
        case 'generation.started':
            if (isPassiveRunning) {
                syncPassiveGenerationUI(AppState.session.currentCache, payload.phase || 'queued');
            }
            if (!isLocalActiveTurn && AppState.session.replay.currentAssistantId) {
                startActivityShell(AppState.session.replay.currentAssistantId, { phase: 'preparing' });
            }
            break;
        case 'generation.first_token': {
            if (isPassiveRunning) {
                syncPassiveGenerationUI(AppState.session.currentCache, payload.phase || 'answering');
            }
            const firstTokenAssistantId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (firstTokenAssistantId && payload.phase === 'answering') {
                const procMs = parseFiniteMs(payload.processing_elapsed_ms);
                if (procMs !== null) {
                    finalizeActivityShell(firstTokenAssistantId, { durationMs: procMs, outcome: 'done' });
                }
            }
            break;
        }
        case 'generation.phase':
            if (isPassiveRunning) {
                syncPassiveGenerationUI(AppState.session.currentCache, payload.phase || '');
            }
            break;
        case 'generation.finished':
            AppState.chat.passive.sessionLLMRunning = false;
            AppState.chat.passive.placeholder = '';
            inputContainer?.classList.remove('is-passive-generating');
            clearComposerBackgroundTask('passive-server-chat');
            syncGlobalLLMComposerUI();
            updateMessageInputPlaceholder();
            break;
        case 'message.created': {
            if (entry.Role === 'user') {
                const userContent = payload.content || '';
                if (!userContent) break;
                const turnId = entryTurnId || `server-turn-${sessionId}-${entry.EventSeq}`;
                if (isLocalActiveTurn) {
                    AppState.session.replay.currentTurnId = turnId;
                    AppState.session.replay.currentAssistantId = AppState.chat.activeLocalAssistantId || '';
                    break;
                }
                AppState.session.replay.currentTurnId = turnId;
                AppState.session.replay.currentAssistantId = '';
                if (!findTurnMessageElement(turnId, 'user')) {
                    appendMessage({ role: 'user', content: userContent, turnId });
                }
                const existingAssistant = findTurnMessageElement(turnId, 'assistant');
                if (existingAssistant) {
                    placeAssistantMessageForTurn(existingAssistant, turnId);
                }
                upsertChatMessageState({ role: 'user', content: userContent, turnId });
            }
            break;
        }
        case 'message.delta': {
            let assistantId = '';
            if (isLocalActiveTurn) {
                AppState.session.replay.currentTurnId = entryTurnId || AppState.session.replay.currentTurnId;
                AppState.session.replay.currentAssistantId = AppState.chat.activeLocalAssistantId || '';
                assistantId = AppState.chat.activeLocalAssistantId || '';
            } else {
                const eventTurnId = entryTurnId
                    || AppState.session.replay.currentTurnId
                    || `server-turn-${sessionId}-${entry.EventSeq}`;
                AppState.session.replay.currentTurnId = eventTurnId;
                assistantId = ensureServerReplayAssistant(eventTurnId, sessionId, entry.EventSeq);
            }
            if (!assistantId) break;
            hideProgressDock();
            const next = typeof payload.full_content === 'string'
                ? payload.full_content
                : appendStreamDelta(AppState.session.replay.messageBuffers.get(assistantId) || '', String(payload.content || ''));

            // Deep Sync Rationale: Do not buffer the "Generation in progress..." placeholder text
            // so that it doesn't get treated as final content if the server doesn't send a full_content payload later.
            if (next !== getPassiveSyncWaitingText()) {
                AppState.session.replay.messageBuffers.set(assistantId, next);
            }
            updateSyncedMessageContent(assistantId, next);

            // Handle text-based reasoning tags for passive sync (DeepSeek / LM Studio)
            if (config.llmMode === 'lm-studio' && !config.hideThink) {
                const hasAnalysis = next.includes('<|channel|>analysis');
                const hasFinal = next.includes('<|channel|>final');
                const hasThink = next.includes('<think>');
                const hasThinkEnd = next.includes('</think>');
                const gemmaStartRegex = /<\|channel(?:\||>)?\s*thought/i;
                const gemmaEndRegex = /<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)/i;
                const hasGemmaStart = gemmaStartRegex.test(next);
                const hasGemmaEnd = gemmaEndRegex.test(next);

                if ((hasAnalysis && !hasFinal) || (hasThink && !hasThinkEnd) || (hasGemmaStart && !hasGemmaEnd)) {
                    let statusText = "Thinking...";
                    if (hasAnalysis) {
                        const parts = next.split('<|channel|>analysis');
                        statusText = parts[parts.length - 1].split('<|channel|>')[0].trim();
                    } else if (hasThink) {
                        const parts = next.split('<think>');
                        statusText = parts[parts.length - 1].split('</think>')[0].trim();
                    } else if (hasGemmaStart) {
                        const startMatch = next.match(gemmaStartRegex);
                        const startIndex = startMatch.index + startMatch[0].length;
                        const remainingText = next.slice(startIndex);
                        const endMatch = remainingText.match(gemmaEndRegex);
                        statusText = endMatch ? remainingText.slice(0, endMatch.index).trim() : remainingText.trim();
                    }
                    if (statusText.length > 150) statusText = "..." + statusText.slice(-147);
                    showReasoningStatus(assistantId, statusText, false);
                } else if (hasFinal || hasThinkEnd || (hasGemmaStart && hasGemmaEnd)) {
                    showReasoningStatus(assistantId, null, true);
                }
            }

            cleanupAssistantMessagesForTurn(AppState.session.replay.currentTurnId || entryTurnId, assistantId);
            break;
        }
        case 'reasoning.start':
            if (!isLocalActiveTurn && !AppState.session.replay.currentAssistantId && (entryTurnId || AppState.session.replay.currentTurnId)) {
                const nextTurnId = entryTurnId || AppState.session.replay.currentTurnId;
                AppState.session.replay.currentTurnId = nextTurnId;
                AppState.session.replay.currentAssistantId = ensureServerReplayAssistant(nextTurnId, sessionId, entry.EventSeq);
            }
            {
                const reasoningAssistantId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
                const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms ?? payload.elapsed_ms);
                if (reasoningAssistantId) {
                    if (!AppState.session.replay.reasoningBuffers.has(reasoningAssistantId)) {
                        AppState.session.replay.reasoningBuffers.set(reasoningAssistantId, '');
                    }
                    if (!isLocalActiveTurn) {
                        startActivityShell(reasoningAssistantId, { phase: 'thinking', elapsedMs: procMs });
                    } else if (procMs !== null) {
                        updateActivityShell(reasoningAssistantId, { phase: 'thinking', elapsedMs: procMs });
                    }
                    if (payload.started_at) {
                        setReasoningCardStartedAt(reasoningAssistantId, payload.started_at);
                    }
                    showReasoningStatus(reasoningAssistantId, '...', false, reasonMs);
                }
            }
            break;
        case 'reasoning.delta':
            if (!isLocalActiveTurn && !AppState.session.replay.currentAssistantId && (entryTurnId || AppState.session.replay.currentTurnId)) {
                const nextTurnId = entryTurnId || AppState.session.replay.currentTurnId;
                AppState.session.replay.currentTurnId = nextTurnId;
                AppState.session.replay.currentAssistantId = ensureServerReplayAssistant(nextTurnId, sessionId, entry.EventSeq);
            }
            {
                const reasoningAssistantId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
                const reasoningText = payload.content || payload.reasoning_content || payload.text || payload.delta?.content || '';
                const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms ?? payload.elapsed_ms);
                if (reasoningAssistantId) {
                    const prevReasoning = AppState.session.replay.reasoningBuffers.get(reasoningAssistantId) || '';
                    const nextReasoning = appendStreamDelta(prevReasoning, reasoningText);
                    AppState.session.replay.reasoningBuffers.set(reasoningAssistantId, nextReasoning);
                    updateActivityShell(reasoningAssistantId, { phase: 'thinking', elapsedMs: procMs });
                    showReasoningStatus(reasoningAssistantId, nextReasoning || '...', false, reasonMs);
                }
                break;
            }
        case 'reasoning.end': {
            const reasoningAssistantId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (reasoningAssistantId) {
                const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms ?? payload.elapsed_ms);
                updateActivityShell(reasoningAssistantId, { elapsedMs: procMs });
                finalizeReasoningStatus(reasoningAssistantId, 'done', '', reasonMs);
            }
            break;
        }
        case 'skill.applied': {
            let skillAssistantId = '';
            if (isLocalActiveTurn) {
                skillAssistantId = AppState.chat.activeLocalAssistantId || '';
            } else {
                const skillTurnId = entryTurnId
                    || AppState.session.replay.currentTurnId
                    || `server-turn-${sessionId}-${entry.EventSeq}`;
                AppState.session.replay.currentTurnId = skillTurnId;
                skillAssistantId = ensureServerReplayAssistant(skillTurnId, sessionId, entry.EventSeq);
            }
            if (skillAssistantId) {
                const skillSummary = window.DKSTActivityLabel?.describeSkillActivity?.(payload.skills, config.language) || '';
                updateActivityShell(skillAssistantId, { phase: 'working', summary: skillSummary });
                renderAppliedSkills(skillAssistantId, payload.skills);
            }
            break;
        }
        case 'tool_call.start': {
            if (!isLocalActiveTurn && !AppState.session.replay.currentAssistantId && (entryTurnId || AppState.session.replay.currentTurnId)) {
                const nextTurnId = entryTurnId || AppState.session.replay.currentTurnId;
                AppState.session.replay.currentTurnId = nextTurnId;
                AppState.session.replay.currentAssistantId = ensureServerReplayAssistant(nextTurnId, sessionId, entry.EventSeq);
            }
            const targetId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (targetId) {
                const replayBuf = AppState.session.replay.messageBuffers.get(targetId);
                if (replayBuf) {
                    if (config.keepToolPreamble) {
                        if (replayBuf.trim() && !replayBuf.endsWith('\n\n')) {
                            AppState.session.replay.messageBuffers.set(targetId, replayBuf.replace(/\n*$/, '') + '\n\n');
                        }
                    } else {
                        AppState.session.replay.messageBuffers.set(targetId, '');
                        updateMessageContent(targetId, '');
                    }
                }
                const toolSummary = window.DKSTActivityLabel?.describeToolActivity?.(payload.tool || '', payload.arguments || null, config.language) || '';
                updateActivityShell(targetId, { phase: 'working', summary: toolSummary });
                setToolCardState(targetId, 'running', '', null, payload.tool || '');
            }
            break;
        }
        case 'tool_call.arguments': {
            if (!isLocalActiveTurn && !AppState.session.replay.currentAssistantId && (entryTurnId || AppState.session.replay.currentTurnId)) {
                const nextTurnId = entryTurnId || AppState.session.replay.currentTurnId;
                AppState.session.replay.currentTurnId = nextTurnId;
                AppState.session.replay.currentAssistantId = ensureServerReplayAssistant(nextTurnId, sessionId, entry.EventSeq);
            }
            const targetId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (targetId) {
                const toolSummary = window.DKSTActivityLabel?.describeToolActivity?.(payload.tool || '', payload.arguments || null, config.language) || '';
                updateActivityShell(targetId, { phase: 'working', summary: toolSummary });
                setToolCardState(targetId, 'running', '', payload.arguments || null, payload.tool || '', payload.recovered === true);
            }
            break;
        }
        case 'tool_call.success': {
            if (payload.tool === 'create_user_skill') {
                loadSkillCatalog().catch(() => {});
            }
            const targetId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (targetId) {
                appendToolEvidenceHistory(targetId, payload.evidence);
                setToolCardState(targetId, 'success', getWebEvidenceSummary(targetId) || t('tool.executionFinished'), null, payload.tool || '');
                const postSummary = window.DKSTActivityLabel?.describePostToolActivity?.(config.language, payload.tool || '') || '';
                updateActivityShell(targetId, { phase: 'working', summary: postSummary });
            }
            break;
        }
        case 'tool_call.failure': {
            const targetId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (targetId) {
                setToolCardState(targetId, 'failure', payload.reason || t('tool.unknownError'), null, payload.tool || '');
                const postSummary = window.DKSTActivityLabel?.describePostToolActivity?.(config.language, payload.tool || '') || '';
                updateActivityShell(targetId, { phase: 'working', summary: postSummary });
            }
            break;
        }
        case 'prompt_processing.progress': {
            const targetId = isLocalActiveTurn ? AppState.chat.activeLocalAssistantId : AppState.session.replay.currentAssistantId;
            if (targetId) {
                updateActivityShell(targetId, { phase: 'reading', summary: '' });
            }
            renderProgressDock(t('progress.processingPrompt'), (payload.progress || 0) * 100, 'prompt-processing', false);
            break;
        }
        case 'model_load.start':
            if (isLocalActiveTurn) {
                renderProgressDock(t('progress.loadingModel'), null, 'model-loading', true);
                break;
            }
            renderProgressDock(t('progress.loadingModel'), null, 'model-loading', true);
            break;
        case 'model_load.progress':
            if (isLocalActiveTurn) {
                renderProgressDock(t('progress.loadingModel'), (payload.progress || 0) * 100, 'model-loading', false);
                break;
            }
            renderProgressDock(t('progress.loadingModel'), (payload.progress || 0) * 100, 'model-loading', false);
            break;
        case 'model_load.end':
            if (isLocalActiveTurn) {
                renderProgressDock(`${t('progress.modelLoaded')} (${payload.load_time_seconds?.toFixed?.(1) || '?'}s)`, 100, 'model-loading', false);
                break;
            }
            renderProgressDock(`${t('progress.modelLoaded')} (${payload.load_time_seconds?.toFixed?.(1) || '?'}s)`, 100, 'model-loading', false);
            break;
        case 'chat.end':
        case 'request.complete':
            AppState.chat.passive.sessionLLMRunning = false;
            AppState.chat.passive.placeholder = '';
            inputContainer?.classList.remove('is-passive-generating');
            clearComposerBackgroundTask('passive-server-chat');
            syncGlobalLLMComposerUI();
            if (isLocalActiveTurn) {
                const localId = AppState.chat.activeLocalAssistantId;
                const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms);
                if (localId) {
                    const payloadToolState = extractToolStateFromPayload(payload);
                    if (isMeaningfulToolState(payloadToolState)) {
                        const card = ensureToolCard(localId, payloadToolState.toolName || 'Tool');
                        if (card) {
                            card._history = Array.isArray(payloadToolState.history) ? [...payloadToolState.history] : [];
                        }
                        setToolCardState(localId, payloadToolState.state || 'success', payloadToolState.summary || '', payloadToolState.args || null, payloadToolState.toolName || '');
                    }
                    const payloadReasoningText = extractReasoningContentFromPayload(payload);
                    if (payloadReasoningText && !AppState.session.replay.reasoningBuffers.get(localId)) {
                        AppState.session.replay.reasoningBuffers.set(localId, payloadReasoningText);
                        showReasoningStatus(localId, payloadReasoningText, false, reasonMs);
                    }
                    const existingReasoningCard = getAssistantMessageParts(localId).reasoningHost?.querySelector('.reasoning-status');
                    if (AppState.session.replay.reasoningBuffers.has(localId) || existingReasoningCard) {
                        const alreadyFinalized = existingReasoningCard?.dataset?.finalized === 'true';
                        if (!alreadyFinalized || reasonMs !== null) {
                            finalizeReasoningStatus(localId, 'done', '', reasonMs);
                        }
                    }
                    if (procMs !== null || getAssistantMessageParts(localId).activityShell?.classList.contains('is-live')) {
                        finalizeActivityShell(localId, { durationMs: procMs, outcome: 'done' });
                    }
                    const payloadFinalText = extractFinalAssistantContentFromPayload(payload);
                    const finalText = payloadFinalText || (AppState.session.replay.messageBuffers.get(localId) || '');
                    if (payloadFinalText) {
                        AppState.session.replay.messageBuffers.set(localId, payloadFinalText);
                    }
                    const followLatest = !!payloadFinalText && getStreamingScrollMode() !== 'label-top';
                    const wasNearBottom = followLatest && isChatNearBottom();
                    finalizeMessageContent(localId, finalText);
                    if (followLatest) scrollToBottom(wasNearBottom);
                    finalizeAssistantStatusCards(localId, 'done');
                    setAssistantActionBarReady(localId);
                    if (finalText) {
                        upsertChatMessageState({
                            role: 'assistant',
                            content: finalText,
                            turnId: entryTurnId || AppState.chat.activeLocalTurnId
                        });
                    }
                }
                AppState.chat.activeLocalTurnId = '';
                AppState.chat.activeLocalAssistantId = '';
                hideProgressDock();
                cleanupTrailingEmptyAssistantMessages();
                break;
            }
            const resolvedTurnId = entryTurnId;
            const currentAssistantTurnId = String(
                document.getElementById(AppState.session.replay.currentAssistantId || '')?.dataset?.turnId || ''
            ).trim();
            AppState.session.replay.currentTurnId = resolvedTurnId;
            if (!AppState.session.replay.currentAssistantId || currentAssistantTurnId !== resolvedTurnId) {
                AppState.session.replay.currentAssistantId = ensureServerReplayAssistant(resolvedTurnId, sessionId, entry.EventSeq);
            }
            if (AppState.session.replay.currentAssistantId) {
                const replayId = AppState.session.replay.currentAssistantId;
                const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms);
                const payloadToolState = extractToolStateFromPayload(payload);
                if (isMeaningfulToolState(payloadToolState)) {
                    const card = ensureToolCard(replayId, payloadToolState.toolName || 'Tool');
                    if (card) {
                        card._history = Array.isArray(payloadToolState.history) ? [...payloadToolState.history] : [];
                    }
                    setToolCardState(replayId, payloadToolState.state || 'success', payloadToolState.summary || '', payloadToolState.args || null, payloadToolState.toolName || '');
                }
                const payloadReasoningText = extractReasoningContentFromPayload(payload);
                if (payloadReasoningText && !AppState.session.replay.reasoningBuffers.get(replayId)) {
                    AppState.session.replay.reasoningBuffers.set(replayId, payloadReasoningText);
                    showReasoningStatus(replayId, payloadReasoningText, false, reasonMs);
                }
                const existingReasoningCard = getAssistantMessageParts(replayId).reasoningHost?.querySelector('.reasoning-status');
                if (AppState.session.replay.reasoningBuffers.has(replayId) || existingReasoningCard) {
                    const alreadyFinalized = existingReasoningCard?.dataset?.finalized === 'true';
                    if (!alreadyFinalized || reasonMs !== null) {
                        finalizeReasoningStatus(replayId, 'done', '', reasonMs);
                    }
                }
                if (procMs !== null || getAssistantMessageParts(replayId).activityShell?.classList.contains('is-live')) {
                    finalizeActivityShell(replayId, { durationMs: procMs, outcome: 'done' });
                }
                const payloadFinalText = extractFinalAssistantContentFromPayload(payload);
                const finalText = payloadFinalText || (AppState.session.replay.messageBuffers.get(replayId) || '');
                const wasNearBottom = !!payloadFinalText && getStreamingScrollMode() !== 'label-top' && isChatNearBottom();
                if (payloadFinalText) {
                    AppState.session.replay.messageBuffers.set(replayId, payloadFinalText);
                }
                finalizeMessageContent(replayId, finalText);
                finalizeAssistantStatusCards(replayId, 'done');
                setAssistantActionBarReady(replayId);
                if (finalText) {
                    upsertChatMessageState({
                        role: 'assistant',
                        content: finalText,
                        turnId: AppState.session.replay.currentTurnId || entryTurnId
                    });
                }
                cleanupAssistantMessagesForTurn(AppState.session.replay.currentTurnId || entryTurnId, replayId);
                if (getStreamingScrollMode() !== 'label-top') {
                    holdAutoScrollAtBottom(900);
                    scrollToBottom(wasNearBottom || isChatNearBottom());
                } else {
                    updateScrollToBottomButton();
                }
            }
            hideProgressDock();
            cleanupTrailingEmptyAssistantMessages();
            break;
        case 'request.cancelled':
            AppState.chat.passive.sessionLLMRunning = false;
            if (isLocalActiveTurn) {
                if (AppState.chat.activeLocalAssistantId) {
                    finalizeAssistantStatusCards(AppState.chat.activeLocalAssistantId, 'stopped', t('status.stopped'));
                }
                AppState.chat.activeLocalTurnId = '';
                AppState.chat.activeLocalAssistantId = '';
                cleanupTrailingEmptyAssistantMessages();
                break;
            }
            if (AppState.session.replay.currentAssistantId) {
                finalizeAssistantStatusCards(AppState.session.replay.currentAssistantId, 'stopped', t('status.stopped'));
            }
            hideProgressDock();
            syncGlobalLLMComposerUI();
            cleanupTrailingEmptyAssistantMessages();
            break;
        case 'session.cleared': {
            const clearedAt = String(payload.cleared_at || '').trim();
            const hasActiveLocalTurn = !!AppState.chat.activeLocalTurnId || !!AppState.chat.activeLocalAssistantId;
            const alreadyCleared = !!clearedAt && clearedAt === AppState.session.clearedAt;
            const currentSnapshotTurns = getSessionSnapshotTurns(getCurrentChatSessionUISnapshot(AppState.session.currentCache));
            if (hasActiveLocalTurn || alreadyCleared || currentSnapshotTurns.length > 0) {
                if (clearedAt && !AppState.session.clearedAt && currentSnapshotTurns.length === 0) {
                    AppState.session.clearedAt = clearedAt;
                }
                break;
            }
            resetChatViewState();
            AppState.chat.stateful.pendingResetReason = 'manual_clear_chat';
            AppState.session.clearedAt = clearedAt || AppState.session.clearedAt;
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
            scheduleChatSessionPolling(1200);
            break;
        }
    }
}

async function syncCurrentChatSessionFromServer() {
    if (AppState.session.syncPromise) {
        AppState.session.pendingSync = true;
        return AppState.session.syncPromise;
    }

    AppState.session.syncPromise = (async () => {
        do {
            AppState.session.pendingSync = false;
            await syncCurrentChatSessionFromServerInternal();
        } while (AppState.session.pendingSync);
    })().finally(() => {
        AppState.session.syncPromise = null;
    });

    return AppState.session.syncPromise;
}

async function syncCurrentChatSessionFromServerInternal() {
    if (!AppState.session.currentUser) return;
    if (isInNewChatDraftMode()) return;

    const syncEpoch = chatSessionViewEpoch;
    const isSyncStale = (candidateSession = null) => (
        syncEpoch !== chatSessionViewEpoch
        || isInNewChatDraftMode()
        || (candidateSession && !isSessionMatchingActiveView(candidateSession))
    );

    const session = await fetchCurrentChatSession();
    if (isSyncStale(session)) return;
    applyCurrentChatSessionSnapshot(session);
    const hasLocalInFlightResponse = !!AppState.chat.activeLocalTurnId || !!AppState.chat.activeLocalAssistantId || !!AppState.chat.isGenerating;
    const hasServerOwnedSession = !!session && String(session?.Status || '').trim().length > 0;
    if (hasLocalInFlightResponse && !AppState.chat.abortController && hasServerOwnedSession && !AppState.session.retryRecoveryInProgress) {
        relinquishLocalStreamOwnership(`session-sync:${session?.Status || 'none'}`);
    }

    if (!session) {
        scheduleChatSessionPolling(1800);
        return;
    }

    const hasRenderedMessages = hasSubstantiveAssistantMessages();
    const sessionUISnapshot = getCurrentChatSessionUISnapshot(session);
    const snapshotTurns = getSessionSnapshotTurns(sessionUISnapshot);
    const hasAssistantTurnInSnapshot = snapshotTurns.some((turn) => (
        !!turn.task
        || turn.skills.length > 0
        || hasAssistantSnapshotContent(turn.assistant_content, turn.reasoning?.content, turn.tool)
    ));
    const needsSnapshotHydration = snapshotTurns.length > 0 && (
        (AppState.session.eventSeq === 0 && !hasRenderedMessages)
        || (hasUserMessagesWithoutAssistantMessages() && hasAssistantTurnInSnapshot && !AppState.chat.abortController)
    );
    if (needsSnapshotHydration) {
        const snapshotLastEventSeq = Number(sessionUISnapshot.last_event_seq || 0);
        if (!AppState.session.isRestoring) {
            beginChatSessionRestore(snapshotTurns.length);
        }
        let latestSession = session;
        try {
            updateChatSessionRestoreProgress(0, snapshotTurns.length);
            let trailingItems = [];
            let afterSeq = snapshotLastEventSeq;
            while (true) {
                const page = await fetchCurrentChatSessionEvents(afterSeq, 200);
                if (isSyncStale(page.session)) return;
                if (page.session) {
                    latestSession = page.session;
                    applyCurrentChatSessionSnapshot(page.session);
                }
                const pageItems = Array.isArray(page.items) ? page.items : [];
                if (pageItems.length === 0) break;
                trailingItems = trailingItems.concat(pageItems);
                afterSeq = Number(pageItems[pageItems.length - 1].EventSeq || afterSeq);
                if (pageItems.length < 200) break;
            }
            if (isSyncStale(latestSession)) return;
            const latestUISnapshot = getCurrentChatSessionUISnapshot(latestSession);
            const latestSnapshotLastEventSeq = Number(latestUISnapshot.last_event_seq || snapshotLastEventSeq || 0);
            hydrateChatSessionUISnapshot(latestSession);
            if (trailingItems.length > 0) {
                dismissStartupCards();
                for (const entry of trailingItems) {
                    if (String(entry?.EventType || '').trim() === 'session.cleared') {
                        AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
                        continue;
                    }
                    applyCurrentChatSessionEvent(entry);
                    AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
                }
            }
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, latestSnapshotLastEventSeq);
            updateChatSessionRestoreProgress(snapshotTurns.length + trailingItems.length, snapshotTurns.length + trailingItems.length);
        } finally {
            finishChatSessionRestore();
        }
        scheduleChatSessionPolling(latestSession.Status === 'running' ? 900 : 1600);
        return;
    }

    const result = await fetchCurrentChatSessionEvents(AppState.session.eventSeq, 200);
    if (isSyncStale(result.session)) return;
    if (result.session) {
        applyCurrentChatSessionSnapshot(result.session);
    }

    const renderedMessagesNow = hasSubstantiveAssistantMessages();
    const hasRestorableEvents = hasRestorableChatEvents(result.items);
    const shouldRestoreSnapshot = AppState.session.eventSeq === 0 && result.totalCount > 0 && hasRestorableEvents && !renderedMessagesNow;
    const shouldFastForwardSeqOnly = AppState.session.eventSeq === 0 && result.totalCount > 0 && (!hasRestorableEvents || renderedMessagesNow);
    if (shouldRestoreSnapshot) {
        beginChatSessionRestore(result.totalCount);
        try {
            let allItems = Array.isArray(result.items) ? [...result.items] : [];
            updateChatSessionRestoreProgress(allItems.length, result.totalCount);
            let afterSeq = allItems.length > 0 ? Number(allItems[allItems.length - 1].EventSeq || 0) : 0;

            while (allItems.length < result.totalCount) {
                const page = await fetchCurrentChatSessionEvents(afterSeq, 200);
                if (isSyncStale(page.session)) return;
                const pageItems = Array.isArray(page.items) ? page.items : [];
                if (pageItems.length === 0) break;
                allItems = allItems.concat(pageItems);
                afterSeq = Number(pageItems[pageItems.length - 1].EventSeq || afterSeq);
                updateChatSessionRestoreProgress(allItems.length, result.totalCount);
            }

            if (isSyncStale(result.session || session)) return;
            hydrateChatSessionEventsSnapshot(allItems, result.session || session);
            for (const entry of allItems) {
                AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
            }
        } finally {
            finishChatSessionRestore();
        }
    } else if (shouldFastForwardSeqOnly) {
        for (const entry of result.items) {
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
        }
    } else if (Array.isArray(result.items) && result.items.length > 0) {
        dismissStartupCards();
        for (const entry of result.items) {
            applyCurrentChatSessionEvent(entry);
            AppState.session.eventSeq = Math.max(AppState.session.eventSeq, Number(entry.EventSeq || 0));
        }
    }

    if (session.Status === 'running') {
        scheduleChatSessionPolling(900);
    } else {
        scheduleChatSessionPolling(1600);
    }
}

function hydrateChatSessionEventsSnapshot(items, sessionSnapshot = null) {
    if (!Array.isArray(items) || items.length === 0) return;

    const sessionUISnapshot = getCurrentChatSessionUISnapshot(sessionSnapshot);
    const passiveRunningSession = isPassiveServerSession(sessionSnapshot);
    chatMessages?.classList.add('is-session-hydrating');
    resetChatViewState();
    dismissStartupCards();
    AppState.chat.messages = [];

    const users = [];
    const assistantByTurn = new Map();
    const assistantTextById = new Map();
    const reasoningTextById = new Map();
    const reasoningStartedAtById = new Map();
    const reasoningDurationById = new Map();
    const processingDurationById = new Map();
    const appliedSkillsById = new Map();
    const toolStateById = new Map();
    const assistantOrder = [];

    let currentTurnId = '';
    let currentAssistantId = '';
    let currentSessionId = 'default';

    const ensureAssistantId = (turnId, eventSeq) => {
        const key = turnId || `server-turn-default-${eventSeq}`;
        if (!assistantByTurn.has(key)) {
            const assistantId = buildServerAssistantMessageId(key, `server-turn-${currentSessionId}-${eventSeq}`);
            assistantByTurn.set(key, assistantId);
            assistantOrder.push({ turnId: key, assistantId });
        }
        return assistantByTurn.get(key);
    };

    for (const entry of items) {
        let payload = {};
        try {
            payload = JSON.parse(entry?.PayloadJSON || '{}');
        } catch (_) {
            payload = {};
        }

        currentSessionId = entry?.SessionID || currentSessionId;
        const entryTurnId = entry?.TurnID || payload.turn_id || '';

        switch (entry?.EventType) {
            case 'message.created': {
                if (entry.Role !== 'user') break;
                const userContent = String(payload.content || '');
                if (!userContent) break;
                currentTurnId = entryTurnId || `server-turn-${currentSessionId}-${entry.EventSeq}`;
                currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                users.push({ turnId: currentTurnId, content: userContent });
                break;
            }
            case 'message.delta': {
                if (!currentTurnId) {
                    currentTurnId = entryTurnId || `server-turn-${currentSessionId}-${entry.EventSeq}`;
                }
                currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                const next = typeof payload.full_content === 'string'
                    ? payload.full_content
                    : appendStreamDelta(assistantTextById.get(currentAssistantId) || '', String(payload.content || ''));
                assistantTextById.set(currentAssistantId, next);
                break;
            }
            case 'reasoning.start': {
                if (!currentAssistantId && currentTurnId) {
                    currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                }
                if (currentAssistantId) {
                    if (!reasoningTextById.has(currentAssistantId)) {
                        reasoningTextById.set(currentAssistantId, '');
                    }
                    if (payload.started_at) {
                        reasoningStartedAtById.set(currentAssistantId, payload.started_at);
                    }
                }
                break;
            }
            case 'reasoning.delta': {
                if (!currentAssistantId && currentTurnId) {
                    currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                }
                if (currentAssistantId) {
                    const prev = reasoningTextById.get(currentAssistantId) || '';
                    const delta = String(payload.content || payload.reasoning_content || payload.text || payload.delta?.content || '');
                    const next = appendStreamDelta(prev, delta);
                    reasoningTextById.set(currentAssistantId, next);
                }
                break;
            }
            case 'generation.first_token': {
                if (!currentAssistantId && currentTurnId) {
                    currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                }
                if (currentAssistantId && payload.phase === 'answering') {
                    const procMs = parseFiniteMs(payload.processing_elapsed_ms);
                    if (procMs !== null) {
                        processingDurationById.set(currentAssistantId, procMs);
                    }
                    const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms);
                    if (reasonMs !== null && reasonMs > 0) {
                        reasoningDurationById.set(currentAssistantId, reasonMs);
                    }
                }
                break;
            }
            case 'reasoning.end': {
                if (!currentAssistantId && currentTurnId) {
                    currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                }
                if (currentAssistantId) {
                    const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms ?? payload.elapsed_ms);
                    if (reasonMs !== null) {
                        reasoningDurationById.set(currentAssistantId, reasonMs);
                    }
                    const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                    if (procMs !== null && !processingDurationById.has(currentAssistantId)) {
                        processingDurationById.set(currentAssistantId, procMs);
                    }
                }
                break;
            }
            case 'chat.end':
            case 'request.complete': {
                if (!currentAssistantId && currentTurnId) {
                    currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                }
                if (currentAssistantId) {
                    const procMs = parseFiniteMs(payload.processing_elapsed_ms ?? payload.total_elapsed_ms);
                    if (procMs !== null && !processingDurationById.has(currentAssistantId)) {
                        processingDurationById.set(currentAssistantId, procMs);
                    }
                    const reasonMs = parseFiniteMs(payload.reasoning_elapsed_ms);
                    if (reasonMs !== null && reasonMs > 0 && !reasoningDurationById.has(currentAssistantId)) {
                        reasoningDurationById.set(currentAssistantId, reasonMs);
                    }
                }
                break;
            }
            case 'skill.applied': {
                if (!currentTurnId) {
                    currentTurnId = entryTurnId || `server-turn-${currentSessionId}-${entry.EventSeq}`;
                }
                currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                appliedSkillsById.set(currentAssistantId, Array.isArray(payload.skills) ? payload.skills : []);
                break;
            }
            case 'tool_call.start':
            case 'tool_call.arguments':
            case 'tool_call.success':
            case 'tool_call.failure': {
                if (!currentAssistantId && currentTurnId) {
                    currentAssistantId = ensureAssistantId(currentTurnId, entry.EventSeq);
                }
                if (!currentAssistantId) break;
                const nextState = {
                    state: entry.EventType === 'tool_call.failure'
                        ? 'failure'
                        : entry.EventType === 'tool_call.success'
                            ? 'success'
                            : 'running',
                    summary: entry.EventType === 'tool_call.failure'
                        ? (payload.reason || t('tool.unknownError'))
                        : entry.EventType === 'tool_call.success'
                            ? t('tool.executionFinished')
                            : '',
                    args: entry.EventType === 'tool_call.arguments' ? (payload.arguments || null) : null,
                    toolName: payload.tool || ''
                };
                const prev = toolStateById.get(currentAssistantId) || { history: [] };
                const previewText = extractToolPreview(nextState.args, nextState.summary, nextState.toolName);
                const displayTool = formatToolDisplayName(nextState.toolName || prev.toolName || 'Tool');
                const nextHistory = Array.isArray(prev.history) ? [...prev.history] : [];
                if (previewText) {
                    const signature = `${displayTool}::${previewText}`;
                    const last = nextHistory[nextHistory.length - 1];
                    if (!last || last.signature !== signature) {
                        nextHistory.push({
                            signature,
                            tool: displayTool,
                            detail: previewText
                        });
                    }
                }
                toolStateById.set(currentAssistantId, {
                    state: nextState.state || prev.state || 'running',
                    summary: nextState.summary || prev.summary || '',
                    args: nextState.args != null ? nextState.args : (prev.args || null),
                    toolName: nextState.toolName || prev.toolName || '',
                    history: nextHistory
                });
                break;
            }
            default:
                break;
        }
    }

    const fragment = document.createDocumentFragment();
    const pendingTurnId = passiveRunningSession && users.length > 0
        ? String(users[users.length - 1]?.turnId || '').trim()
        : '';
    for (const user of users) {
        if (!findTurnMessageElement(user.turnId, 'user')) {
            appendMessage({ role: 'user', content: user.content, turnId: user.turnId }, { parent: fragment, skipScroll: true });
        }
        upsertChatMessageState({ role: 'user', content: user.content, turnId: user.turnId });
        const assistantId = assistantByTurn.get(user.turnId);
        if (!assistantId) continue;
        const waitingForRemoteReply = passiveRunningSession && user.turnId === pendingTurnId;
        const assistantText = assistantTextById.get(assistantId) || '';
        const reasoningText = reasoningTextById.get(assistantId) || '';
        const appliedSkills = appliedSkillsById.get(assistantId) || [];
        const toolState = toolStateById.get(assistantId) || sessionUISnapshot.tool_cards?.[user.turnId] || null;
        if (!waitingForRemoteReply && appliedSkills.length === 0 && !hasAssistantSnapshotContent(assistantText, reasoningText, toolState)) continue;
        if (!document.getElementById(assistantId)) {
            appendMessage({
                role: 'assistant',
                content: '',
                id: assistantId,
                turnId: user.turnId
            }, { parent: fragment, skipScroll: true });
        }
    }

    if (fragment.childNodes.length > 0) {
        chatMessages.appendChild(fragment);
    }

    for (const user of users) {
        const assistantId = assistantByTurn.get(user.turnId);
        if (!assistantId) continue;
        const waitingForRemoteReply = passiveRunningSession && user.turnId === pendingTurnId;
        const assistantText = assistantTextById.get(assistantId) || '';
        const reasoningText = reasoningTextById.get(assistantId) || '';
        const appliedSkills = appliedSkillsById.get(assistantId) || [];
        const toolState = toolStateById.get(assistantId);
        const snapshotToolState = sessionUISnapshot.tool_cards?.[user.turnId] || null;
        const mergedToolState = toolState || snapshotToolState;
        if (waitingForRemoteReply) {
            ensurePassiveSyncPlaceholder(user.turnId, sessionSnapshot?.ID || 'default', AppState.session.eventSeq || 0);
            continue;
        }
        if (appliedSkills.length === 0 && !hasAssistantSnapshotContent(assistantText, reasoningText, mergedToolState)) continue;
        const assistantEl = ensureAssistantMessageElement(assistantId);
        if (!assistantEl) continue;

        if (reasoningStartedAtById.has(assistantId)) {
            setReasoningCardStartedAt(assistantId, reasoningStartedAtById.get(assistantId));
        }
        renderAppliedSkills(assistantId, appliedSkills);
        if (reasoningText && !config.hideThink) {
            AppState.session.replay.reasoningBuffers.set(assistantId, reasoningText);
            showReasoningStatus(assistantId, reasoningText);
            const duration = reasoningDurationById.get(assistantId);
            finalizeReasoningStatus(assistantId, 'done', '', Number.isFinite(duration) ? duration : null);
        }

        if (isMeaningfulToolState(mergedToolState)) {
            ensureToolCard(assistantId, mergedToolState.toolName || 'Tool');
            setToolCardState(assistantId, mergedToolState.state, mergedToolState.summary, mergedToolState.args, mergedToolState.toolName);
            const card = getActiveToolCard(assistantId);
            if (card) {
                card._history = Array.isArray(mergedToolState.history) ? [...mergedToolState.history] : [];
                const historyEl = card.querySelector('.tool-card-history');
                renderToolHistory(card, historyEl, mergedToolState.state);
            }
        }

        const processingDuration = processingDurationById.get(assistantId)
            || reasoningDurationById.get(assistantId)
            || 0;
        if (processingDuration > 0 || reasoningText || isMeaningfulToolState(mergedToolState) || appliedSkills.length > 0) {
            finalizeActivityShell(assistantId, { durationMs: Math.max(0, processingDuration), outcome: 'done', force: true });
        }

        AppState.session.replay.messageBuffers.set(assistantId, assistantText);
        finalizeMessageContent(assistantId, assistantText);
        finalizeAssistantStatusCards(assistantId, 'done');
        setAssistantActionBarReady(assistantId);
        upsertChatMessageState({ role: 'assistant', content: assistantText, turnId: user.turnId });
    }

    if (users.length > 0) {
        AppState.session.replay.currentTurnId = users[users.length - 1].turnId;
        AppState.session.replay.currentAssistantId = assistantByTurn.get(AppState.session.replay.currentTurnId) || '';
    }
    scrollToBottom(true, { immediate: true });
    ensureChatRestoredToLatest();
    requestAnimationFrame(() => {
        reconcileVisibleAssistantActionBars();
        chatMessages?.classList.remove('is-session-hydrating');
    });
}

function buildRestoredStatefulSummary(session) {
    const userText = cleanContentForStatefulSummary(session?.user_message || '');
    const assistantText = cleanContentForStatefulSummary(session?.assistant_message || '');
    if (!userText && !assistantText) return '';

    return [
        'Restored last conversation:',
        userText ? `User: ${userText}` : '',
        assistantText ? `Assistant: ${assistantText}` : ''
    ].filter(Boolean).join('\n');
}

async function restoreLastSession() {
    await syncCurrentChatSessionFromServer();
    if (AppState.session.eventSeq > 0) {
        showToast(t('chat.startup.restoreLoaded'));
        return;
    }

    await ensureLastSessionCacheLoaded();
    if (!AppState.session.lastCache) {
        showToast(t('chat.startup.restoreMissing'), true);
        return;
    }

    await clearChat();
    const turnId = generateTurnId();

    const restoredUser = {
        role: 'user',
        content: AppState.session.lastCache.user_message || '',
        turnId
    };
    const restoredAssistant = {
        role: 'assistant',
        content: AppState.session.lastCache.assistant_message || '',
        turnId
    };

    appendMessage(restoredUser);
    appendMessage(restoredAssistant);
    upsertChatMessageState(restoredUser);
    upsertChatMessageState(restoredAssistant);
    holdAutoScrollAtBottom(1200);
    ensureChatRestoredToLatest();

    if (config.llmMode === 'stateful') {
        AppState.chat.stateful.summary = buildRestoredStatefulSummary(AppState.session.lastCache);
        AppState.chat.stateful.estimatedChars = AppState.chat.stateful.summary.length;
        AppState.chat.stateful.turnCount = 1;
        AppState.chat.stateful.lastInputTokens = estimateTokensFromText(AppState.chat.stateful.summary);
        AppState.chat.stateful.lastOutputTokens = estimateTokensFromText(restoredAssistant.content);
        AppState.chat.stateful.peakInputTokens = Math.max(AppState.chat.stateful.peakInputTokens, AppState.chat.stateful.lastInputTokens);
        updateStatefulBudgetIndicator();
    }

    showToast(t('chat.startup.restoreLoaded'));
}

function adjustChatFontSize(delta) {
    const nextSize = Math.max(12, Math.min(24, (parseInt(config.chatFontSize, 10) || 16) + delta));
    if (nextSize === config.chatFontSize) {
        return;
    }

    config.chatFontSize = nextSize;
    applyChatFontSize();
    persistAppConfigSnapshot();
}

async function syncServerConfig(options = {}) {
    const forceApply = options.forceApply === true;
    const log = options.log === true;
    try {
        const response = await fetch('/api/config', { credentials: 'include' }); // Fetch current server config
        if (response.ok) {
            const serverCfg = await response.json();
            const nextSignature = buildServerConfigSignature(serverCfg);
            const configChanged = forceApply || nextSignature !== AppState.session.lastSyncedConfigSignature;
            if (!configChanged) {
                return false;
            }
            AppState.session.lastSyncedConfigSignature = nextSignature;
            if (log) {
                console.log('[Config] Synced from server:', serverCfg);
            }

            if (serverCfg.llm_endpoint) {
                config.apiEndpoint = serverCfg.llm_endpoint;
                const cfgApi = document.getElementById('cfg-api');
                if (cfgApi) cfgApi.value = config.apiEndpoint;
            }
            if (serverCfg.server_os !== undefined) {
                const omlxOpt = document.getElementById('cfg-llm-mode-omlx');
                if (omlxOpt) {
                    omlxOpt.hidden = serverCfg.server_os !== 'darwin' && (serverCfg.llm_mode || config.llmMode) !== 'omlx';
                }
            }
            if (serverCfg.llm_mode) {
                config.llmMode = serverCfg.llm_mode;
                const cfgMode = document.getElementById('cfg-llm-mode');
                if (cfgMode) {
                    cfgMode.value = config.llmMode;
                }
            }
            config.contextStrategy = normalizeContextStrategyForMode(config.llmMode, serverCfg.context_strategy || config.contextStrategy);
            renderContextStrategyOptions();
            const contextStrategyEl = document.getElementById('cfg-context-strategy');
            if (contextStrategyEl) {
                contextStrategyEl.value = config.contextStrategy;
            }
            updateSettingsVisibility();
            if (serverCfg.secondary_model !== undefined) {
                config.secondaryModel = String(serverCfg.secondary_model || '').trim();
                const el = document.getElementById('cfg-secondary-model');
                if (el) el.value = config.secondaryModel;
            }
            if (serverCfg.embedding_config) {
                const embeddingCfg = serverCfg.embedding_config;
                config.embeddingProvider = embeddingCfg.provider || 'local';
                config.embeddingModelId = embeddingCfg.modelId || 'embeddinggemma-2-440m';
                config.enableEmbeddings = embeddingCfg.enabled === true;
                config.useJevDecisions = embeddingCfg.useJevDecisions === true;
                const enabledEl = document.getElementById('cfg-enable-embeddings');
                if (enabledEl) enabledEl.checked = config.enableEmbeddings;
            }
            if (serverCfg.enable_tools !== undefined) {
                config.enableTools = serverCfg.enable_tools ?? config.enableTools;
                const toolsEl = document.getElementById('cfg-enable-tools');
                if (toolsEl) toolsEl.checked = config.enableTools;
            }
            if (serverCfg.enable_tts !== undefined) {
                config.enableTTS = serverCfg.enable_tts === true;
            }
            if (serverCfg.enable_memory !== undefined) {
                config.enableMemory = serverCfg.enable_memory;
                const memEl = document.getElementById('setting-enable-memory');
                if (memEl) memEl.checked = config.enableMemory;
                const memControls = document.getElementById('memory-controls');
                if (memControls) memControls.style.display = config.enableMemory ? 'block' : 'none';
            }
            updateHeaderModelDisplay();
            renderModelPickerModal();
            if (serverCfg.stateful_turn_limit !== undefined) {
                config.statefulTurnLimit = Math.max(1, Number(serverCfg.stateful_turn_limit) || DEFAULT_STATEFUL_TURN_LIMIT);
                const el = document.getElementById('cfg-stateful-turn-limit');
                if (el) el.value = String(config.statefulTurnLimit);
            }
            if (serverCfg.stateful_char_budget !== undefined) {
                config.statefulCharBudget = Math.max(1000, Number(serverCfg.stateful_char_budget) || DEFAULT_STATEFUL_CHAR_BUDGET);
                const el = document.getElementById('cfg-stateful-char-budget');
                if (el) el.value = String(config.statefulCharBudget);
            }
            if (serverCfg.stateful_token_budget !== undefined) {
                config.statefulTokenBudget = Math.max(1000, Number(serverCfg.stateful_token_budget) || DEFAULT_STATEFUL_TOKEN_BUDGET);
                const el = document.getElementById('cfg-stateful-token-budget');
                if (el) el.value = String(config.statefulTokenBudget);
            }

            // Save to localStorage so next reload uses these
            persistAppConfigSnapshot();
            return true;
        }
    } catch (e) {
        console.warn('Failed to sync server config:', e);
    }
    return false;
}

async function loadVoiceStyles() {
    return ttsController.loadVoiceStyles();
}

function supportsOSTTS() {
    return ttsController.supportsOSTTS();
}

function getCurrentTTSEngine() {
    return ttsController.getCurrentTTSEngine();
}

function getSelectedOSTTSVoice() {
    return ttsController.getSelectedOSTTSVoice();
}

function syncOSTTSVoiceConfigFromSelection() {
    return ttsController.syncOSTTSVoiceConfigFromSelection();
}

function populateOSTTSVoiceList() {
    return ttsController.populateOSTTSVoiceList();
}

function initOSTTSVoiceLoading() {
    return ttsController.initOSTTSVoiceLoading();
}

function updateTTSSettingsVisibility() {
    return ttsController.updateTTSSettingsVisibility();
}


function toggleSwitch(id) {
    const el = document.getElementById(id);
    if (el) {
        el.checked = !el.checked;
        saveConfig(false);
    }
}

function insertPlainTextAtCursor(text) {
    if (!messageInput) return;
    const normalized = String(text || '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
    const start = messageInput.selectionStart ?? messageInput.value.length;
    const end = messageInput.selectionEnd ?? messageInput.value.length;
    messageInput.setRangeText(normalized, start, end, 'end');
    messageInput.dispatchEvent(new Event('input', { bubbles: true }));
}

function initTouchUXInteractions() {
    const TOUCH_INTERACTIVE_SELECTOR = 'button, a[href], [role="button"], .icon-btn, .btn, .nav-btn, .tab-item, .settings-action-btn, .theme-swatch-btn, .modal-close, #giant-mic-btn, .model-picker-main, .composer-tool-btn, .startup-action-btn, .saved-turn-inline-title-btn, .saved-turn-close-btn, .saved-library-search-clear, .speak-btn';

    let activePressedEl = null;
    let releaseTimeoutId = null;

    function clearTouchPressed(el, bounce = true) {
        if (!el) return;
        el.classList.remove('is-touch-pressed');
        if (bounce) {
            el.classList.remove('is-touch-releasing');
            void el.offsetWidth;
            el.classList.add('is-touch-releasing');
            if (releaseTimeoutId) window.clearTimeout(releaseTimeoutId);
            releaseTimeoutId = window.setTimeout(() => {
                el.classList.remove('is-touch-releasing');
                releaseTimeoutId = null;
            }, 340);
        } else {
            el.classList.remove('is-touch-releasing');
        }
    }

    document.addEventListener('pointerdown', (e) => {
        const target = e.target instanceof Element ? e.target.closest(TOUCH_INTERACTIVE_SELECTOR) : null;
        if (!target || target.disabled || target.getAttribute('aria-disabled') === 'true') return;

        if (activePressedEl && activePressedEl !== target) {
            clearTouchPressed(activePressedEl, false);
        }

        activePressedEl = target;
        target.classList.remove('is-touch-releasing');
        target.classList.add('is-touch-pressed');

        if (e.pointerType === 'touch' && window.DKSTHaptics?.isEnabled?.()) {
            window.DKSTHaptics.trigger('nudge');
        }
    }, { passive: true });

    document.addEventListener('pointerup', () => {
        if (activePressedEl) {
            const el = activePressedEl;
            activePressedEl = null;
            clearTouchPressed(el, true);
        }
    }, { passive: true });

    document.addEventListener('pointercancel', () => {
        if (activePressedEl) {
            const el = activePressedEl;
            activePressedEl = null;
            clearTouchPressed(el, false);
        }
    }, { passive: true });

    window.addEventListener('scroll', () => {
        if (activePressedEl) {
            const el = activePressedEl;
            activePressedEl = null;
            clearTouchPressed(el, false);
        }
    }, { passive: true });
}

const composerSkills = new Map();
const skillDisplayNames = new Map();
let pendingSkillCatalog;
let skillCatalogLoaded = false;

function loadSkillCatalog() {
    if (!pendingSkillCatalog) {
        pendingSkillCatalog = fetch('/api/skills', { cache: 'no-store' })
            .then(response => {
                if (!response.ok) throw new Error('Skill catalog request failed');
                return response.json();
            })
            .then(skills => {
                for (const skill of skills) {
                    skillDisplayNames.set(skill.namespace, skill.display_name || skill.name);
                }
                skillCatalogLoaded = true;
                return skills;
            })
            .finally(() => { pendingSkillCatalog = null; });
    }
    return pendingSkillCatalog;
}

function composerRequestText() {
    const invocations = Array.from(composerSkills.keys(), namespace => '$' + namespace);
    const draft = messageInput?.value.trim();
    if (draft) invocations.push(draft);
    return invocations.join(' ');
}

function renderComposerSkills() {
    const container = document.getElementById('composer-skills');
    if (!container) return;
    container.hidden = composerSkills.size === 0;
    container.replaceChildren(...Array.from(composerSkills, ([namespace, title]) => {
        const chip = document.createElement('span');
        chip.className = 'composer-skill-chip';
        const label = document.createElement('span');
        label.textContent = title;
        label.title = title;
        const remove = document.createElement('button');
        remove.type = 'button';
        remove.textContent = '×';
        remove.setAttribute('aria-label', t('skills.remove').replace('{title}', () => title));
        remove.addEventListener('click', () => {
            composerSkills.delete(namespace);
            renderComposerSkills();
            updateInlineComposerActionVisibility();
            focusMessageInput({ preserveChatScroll: true });
        });
        chip.append(label, remove);
        return chip;
    }));
    updateViewportMetrics();
}

function setupSkillPicker() {
    const picker = document.getElementById('skill-picker');
    const options = document.getElementById('skill-options');
    const status = document.getElementById('skill-picker-status');
    const dialog = document.getElementById('skill-dialog');
    const dialogOptions = document.getElementById('skill-dialog-options');
    const dialogStatus = document.getElementById('skill-dialog-status');
    const button = document.getElementById('open-skill-picker');
    if (!picker || !dialog || !button) return () => false;

    let catalog;
    let slashActive = false;
    let slashGeneration = 0;
    let dialogGeneration = 0;
    let matchingSkills = [];
    let selectedIndex = 0;

    function slashQuery() {
        const match = /^\/([\p{L}\p{N}:_-]*)$/u.exec(messageInput.value);
        return match ? match[1].toLowerCase() : null;
    }

    function closeSlash() {
        slashActive = false;
        slashGeneration++;
        picker.hidden = true;
        messageInput.removeAttribute('aria-activedescendant');
        messageInput.setAttribute('aria-autocomplete', 'none');
        document.removeEventListener('pointerdown', dismissOutside);
    }

    function dismissOutside(event) {
        if (event.target !== messageInput && !picker.contains(event.target)) closeSlash();
    }

    function insertSkill(skill, fromSlash) {
        if (fromSlash || slashQuery() !== null) messageInput.value = '';
        composerSkills.set(skill.namespace, skill.display_name || skill.name);
        renderComposerSkills();
        closeSlash();
        if (dialog.open) dialog.close();
        focusMessageInput({ preserveChatScroll: true });
        messageInput.dispatchEvent(new Event('input', { bubbles: true }));
    }

    function renderOptions(container, items, fromSlash) {
        container.replaceChildren(...items.map((skill, index) => {
            const row = document.createElement('button');
            row.type = 'button';
            row.className = 'skill-option';
            const name = document.createElement('strong');
            name.textContent = skill.display_name || skill.name;
            const invocation = document.createElement('code');
            invocation.textContent = '$' + skill.namespace;
            const description = document.createElement('span');
            description.textContent = skill.description;
            row.append(name, invocation, description);
            if (fromSlash) {
                row.id = 'skill-option-' + index;
                row.setAttribute('role', 'option');
                row.tabIndex = -1;
                row.addEventListener('pointerdown', event => event.preventDefault());
            }
            row.addEventListener('click', () => insertSkill(skill, fromSlash));
            return row;
        }));
    }

    function highlight(scroll = false) {
        [...options.children].forEach((row, index) => {
            row.setAttribute('aria-selected', String(index === selectedIndex));
        });
        const active = options.children[selectedIndex];
        if (active) {
            messageInput.setAttribute('aria-activedescendant', active.id);
            if (scroll) active.scrollIntoView({ block: 'nearest' });
        } else {
            messageInput.removeAttribute('aria-activedescendant');
        }
    }

    function renderSlash() {
        const query = slashQuery();
        if (!slashActive || query === null) return;
        matchingSkills = catalog.filter(skill =>
            [skill.namespace, skill.display_name, skill.description].some(value => value?.toLowerCase().includes(query)));
        selectedIndex = 0;
        status.textContent = matchingSkills.length ? '' : t('skills.empty');
        renderOptions(options, matchingSkills, true);
        highlight();
    }

    messageInput.addEventListener('input', () => {
        if (slashQuery() === null) {
            closeSlash();
            return;
        }
        if (slashActive) {
            if (catalog) renderSlash();
            return;
        }
        slashActive = true;
        const generation = ++slashGeneration;
        catalog = null;
        matchingSkills = [];
        options.replaceChildren();
        status.textContent = t('skills.loading');
        options.setAttribute('aria-label', t('skills.menu'));
        messageInput.setAttribute('aria-autocomplete', 'list');
        picker.hidden = false;
        document.addEventListener('pointerdown', dismissOutside);
        loadSkillCatalog().then(items => {
            if (generation !== slashGeneration) return;
            catalog = items;
            renderSlash();
        }).catch(() => {
            if (generation === slashGeneration) status.textContent = t('skills.failed');
        });
    });
    messageInput.addEventListener('blur', closeSlash);

    button.addEventListener('click', () => {
        closeSlash();
        const generation = ++dialogGeneration;
        document.getElementById('skill-dialog-title').textContent = t('skills.menu');
        document.getElementById('close-skill-dialog').setAttribute('aria-label', t('skills.close'));
        dialogOptions.replaceChildren();
        dialogStatus.textContent = t('skills.loading');
        dialog.showModal();
        loadSkillCatalog().then(items => {
            if (generation !== dialogGeneration || !dialog.open) return;
            dialogStatus.textContent = items.length ? '' : t('skills.empty');
            renderOptions(dialogOptions, items, false);
        }).catch(() => {
            if (generation === dialogGeneration && dialog.open) dialogStatus.textContent = t('skills.failed');
        });
    });
    button.setAttribute('aria-label', t('skills.menu'));
    button.title = t('skills.menu');

    return event => {
        if (!slashActive || event.isComposing) return false;
        if (event.key === 'Escape') {
            closeSlash();
        } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            if (!matchingSkills.length) return false;
            const direction = event.key === 'ArrowDown' ? 1 : -1;
            selectedIndex = (selectedIndex + direction + matchingSkills.length) % matchingSkills.length;
            highlight(true);
        } else if (event.key === 'Enter' && !event.shiftKey) {
            if (matchingSkills[selectedIndex]) insertSkill(matchingSkills[selectedIndex], true);
        } else {
            return false;
        }
        event.preventDefault();
        return true;
    };
}

function setupEventListeners() {
    initTouchUXInteractions();
    document.getElementById('save-cfg-btn').addEventListener('click', saveConfig);

    if (inputContainer) {
        inputContainer.addEventListener('pointerdown', (e) => {
            if (e.pointerType === 'touch') return;
            if (e.target.closest('.input-actions')) return;
            if (document.activeElement === messageInput) return;
            focusMessageInput({ preserveChatScroll: true });
        });

        inputContainer.addEventListener('click', (e) => {
            if (e.target === messageInput) return;
            if (e.target.closest('.input-actions')) return;
            if (document.activeElement === messageInput) return;

            focusMessageInput({ preserveChatScroll: true });
        });

        inputContainer.addEventListener('touchend', (e) => {
            if (e.target instanceof Element && e.target.closest('.input-actions')) return;
            if (e.target === messageInput) return;
            maintainInputFocusAfterTouch();
        }, { passive: true });
    }

    messageInput.addEventListener('touchstart', () => {
        savedLibraryController.resetSwipeState();
        AppState.ui.scroll.pendingInputFocusTop = chatMessages?.scrollTop ?? null;
        AppState.ui.scroll.pendingFirstInputRepairTop = AppState.ui.scroll.pendingInputFocusTop;
    }, { passive: true });

    messageInput.addEventListener('pointerdown', () => {
        AppState.ui.scroll.pendingInputFocusTop = chatMessages?.scrollTop ?? null;
        AppState.ui.scroll.pendingFirstInputRepairTop = AppState.ui.scroll.pendingInputFocusTop;
    }, { passive: true });

    messageInput.addEventListener('focus', () => {
        document.body.classList.add('keyboard-open');
        if (AppState.ui.scroll.pendingInputFocusTop != null) {
            scheduleInputScrollRepair(AppState.ui.scroll.pendingInputFocusTop);
            AppState.ui.scroll.pendingInputFocusTop = null;
        }
        updateViewportMetrics();
    });

    messageInput.addEventListener('blur', () => {
        AppState.ui.scroll.pendingInputFocusTop = null;
        AppState.ui.scroll.pendingFirstInputRepairTop = null;
        window.setTimeout(() => {
            updateViewportMetrics();
        }, 120);
    });

    const handleSkillPickerKey = setupSkillPicker();
    messageInput.addEventListener('keydown', (e) => {
        if (handleSkillPickerKey(e)) return;
        if (e.key === 'Enter' && !e.shiftKey) {
            // Fix Korean IME duplicate submission / residual character issue
            if (e.isComposing) return;
            e.preventDefault();

            unlockAudioContext(); // Unlock audio on user interaction
            sendMessage();
        }
        autoResizeInput();
    });

    messageInput.addEventListener('input', () => {
        if (AppState.ui.scroll.pendingFirstInputRepairTop != null) {
            scheduleInputScrollRepair(AppState.ui.scroll.pendingFirstInputRepairTop, [0, 90, 220]);
            AppState.ui.scroll.pendingFirstInputRepairTop = null;
        }
        autoResizeInput();
        updateInlineComposerActionVisibility();
    });

    // Paste Handle (images + files + plain text)
    messageInput.addEventListener('paste', (e) => {
        const clipboard = e.clipboardData || e.originalEvent?.clipboardData;
        if (!clipboard) return;
        const pastedFiles = [];
        if (clipboard.files && clipboard.files.length > 0) {
            for (const f of clipboard.files) pastedFiles.push(f);
        } else if (clipboard.items) {
            for (const item of clipboard.items) {
                if (item.kind === 'file') {
                    const f = item.getAsFile();
                    if (f) pastedFiles.push(f);
                }
            }
        }
        if (pastedFiles.length > 0) {
            e.preventDefault();
            attachFiles(pastedFiles);
            return;
        }

        const plainText = clipboard.getData('text/plain');
        if (typeof plainText === 'string') {
            e.preventDefault();
            insertPlainTextAtCursor(plainText);
        }
    });

    // Drag-and-drop file upload across the chat window
    let fileDragDepth = 0;
    const dropOverlay = document.getElementById('file-drop-overlay');
    const hasDraggedFiles = (e) => {
        const types = e.dataTransfer?.types;
        if (!types) return false;
        return Array.from(types).includes('Files');
    };
    const setDropOverlayVisible = (visible) => {
        if (!dropOverlay) return;
        dropOverlay.hidden = !visible;
        dropOverlay.setAttribute('aria-hidden', visible ? 'false' : 'true');
    };
    document.addEventListener('dragenter', (e) => {
        if (!hasDraggedFiles(e)) return;
        e.preventDefault();
        fileDragDepth += 1;
        setDropOverlayVisible(true);
    });
    document.addEventListener('dragover', (e) => {
        if (!hasDraggedFiles(e)) return;
        e.preventDefault();
        if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
    });
    document.addEventListener('dragleave', (e) => {
        if (fileDragDepth <= 0) return;
        fileDragDepth = Math.max(0, fileDragDepth - 1);
        if (fileDragDepth === 0) setDropOverlayVisible(false);
    });
    document.addEventListener('drop', (e) => {
        if (!hasDraggedFiles(e)) return;
        e.preventDefault();
        fileDragDepth = 0;
        setDropOverlayVisible(false);
        if (e.dataTransfer?.files?.length) {
            attachFiles(e.dataTransfer.files);
        }
    });

    // TTS Settings listeners
    document.getElementById('cfg-tts-speed').addEventListener('input', (e) => {
        document.getElementById('speed-val').textContent = e.target.value;
    });
    document.getElementById('cfg-tts-steps').addEventListener('input', (e) => {
        document.getElementById('steps-val').textContent = e.target.value;
    });
    document.getElementById('cfg-tts-threads').addEventListener('input', (e) => {
        document.getElementById('threads-val').textContent = e.target.value;
    });

    // Stop handling
    sendBtn.addEventListener('click', () => {
        if (isComposerStopActionActive()) {
            stopGeneration();
        } else {
            unlockAudioContext(); // Unlock audio on user interaction
            sendMessage();
        }
    });

    // Enter key handling (prevent duplicate listener if one exists in HTML? No, setupEventListeners covers it)
    // Note: The previous listener on sendBtn was not shown in viewed lines but likely exists or was default form submission? 
    // Ah, line 301 calls sendMessage(). I need to make sure the Button Click also calls sendMessage OR stopGeneration.
    // I will Assume there isn't one and add it.
}

function autoResizeInput() {
    messageInput.style.height = 'auto';
    messageInput.style.height = Math.min(messageInput.scrollHeight, 150) + 'px';
    messageInput.style.overflowY = messageInput.scrollHeight > 150 ? 'auto' : 'hidden';
    updateComposerLayoutMetrics();
}

const MAX_ATTACHED_FILES = 5;
const MAX_CLIENT_TEXT_FILE_BYTES = 5 * 1024 * 1024;
const MAX_EXTRACT_FILE_BYTES = 20 * 1024 * 1024;
const TEXT_FILE_EXTENSIONS = new Set([
    'txt', 'md', 'markdown', 'csv', 'tsv', 'json', 'jsonl', 'yaml', 'yml', 'toml',
    'xml', 'html', 'htm', 'css', 'scss', 'less', 'js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx',
    'py', 'go', 'rs', 'java', 'kt', 'kts', 'swift', 'c', 'h', 'cpp', 'cc', 'hpp', 'cs',
    'rb', 'php', 'sh', 'bash', 'zsh', 'fish', 'ps1', 'bat', 'cmd', 'sql', 'graphql',
    'log', 'ini', 'conf', 'cfg', 'env', 'properties', 'dockerfile', 'makefile', 'gitignore',
    'vue', 'svelte', 'astro', 'r', 'lua', 'pl', 'dart', 'scala', 'ex', 'exs', 'clj', 'zig'
]);

function formatAttachmentSize(bytes) {
    const n = Number(bytes || 0);
    if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
    if (n >= 1024) return `${Math.max(1, Math.round(n / 1024))} KB`;
    return `${n} B`;
}

function getFileExtension(name) {
    const base = String(name || '').trim().toLowerCase();
    const dot = base.lastIndexOf('.');
    return dot >= 0 ? base.slice(dot + 1) : base;
}

function isSupportedTextFile(file) {
    if (!file) return false;
    if (file.type && (file.type.startsWith('text/') || file.type === 'application/json' || file.type === 'application/xml' || file.type === 'application/javascript')) {
        return true;
    }
    return TEXT_FILE_EXTENSIONS.has(getFileExtension(file.name));
}

function renderPendingAttachments() {
    const imageCard = document.getElementById('image-preview-card');
    const filesList = document.getElementById('file-attachments-list');
    const hasImage = !!AppState.input.pendingImage;
    const files = AppState.input.pendingFiles || [];

    if (imageCard) {
        imageCard.style.display = hasImage ? 'inline-block' : 'none';
    }
    if (filesList) {
        filesList.innerHTML = files.map((item) => {
            const sub = item.loading
                ? t('attach.extracting')
                : [formatAttachmentSize(item.size), item.pages ? `${item.pages}p` : '', item.truncated ? 'truncated' : ''].filter(Boolean).join(' · ');
            return `
                <div class="file-attachment-chip${item.loading ? ' loading' : ''}" data-file-id="${escapeAttr(item.id)}">
                    <span class="material-icons-round">${item.loading ? 'hourglass_top' : 'description'}</span>
                    <div class="file-attachment-chip__meta">
                        <span class="file-attachment-chip__name" title="${escapeAttr(item.name)}">${escapeHtml(item.name)}</span>
                        <span class="file-attachment-chip__sub">${escapeHtml(sub)}</span>
                    </div>
                    <button type="button" class="file-attachment-chip__remove" onclick="removeAttachedFile('${escapeAttr(item.id)}')" aria-label="Remove">
                        <span class="material-icons-round">close</span>
                    </button>
                </div>
            `;
        }).join('');
    }
    if (previewContainer) {
        previewContainer.style.display = (hasImage || files.length > 0) ? 'flex' : 'none';
    }
    updateInlineComposerActionVisibility();
    updateComposerLayoutMetrics();
}

async function attachFiles(fileList) {
    const files = Array.from(fileList || []);
    if (!files.length) return;

    for (const file of files) {
        if (!file) continue;
        if (file.type && file.type.startsWith('image/')) {
            const reader = new FileReader();
            reader.onload = function (e) {
                AppState.input.pendingImage = e.target.result;
                if (imagePreviewVal) imagePreviewVal.src = AppState.input.pendingImage;
                renderPendingAttachments();
            };
            reader.readAsDataURL(file);
            continue;
        }

        if (AppState.input.pendingFiles.length >= MAX_ATTACHED_FILES) {
            alert(t('attach.maxFiles'));
            break;
        }

        const ext = getFileExtension(file.name);
        if (ext === 'pdf' || ext === 'docx') {
            if (file.size > MAX_EXTRACT_FILE_BYTES) {
                alert(`${file.name}: ${t('attach.extractFailed')} (max 20MB)`);
                continue;
            }
            const id = `file-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
            const entry = { id, name: file.name, size: file.size, kind: ext, text: '', pages: 0, truncated: false, loading: true };
            AppState.input.pendingFiles.push(entry);
            renderPendingAttachments();
            try {
                const formData = new FormData();
                formData.append('file', file, file.name);
                const resp = await fetch('/api/files/extract', { method: 'POST', credentials: 'same-origin', body: formData });
                if (!resp.ok) throw new Error((await resp.text()) || `HTTP ${resp.status}`);
                const extracted = await resp.json();
                entry.text = String(extracted.text || '');
                entry.pages = Number(extracted.pages || 0);
                entry.truncated = !!extracted.truncated;
                entry.loading = false;
                if (!entry.text) {
                    AppState.input.pendingFiles = AppState.input.pendingFiles.filter((f) => f.id !== id);
                    alert(`${file.name}: ${t('attach.extractFailed')} (empty text)`);
                }
            } catch (err) {
                AppState.input.pendingFiles = AppState.input.pendingFiles.filter((f) => f.id !== id);
                alert(`${file.name}: ${t('attach.extractFailed')} (${err?.message || err})`);
            }
            renderPendingAttachments();
            continue;
        }

        if (isSupportedTextFile(file)) {
            if (file.size > MAX_CLIENT_TEXT_FILE_BYTES) {
                alert(`${file.name}: ${t('attach.extractFailed')} (max 5MB)`);
                continue;
            }
            const id = `file-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
            try {
                let text = await file.text();
                let truncated = false;
                if (text.length > 120000) {
                    text = text.slice(0, 120000);
                    truncated = true;
                }
                AppState.input.pendingFiles.push({
                    id,
                    name: file.name,
                    size: file.size,
                    kind: 'text',
                    text,
                    pages: 0,
                    truncated,
                    loading: false
                });
                renderPendingAttachments();
            } catch (err) {
                alert(`${file.name}: ${t('attach.extractFailed')} (${err?.message || err})`);
            }
            continue;
        }

        alert(`${file.name}: ${t('attach.unsupported')}`);
    }
}

function removeAttachedFile(id) {
    AppState.input.pendingFiles = AppState.input.pendingFiles.filter((f) => f.id !== id);
    renderPendingAttachments();
}

function clearAttachedFiles() {
    AppState.input.pendingFiles = [];
    renderPendingAttachments();
}

function buildPromptWithFileAttachments(text, files) {
    const readyFiles = (files || []).filter((f) => !f.loading && f.text);
    if (readyFiles.length === 0) return text;
    const blocks = readyFiles.map((f) => {
        const ext = getFileExtension(f.name);
        const fenceLang = (f.kind === 'text' && TEXT_FILE_EXTENSIONS.has(ext)) ? ext : '';
        const meta = [formatAttachmentSize(f.size), f.pages ? `${f.pages} pages` : '', f.truncated ? 'truncated' : ''].filter(Boolean).join(', ');
        return `[Attached File: ${f.name} (${meta})]\n\`\`\`${fenceLang}\n${f.text}\n\`\`\``;
    });
    const prefix = blocks.join('\n\n');
    return text ? `${prefix}\n\n${text}` : prefix;
}

function handleImageUpload(input) {
    if (input.files && input.files.length > 0) {
        attachFiles(input.files);
        input.value = '';
    }
}

function triggerImagePicker() {
    triggerHaptic('success');
    document.getElementById('image-upload')?.click();
}

function removeImage() {
    AppState.input.pendingImage = null;
    const uploadEl = document.getElementById('image-upload');
    if (uploadEl) uploadEl.value = '';
    renderPendingAttachments();
}

function resetChatViewState({ preserveAudio = false } = {}) {
    if (!preserveAudio) {
        stopAllAudio();
    }
    AppState.chat.stateful.summary = '';
    AppState.chat.stateful.lastResponseId = null;
    AppState.chat.stateful.turnCount = 0;
    AppState.chat.stateful.estimatedChars = 0;
    AppState.chat.stateful.resetCount = 0;
    AppState.chat.stateful.lastInputTokens = 0;
    AppState.chat.stateful.lastOutputTokens = 0;
    AppState.chat.stateful.peakInputTokens = 0;
    AppState.chat.messages = [];
    AppState.ui.scroll.pendingToBottom = false;
    chatMessages.innerHTML = '';
    updateScrollToBottomButton();
    resetServerChatReplayState();
    AppState.session.currentCache = null;
    stopChatSessionPolling();
    AppState.chat.activeLocalTurnId = '';
    AppState.chat.activeLocalAssistantId = '';
    AppState.chat.locallyRenderedTurnIds = new Set();
    AppState.chat.isGenerating = false;
    AppState.chat.abortController = null;
    broadcastLLMActivityState(false, 'finished');
    hideProgressDock();
    updateSendButtonState();
    updateStatefulBudgetIndicator();
}

function renderSessionRestoreSkeleton(cardCount = 5) {
    if (!chatRestoreOverlay) return;
    const total = Math.max(3, Math.min(8, Number(cardCount) || 5));
    const cards = Array.from({ length: total }, (_, index) => {
        const widthClass = index % 3 === 0 ? 'is-wide' : index % 3 === 1 ? 'is-medium' : 'is-short';
        return `
            <div class="session-restore-card">
                <div class="session-restore-line is-title ${widthClass}"></div>
                <div class="session-restore-line is-body is-wide"></div>
                <div class="session-restore-line is-body is-medium"></div>
            </div>`;
    }).join('');

    chatRestoreOverlay.hidden = false;
    chatRestoreOverlay.innerHTML = `
        <div class="session-restore-skeleton">
            <div class="session-restore-heading">${escapeHtml(t('restore.skeletonTitle'))}</div>
            <div class="session-restore-subheading">${escapeHtml(t('restore.skeletonBody'))}</div>
            <div class="session-restore-list">${cards}</div>
        </div>`;
}

function beginChatSessionRestore(totalCount = 0) {
    AppState.session.isRestoring = true;
    resetChatViewState();
    chatMessages?.classList.add('is-session-hydrating');
    renderSessionRestoreSkeleton(totalCount);
    renderProgressDock(t('progress.restoringHistory'), 0, 'prompt-processing', false);
    updateScrollToBottomButton();
    updateMessageInputPlaceholder();
}

function updateChatSessionRestoreProgress(loadedCount, totalCount) {
    if (!AppState.session.isRestoring) return;
    const total = Math.max(1, Number(totalCount) || 1);
    const loaded = Math.max(0, Math.min(total, Number(loadedCount) || 0));
    renderProgressDock(t('progress.restoringHistory'), (loaded / total) * 100, 'prompt-processing', false);
    updateMessageInputPlaceholder();
}

function finishChatSessionRestore() {
    AppState.session.isRestoring = false;
    hideProgressDock();
    requestAnimationFrame(() => {
        if (chatRestoreOverlay) {
            chatRestoreOverlay.innerHTML = '';
            chatRestoreOverlay.hidden = true;
        }
        chatMessages?.classList.remove('is-session-hydrating');
        scrollToBottom(true, { immediate: true });
        requestAnimationFrame(() => {
            scrollToBottom(true, { immediate: true });
        });
        ensureChatRestoredToLatest();
    });
    updateMessageInputPlaceholder();
}

async function clearChat() {
    triggerHaptic('buzz');
    // Stop any TTS playback and generation
    stopAllAudio();

    if (AppState.chat.isGenerating) {
        await stopGeneration();
    }

    AppState.chat.stateful.pendingResetReason = 'manual_clear_chat';

    let clearMeta = null;
    try {
        const response = await fetch('/api/chat-session/clear', {
            method: 'POST',
            credentials: 'include'
        });
        if (response.ok) {
            clearMeta = await response.json().catch(() => null);
        }
    } catch (e) {
        console.warn('Failed to clear current chat session on server:', e);
    }

    AppState.session.lastCache = null;
    AppState.session.lastFetchPromise = null;
    resetChatViewState();
    if (clearMeta?.cleared_at) {
        AppState.session.clearedAt = String(clearMeta.cleared_at);
    }
    if (Number(clearMeta?.event_seq || 0) > 0) {
        AppState.session.eventSeq = Number(clearMeta.event_seq);
    }
}

function clearContext() {
    AppState.chat.stateful.lastResponseId = null;
    AppState.chat.stateful.turnCount = 0;
    AppState.chat.stateful.estimatedChars = AppState.chat.stateful.summary.length;
    AppState.chat.stateful.pendingResetReason = 'manual_context_reset';
    AppState.chat.stateful.lastInputTokens = 0;
    AppState.chat.stateful.lastOutputTokens = 0;
    showAlert(t('setting.memory.reset.success') + ' (Context/Session ID Cleared)');
    console.log('[Context] Manual context reset trigger.');
    updateStatefulBudgetIndicator();
}

function getBaseSystemPrompt() {
    return (config.systemPrompt || 'You are a helpful AI assistant.').trim() || 'You are a helpful AI assistant.';
}

function buildClientStatefulPrompt() {
    let prompt = getBaseSystemPrompt();
    if (usesStatefulConversationContext() && AppState.chat.stateful.summary) {
        prompt += `\n\n### Conversation Summary ###\n${AppState.chat.stateful.summary}\n\nUse this summary as compressed context from earlier turns.`;
    }
    return prompt;
}

function cleanContentForStatefulSummary(text) {
    if (!text) return '';
    return String(text)
        .replace(/<think>[\s\S]*?<\/think>/g, '')
        .replace(/\s+/g, ' ')
        .trim();
}

function summarizeMessagesForStatefulReset() {
    const recent = AppState.chat.messages.slice(-12);
    const lines = recent.map((m, idx) => {
        const label = m.role === 'assistant' ? 'Assistant' : 'User';
        let content = cleanContentForStatefulSummary(m.content || '');
        if (content.length > 320) {
            content = content.slice(0, 320) + '...';
        }
        if (m.image) {
            content = `[Image Attached] ${content}`.trim();
        }
        return `${idx + 1}. ${label}: ${content}`;
    }).filter(Boolean);

    let summary = lines.join('\n');
    if (AppState.chat.stateful.summary) {
        summary = `Previous summary:\n${AppState.chat.stateful.summary}\n\nRecent turns:\n${summary}`;
    }

    const maxLen = 1800;
    if (summary.length > maxLen) {
        summary = summary.slice(summary.length - maxLen);
    }
    return summary.trim();
}

function estimateTokensFromText(text) {
    if (!text) return 0;
    return Math.ceil(String(text).trim().length / 3.5);
}

function getStatefulRiskMetrics(nextUserText = '') {
    const limitTurns = parseInt(config.statefulTurnLimit, 10) || DEFAULT_STATEFUL_TURN_LIMIT;
    const charBudget = parseInt(config.statefulCharBudget, 10) || DEFAULT_STATEFUL_CHAR_BUDGET;
    const tokenBudget = parseInt(config.statefulTokenBudget, 10) || DEFAULT_STATEFUL_TOKEN_BUDGET;
    const projectedChars = AppState.chat.stateful.estimatedChars + (nextUserText ? nextUserText.length : 0);
    const projectedTokens = AppState.chat.stateful.lastInputTokens + estimateTokensFromText(nextUserText);
    const turnFactor = Math.min(1, AppState.chat.stateful.turnCount / Math.max(limitTurns, 1));
    const charFactor = Math.min(1, projectedChars / Math.max(charBudget, 1));
    const tokenFactor = Math.min(1, projectedTokens / Math.max(tokenBudget, 1));
    const score = Math.round((turnFactor * 20 + charFactor * 15 + tokenFactor * 65) * 100) / 100;

    let level = 'low';
    if (score >= 0.9) level = 'critical';
    else if (score >= 0.7) level = 'high';
    else if (score >= 0.45) level = 'medium';

    return {
        score,
        level,
        projectedChars,
        projectedTokens,
        turnLimit: limitTurns,
        charBudget,
        tokenBudget
    };
}

function updateStatefulBudgetIndicator(nextUserText = '') {
    if (!statefulBudgetIndicator) {
        return;
    }

    const shouldShow = usesStatefulConversationContext();
    if (!shouldShow) {
        statefulBudgetIndicator.hidden = true;
        return;
    }

    const risk = getStatefulRiskMetrics(nextUserText);
    const charBudget = Math.max(risk.charBudget || 0, 1);
    const fillRatio = Math.max(0, Math.min(1, risk.projectedChars / charBudget));
    const coreOpacity = Math.max(0, Math.min(1, (fillRatio - 0.55) / 0.45));

    let ringColor = 'rgba(113, 153, 133, 0.92)';
    if (fillRatio >= 0.9) {
        ringColor = 'rgba(248, 81, 73, 0.96)';
    } else if (fillRatio >= 0.72) {
        ringColor = 'rgba(210, 153, 34, 0.96)';
    } else if (fillRatio >= 0.45) {
        ringColor = 'rgba(88, 166, 255, 0.94)';
    }

    statefulBudgetIndicator.hidden = false;
    statefulBudgetIndicator.style.setProperty('--stateful-budget-progress', `${Math.round(fillRatio * 360)}deg`);
    statefulBudgetIndicator.style.setProperty('--stateful-budget-color', ringColor);
    statefulBudgetIndicator.style.setProperty('--stateful-budget-core-opacity', coreOpacity.toFixed(3));
}

function shouldResetStatefulContext(nextUserText = '') {
    if (!usesStatefulConversationContext()) {
        return { shouldReset: false, reasons: [], risk: getStatefulRiskMetrics(nextUserText) };
    }
    const risk = getStatefulRiskMetrics(nextUserText);
    const reasons = [];
    if (AppState.chat.stateful.turnCount >= risk.turnLimit) {
        reasons.push(`turns ${AppState.chat.stateful.turnCount}/${risk.turnLimit}`);
    }
    if (risk.projectedChars >= risk.charBudget) {
        reasons.push(`chars ${risk.projectedChars}/${risk.charBudget}`);
    }
    if (risk.projectedTokens >= risk.tokenBudget) {
        reasons.push(`projected tokens ${risk.projectedTokens}/${risk.tokenBudget}`);
    }
    if (AppState.chat.stateful.lastInputTokens >= risk.tokenBudget) {
        reasons.push(`input tokens ${AppState.chat.stateful.lastInputTokens}/${risk.tokenBudget}`);
    }
    return {
        shouldReset: reasons.length > 0,
        reasons,
        risk
    };
}

function clampNumber(value, min, max) {
    return Math.min(max, Math.max(min, value));
}

function normalizeReasoningValue(value) {
    const normalized = String(value || '').trim().toLowerCase();
    return [...DEFAULT_REASONING_OPTIONS, ...STANDARD_REASONING_OPTIONS].includes(normalized) ? normalized : '';
}

function normalizeStandardReasoningEffort(value) {
    const normalized = normalizeReasoningValue(value);
    if (normalized === 'off') return 'none';
    if (normalized === 'on') return 'high';
    return STANDARD_REASONING_OPTIONS.includes(normalized) ? normalized : '';
}

function updateHeaderModelDisplay() {
    return modelController.updateHeaderModelDisplay();
}

function closeModelPickerModal() {
    return modelController.closeModelPickerModal();
}

function renderModelPickerModal() {
    return modelController.renderModelPickerModal();
}

function openModelPickerModal(event) {
    return modelController.openModelPickerModal(event);
}

function selectHeaderModel(modelId) {
    return modelController.selectHeaderModel(modelId);
}

function unloadHeaderModel(event, instanceId) {
    return modelController.unloadHeaderModel(event, instanceId);
}

function persistAppConfigSnapshot() {
    localStorage.setItem('appConfig', JSON.stringify(config));
}

function persistClientConfig() {
    persistAppConfigSnapshot();
}

function updateComposerLayoutMetrics() {
    const root = document.documentElement;
    if (!root) return;

    const inputAreaHeight = inputArea ? Math.ceil(inputArea.getBoundingClientRect().height) : 0;
    root.style.setProperty('--input-area-height', `${Math.max(88, inputAreaHeight)}px`);
    root.style.setProperty('--reasoning-control-height', '0px');
}

function renderReasoningControl() {
    return modelController.renderReasoningControl();
}

function updateReasoningControlVisibility() {
    if (!reasoningControlBar) return;

    const scrollButtonVisible = !!scrollToBottomBtn?.classList.contains('is-visible');
    const shouldReveal = !reasoningControlBar.hidden && !scrollButtonVisible && !AppState.chat.isGenerating;

    reasoningControlBar.classList.toggle('is-visible', shouldReveal);
    reasoningControlBar.classList.toggle('is-suppressed', !shouldReveal);
    reasoningControlBar.setAttribute('aria-hidden', shouldReveal ? 'false' : 'true');
}

function getEffectiveReasoningSelection() {
    return modelController.getEffectiveReasoningSelection();
}

function getConfiguredTemperature() {
    config.temperature = normalizeTemperatureValue(config.temperature, null);
    return config.temperature;
}

function buildRepeatRecoveryOverrides() {
    const baseTemperature = getConfiguredTemperature();
    const overrides = {
        repeatPenalty: LM_STUDIO_REPEAT_RECOVERY_PENALTY
    };
    if (baseTemperature !== null) {
        overrides.temperature = clampNumber(baseTemperature + LM_STUDIO_REPEAT_RECOVERY_TEMPERATURE_DELTA, 0, 1);
    }
    return overrides;
}

function compactRecoveryText(value, limit = 1800) {
    const text = String(value || '').replace(/\s+/g, ' ').trim();
    if (text.length <= limit) return text;
    return `${text.slice(0, Math.floor(limit * 0.35))}\n...\n${text.slice(-Math.floor(limit * 0.65))}`;
}

function buildFinalAnswerRecoveryPrompt(originalText, recoveryHistory = []) {
    const attempts = Array.isArray(recoveryHistory) ? recoveryHistory : [];
    const sections = [
        String(originalText || '').trim(),
        '',
        'Previous generation attempts did not produce a visible final answer. Use the notes below only as recovery context, then answer the original user request directly in the final response. Do not continue tool use or hidden reasoning unless it is strictly necessary.'
    ];

    attempts.forEach((entry, index) => {
        const context = entry?.context || {};
        sections.push('', `Recovery context from failed attempt ${index + 1}:`);
        if (context.partialAnswer) {
            sections.push(`Partial answer: ${compactRecoveryText(context.partialAnswer, 1200)}`);
        }
        if (context.reasoning) {
            sections.push(`Interrupted reasoning: ${compactRecoveryText(context.reasoning, 2000)}`);
        }
        if (Array.isArray(context.toolEvents) && context.toolEvents.length > 0) {
            const summarizedTools = context.toolEvents.slice(-8).map((toolEvent) => ({
                type: toolEvent.type || '',
                tool: toolEvent.tool || '',
                arguments: toolEvent.arguments || null,
                reason: toolEvent.reason || ''
            }));
            sections.push(`Tool activity: ${compactRecoveryText(JSON.stringify(summarizedTools), 1400)}`);
        }
        if (context.completion?.tool) {
            sections.push(`Last tool summary: ${compactRecoveryText(JSON.stringify(context.completion.tool), 1000)}`);
        }
    });

    sections.push('', 'Now provide the final answer to the original request.');
    return sections.filter((part) => part !== null && part !== undefined).join('\n');
}

function isRecoverableEmptyFinalAnswerError(error) {
    return ['NO_FINAL_ANSWER', 'STREAM_INCOMPLETE', 'STREAM_PARSE_ERROR'].includes(String(error?.code || ''));
}

function buildChatPayload({ text, currentImage, temperatureOverride = null, repeatPenaltyOverride = null } = {}) {
    const systemMsg = { role: 'system', content: getBaseSystemPrompt() };
    const configuredTemperature = getConfiguredTemperature();
    const reasoningSelection = getEffectiveReasoningSelection();
    const hasTemperatureOverride = temperatureOverride !== null
        && temperatureOverride !== undefined
        && Number.isFinite(Number(temperatureOverride));
    const resolvedTemperature = hasTemperatureOverride
        ? Number(temperatureOverride)
        : configuredTemperature;
    let payload = {};
    const contextStrategy = getNormalizedContextStrategy();

    if (config.llmMode === 'stateful') {
        let inputData = text;
        if (currentImage) {
            inputData = [];
            if (text) {
                inputData.push({ type: 'text', content: text });
            }
            inputData.push({ type: 'image', data_url: currentImage });
        }

        payload = {
            model: config.model,
            input: inputData,
            // The client sends only the user's base prompt and local summary.
            // Runtime tool/memory instructions are injected on the server.
            system_prompt: buildClientStatefulPrompt(),
            stream: true
        };
        if (resolvedTemperature !== null) {
            payload.temperature = resolvedTemperature;
        }

        if (repeatPenaltyOverride !== null
            && repeatPenaltyOverride !== undefined
            && Number.isFinite(Number(repeatPenaltyOverride))
            && Number(repeatPenaltyOverride) > 0) {
            payload.repeat_penalty = Number(repeatPenaltyOverride);
        }

        if (contextStrategy !== 'stateful') {
            payload.store = false;
        }

        if (contextStrategy === 'stateful' && /^resp_.+/.test(String(AppState.chat.stateful.lastResponseId || '').trim())) {
            payload.previous_response_id = String(AppState.chat.stateful.lastResponseId).trim();
        }
        if (reasoningSelection) {
            payload.reasoning = reasoningSelection;
        }
        return payload;
    }

    const messageSource = contextStrategy === 'history'
        ? AppState.chat.messages.slice(-((parseInt(config.historyCount, 10) || 10) * 2))
        : contextStrategy === 'retrieval'
            ? selectRetrievalConversationContext(AppState.chat.messages)
            : AppState.chat.messages.slice(-1);

    const payloadHistory = messageSource.map(m => {
        const effectiveMsgContent = m.llmContent || m.content || '';
        if (m.image) {
            const visionContent = [];
            if (effectiveMsgContent) {
                visionContent.push({ type: 'text', text: effectiveMsgContent });
            }
            visionContent.push({ type: 'image_url', image_url: { url: m.image } });
            return {
                role: m.role,
                content: visionContent
            };
        }

        let content = effectiveMsgContent;
        if (m.role === 'assistant') {
            content = content.replace(/<think>[\s\S]*?<\/think>/g, '').trim();
        }
        return { role: m.role, content };
    });
    const overrideUserText = String(text || '').trim();
    if (overrideUserText) {
        for (let i = payloadHistory.length - 1; i >= 0; i -= 1) {
            if (payloadHistory[i]?.role !== 'user') continue;
            if (Array.isArray(payloadHistory[i].content)) {
                const textPart = payloadHistory[i].content.find((part) => part?.type === 'text');
                if (textPart) textPart.text = overrideUserText;
                else payloadHistory[i].content.unshift({ type: 'text', text: overrideUserText });
            } else {
                payloadHistory[i].content = overrideUserText;
            }
            break;
        }
    }

    payload = {
        model: config.model,
        messages: [systemMsg, ...payloadHistory],
        stream: true
    };
    if (resolvedTemperature !== null) {
        payload.temperature = resolvedTemperature;
    }
    if (repeatPenaltyOverride !== null
        && repeatPenaltyOverride !== undefined
        && Number.isFinite(Number(repeatPenaltyOverride))
        && Number(repeatPenaltyOverride) > 0
        && config.llmMode !== 'anthropic') {
        payload.presence_penalty = 0.6;
        if (resolvedTemperature === null) {
            payload.temperature = 0.75;
        }
    }

    const reasoningEffort = normalizeStandardReasoningEffort(reasoningSelection);
    if (reasoningEffort) {
        payload.reasoning_effort = reasoningEffort;
    }

    return payload;
}

async function ensureStatefulContextBudget(nextUserText = '') {
    const resetDecision = shouldResetStatefulContext(nextUserText);
    if (!resetDecision.shouldReset) {
        return;
    }

    const compactedFrom = AppState.chat.stateful.peakInputTokens || AppState.chat.stateful.lastInputTokens || 0;
    const compactReasons = resetDecision.reasons.join(', ');
    console.log('[Stateful] Auto compact triggered', {
        reasons: resetDecision.reasons,
        turnCount: AppState.chat.stateful.turnCount,
        projectedChars: resetDecision.risk.projectedChars,
        projectedTokens: resetDecision.risk.projectedTokens,
        tokenBudget: resetDecision.risk.tokenBudget,
        charBudget: resetDecision.risk.charBudget,
        turnLimit: resetDecision.risk.turnLimit
    });
    AppState.chat.stateful.summary = summarizeMessagesForStatefulReset();
    AppState.chat.stateful.lastResponseId = null;
    AppState.chat.stateful.turnCount = 0;
    AppState.chat.stateful.estimatedChars = AppState.chat.stateful.summary.length;
    AppState.chat.stateful.resetCount += 1;
    AppState.chat.stateful.pendingResetReason = 'auto_summary_reset';
    AppState.chat.stateful.lastInputTokens = estimateTokensFromText(AppState.chat.stateful.summary);
    AppState.chat.stateful.lastOutputTokens = 0;
    updateStatefulBudgetIndicator(nextUserText);
    appendMessage({
        role: 'system',
        content: `Stateful context compacted ${compactedFrom} -> ~${AppState.chat.stateful.lastInputTokens}`
    });
}


/* Chat Logic */

async function sendMessage(options = {}) {
    if (savedLibraryController.isOpen()) {
        closeSavedLibrary();
    }
    cancelComposerBackgroundTasks('user-message');
    // Unlock audio context on user interaction
    unlockAudioContext();

    const text = composerRequestText();
    const currentImage = AppState.input.pendingImage; // Capture early
    const currentFiles = (AppState.input.pendingFiles || []).filter((f) => !f.loading);
    if ((AppState.input.pendingFiles || []).some((f) => f.loading)) return;

    if (!text && !currentImage && currentFiles.length === 0) return;
    const llmText = buildPromptWithFileAttachments(text, currentFiles);
    if (AppState.chat.isGenerating) {
        await stopGeneration();
        await new Promise((resolve) => setTimeout(resolve, 120));
    }
    if (usesStatefulConversationContext()) {
        await ensureStatefulContextBudget(llmText);
    }

    dismissStartupCards();

    // Stop and clear any existing audio/TTS
    stopAllAudio();
    AppState.input.pendingVoiceInputAutoTTS = !!options.fromVoiceInput;

    // Prepare User Message
    const turnId = generateTurnId();
    const userMsg = {
        role: 'user',
        content: text,
        llmContent: currentFiles.length > 0 ? llmText : undefined,
        attachments: currentFiles.length > 0
            ? currentFiles.map((f) => ({ name: f.name, size: f.size, kind: f.kind, pages: f.pages, truncated: f.truncated }))
            : undefined,
        image: currentImage,
        turnId
    };

    const isLabelTop = getStreamingScrollMode() === 'label-top';
    appendMessage(userMsg, { forceScroll: !isLabelTop, skipScroll: isLabelTop });
    if (!isLabelTop) {
        chatUIController.setFollowLatest(true);
        holdAutoScrollAtBottom(600);
    } else {
        chatUIController.setFollowLatest(false);
    }
    upsertChatMessageState(userMsg);
    if (usesStatefulConversationContext()) {
        AppState.chat.stateful.estimatedChars += llmText.length;
        updateStatefulBudgetIndicator();
    }

    // Reset Input
    messageInput.value = '';
    composerSkills.clear();
    renderComposerSkills();
    AppState.input.pendingFiles = [];
    removeImage();
    autoResizeInput();
    dismissMobileKeyboardAfterSend();

    // Prepare Assistant Placeholder
    AppState.chat.isGenerating = true;
    syncWakeLock(); // Request wake lock for generation
    broadcastLLMActivityState(true, 'answering');
    updateSendButtonState();

    // Create new AbortController
    AppState.chat.abortController = new AbortController();

    const assistantId = buildServerAssistantMessageId(turnId, '');
    AppState.ui.activeStreamingMessageId = assistantId;
    AppState.chat.activeLocalTurnId = turnId;
    AppState.chat.activeLocalAssistantId = assistantId;
    AppState.chat.assistantTurnIdMap.set(assistantId, turnId);
    ensureAssistantMessageElement(assistantId, turnId);
    const assistantActionBar = document.getElementById(assistantId)?.querySelector('.message-actions');
    if (assistantActionBar) {
        assistantActionBar.hidden = true;
        assistantActionBar.classList.remove('is-ready');
        assistantActionBar.classList.add('is-pending');
    }
    stopChatSessionPolling();

    let assistantContent = '';
    let streamWasDetached = false;
    try {
        let retryOverrides = null;
        let repeatRecoveryApplied = false;
        const finalAnswerRecoveryHistory = [];
        for (let attempt = 0; attempt < MAX_EMPTY_FINAL_ANSWER_RECOVERY_ATTEMPTS + 2; attempt++) {
            const effectiveText = finalAnswerRecoveryHistory.length > 0
                ? buildFinalAnswerRecoveryPrompt(llmText, finalAnswerRecoveryHistory)
                : llmText;
            const payload = buildChatPayload({
                text: effectiveText,
                currentImage,
                temperatureOverride: retryOverrides?.temperature ?? null,
                repeatPenaltyOverride: retryOverrides?.repeatPenalty ?? null
            });

            console.log('=== LLM Request Payload ===');
            console.log('Attempt:', attempt + 1);
            if (finalAnswerRecoveryHistory.length > 0) {
                console.log('Final answer recovery attempt:', finalAnswerRecoveryHistory.length);
            }
            if (Object.prototype.hasOwnProperty.call(payload, 'temperature')) {
                console.log('Temperature:', payload.temperature);
            } else {
                console.log('Temperature: Auto (omitted)');
            }
            if (payload.repeat_penalty) {
                console.log('Repeat Penalty:', payload.repeat_penalty);
            }

            try {
                assistantContent = await streamResponse(payload, assistantId, turnId, {
                    repeatRecoveryApplied,
                    fromVoiceInput: !!options.fromVoiceInput,
                    suppressRecoverableFinalAnswerUI: finalAnswerRecoveryHistory.length < MAX_EMPTY_FINAL_ANSWER_RECOVERY_ATTEMPTS
                });
                break;
            } catch (e) {
                if (e?.code === 'LMSTUDIO_RUNAWAY_REPETITION'
                    && config.llmMode !== 'anthropic'
                    && !repeatRecoveryApplied) {
                    retryOverrides = buildRepeatRecoveryOverrides();
                    repeatRecoveryApplied = true;
                    AppState.session.retryRecoveryInProgress = true;
                    await stopGeneration({ preserveAssistantUI: true });
                    updateMessageContent(assistantId, '');
                    finalizeReasoningStatus(assistantId, 'failed', t('warning.repeatRetrying'));
                    hideProgressDock();
                    continue;
                }
                if (isRecoverableEmptyFinalAnswerError(e)
                    && finalAnswerRecoveryHistory.length < MAX_EMPTY_FINAL_ANSWER_RECOVERY_ATTEMPTS) {
                    finalAnswerRecoveryHistory.push({
                        message: e.message || t('status.unexpectedStop'),
                        code: e.code,
                        context: e.recoveryContext || {}
                    });
                    AppState.session.retryRecoveryInProgress = true;
                    updateMessageContent(assistantId, '');
                    hideProgressDock();
                    AppState.ui.activeStreamingMessageId = assistantId;
                    AppState.chat.activeLocalTurnId = turnId;
                    AppState.chat.activeLocalAssistantId = assistantId;
                    if (usesStatefulConversationContext()) {
                        AppState.chat.stateful.lastResponseId = null;
                        AppState.chat.stateful.pendingResetReason = 'empty_final_answer_retry';
                    }
                    continue;
                }
                if (isRecoverableEmptyFinalAnswerError(e)
                    && finalAnswerRecoveryHistory.length >= MAX_EMPTY_FINAL_ANSWER_RECOVERY_ATTEMPTS) {
                    e.message = t('status.finalAnswerRecoveryFailed');
                }
                throw e;
            }
        }
    } catch (e) {
        if (e.name === 'AbortError') {
            finalizeAssistantStatusCards(assistantId, 'stopped', t('status.stopped'));
            updateMessageContent(assistantId, `**[Stopped by User]**`);
            setAssistantActionBarReady(assistantId);
        } else if (e?.streamDetached || isLikelyStreamDetachError(e)) {
            streamWasDetached = true;
            setComposerBackgroundTask('server-chat-detached', {
                label: t('background.serverChatContinuing')
            });
            scheduleChatSessionPolling(250);
        } else {
            finalizeAssistantStatusCards(assistantId, 'failed', e.message || t('status.failed'));
            const msgEl = document.getElementById(assistantId);
            const sectionsEl = msgEl?.querySelector('.assistant-sections');
            const errCard = window.DKSTCards?.createErrorRecoveryCard?.({
                title: t('error.card.title'),
                message: e.message || t('error.card.message'),
                details: e?.code === 'LMSTUDIO_RUNAWAY_REPETITION'
                    ? (e.snippet ? `Repeated snippet: ${e.snippet}` : (e.message || ''))
                    : (e.stack || e.message || ''),
                t,
                onRetry: () => regenerateAssistantTurn(msgEl?.querySelector('.regenerate-btn') || msgEl),
                onDismiss: (cardEl) => cardEl.remove()
            });
            if (sectionsEl && errCard) {
                sectionsEl.querySelectorAll('.error-recovery-card').forEach((old) => old.remove());
                sectionsEl.appendChild(errCard);
            } else {
                updateMessageContent(assistantId, `**Error:** ${e.message}`);
            }
            setAssistantActionBarReady(assistantId);
        }
    } finally {
        AppState.session.retryRecoveryInProgress = false;
        AppState.input.pendingVoiceInputAutoTTS = false;
        AppState.chat.isGenerating = false;
        syncWakeLock(); // Release wake lock if nothing else is active
        broadcastLLMActivityState(false, 'finished');
        stopStreamingMessageAutoScroll();
        if (!streamWasDetached) {
            AppState.chat.passive.sessionLLMRunning = false;
            if (AppState.session.currentCache && String(AppState.session.currentCache.Status || '').toLowerCase() === 'running') {
                AppState.session.currentCache = { ...AppState.session.currentCache, Status: 'idle' };
            }
        }
        AppState.ui.activeStreamingMessageId = null;
        AppState.chat.abortController = null;
        updateSendButtonState();
        fastForwardChatSessionEvents().catch(console.warn);
        scheduleChatSessionPolling(600);
    }

    if (assistantContent && assistantContent.trim()) {
        ensureLastSessionCacheLoaded(true).catch(console.warn);
    }
}

function shouldAutoPlayTTSForRequest(options = {}) {
    if (!config.enableTTS) return false;
    if (options.fromVoiceInput) {
        return config.voiceInputAutoTTS !== false;
    }
    return !!config.autoTTS;
}

async function stopCurrentChatSessionOnServer() {
    try {
        await fetch('/api/chat-session/stop', buildSessionFetchOptions({ method: 'POST' }));
    } catch (e) {
        console.warn('Failed to stop current chat session on server:', e);
    }
}

async function stopGeneration({ preserveAssistantUI = false } = {}) {
    if (AppState.chat.abortController) {
        AppState.chat.abortController.abort();
        AppState.chat.abortController = null;
    }
    await stopCurrentChatSessionOnServer();
    hideProgressDock();
    if (!preserveAssistantUI) {
        relinquishLocalStreamOwnership('stop-generation');
    } else {
        AppState.session.localStreamOwnershipReleased = false;
    }
    // Stop any currently playing audio/TTS
    stopAllAudio();
}

function countReasoningRunes(value = '') {
    return Array.from(String(value || '')).length;
}

function normalizeReasoningLoopSegment(value = '') {
    return String(value || '').replace(/\s+/g, ' ').trim();
}

function detectRepeatedReasoningSection(text = '') {
    const checkList = (items) => {
        const seen = new Map();
        for (const candidate of items) {
            const segment = normalizeReasoningLoopSegment(candidate);
            if (countReasoningRunes(segment) < 36) continue;
            const key = segment.toLocaleLowerCase();
            const nextCount = (seen.get(key) || 0) + 1;
            seen.set(key, nextCount);
            if (nextCount >= 4) {
                return {
                    snippet: segment.slice(0, 160),
                    source: 'repeated-section'
                };
            }
        }
        return null;
    };

    const lineMatch = checkList(String(text || '').split(/\n+/));
    if (lineMatch) return lineMatch;

    const normalized = normalizeReasoningLoopSegment(text);
    const sentences = normalized.match(/[^.!?。！？]+[.!?。！？]+/g) || [];
    return checkList(sentences);
}

function detectRunawayRepetition(text = '') {
    const normalized = getLoopDetectionTail(text, 140).replace(/\s+/g, ' ').trim();
    if (normalized.length < 140) return null;

    const shortLoopMatch = normalized.match(/([\s\S]{6,}?)\1{8,}/);
    if (shortLoopMatch && shortLoopMatch[1]) {
        return {
            snippet: shortLoopMatch[1].slice(0, 80),
            source: 'chunk-loop'
        };
    }

    const sentenceLoopMatch = normalized.match(/(.{12,}?[.!?"])(?:\s+\1){5,}/i);
    if (sentenceLoopMatch && sentenceLoopMatch[1]) {
        return {
            snippet: sentenceLoopMatch[1].slice(0, 120),
            source: 'sentence-loop'
        };
    }

    const sectionLoopMatch = normalized.match(/([\s\S]{240,}?)\1{2,}/);
    if (sectionLoopMatch && sectionLoopMatch[1]) {
        return {
            snippet: sectionLoopMatch[1].slice(0, 160),
            source: 'section-loop'
        };
    }

    const repeatedSectionMatch = detectRepeatedReasoningSection(String(text || '').slice(-6000));
    if (repeatedSectionMatch) return repeatedSectionMatch;

    const wordLoopMatch = normalized.match(/\b([^\s]{2,30})\b(?:\s+\1){11,}/i);
    if (wordLoopMatch && wordLoopMatch[1]) {
        return {
            snippet: wordLoopMatch[1],
            source: 'word-loop'
        };
    }

    return null;
}

function updateSendButtonState() {
    updateSendButtonStateCore();
    syncGlobalLLMComposerUI(); // Calls updateMessageInputPlaceholder internally
}

function isComposerStopActionActive(session = AppState.session.currentCache) {
    const sessionRunning = AppState.chat.passive.sessionLLMRunning || String(session?.Status || '').trim().toLowerCase() === 'running';
    const localGenerating = !!AppState.chat.abortController || !!AppState.chat.isGenerating;
    return localGenerating || sessionRunning;
}

/**
 * Core logic for updating button icon and labels without triggering full UI sync
 */
function updateSendButtonStateCore() {
    const isCurrentlyActive = isComposerStopActionActive();

    if (isCurrentlyActive) {
        sendBtn.disabled = false; // Enabled so we can Click to Stop
        sendBtn.innerHTML = '<span class="material-icons-round">stop</span>';
        sendBtn.title = t('action.stopGeneration');
        sendBtn.classList.add('stop-btn');
    } else {
        sendBtn.disabled = false;
        sendBtn.innerHTML = '<span class="material-icons-round">send</span>';
        sendBtn.title = t('action.send') || "Send Message";
        sendBtn.classList.remove('stop-btn');
    }

    inputContainer?.classList.toggle('is-generating', isCurrentlyActive);

    // Also update giant mic icon if layout is active
    updateMicUIForGeneration(isCurrentlyActive);
    updateInlineComposerActionVisibility();
}

function hasComposableUserInput() {
    return !!composerRequestText() || !!AppState.input.pendingImage || (AppState.input.pendingFiles || []).some((f) => !f.loading);
}

function setComposerPrimaryButtons({ showSend, showInlineMic }) {
    if (sendBtn) {
        sendBtn.hidden = !showSend;
        sendBtn.style.display = showSend ? 'inline-flex' : 'none';
    }
    if (inlineMicBtn) {
        inlineMicBtn.hidden = !showInlineMic;
        inlineMicBtn.style.display = showInlineMic ? 'inline-flex' : 'none';
    }
}

function updateInlineComposerActionVisibility() {
    if (!sendBtn || !inlineMicBtn) return;

    updateStatefulBudgetIndicator(composerRequestText());

    const inlineMicAvailable = inlineMicBtn.classList.contains('is-visible');
    if (!inlineMicAvailable) {
        setComposerPrimaryButtons({ showSend: true, showInlineMic: false });
        return;
    }

    if (isComposerStopActionActive()) {
        setComposerPrimaryButtons({ showSend: true, showInlineMic: false });
        return;
    }

    const shouldShowSend = hasComposableUserInput();
    setComposerPrimaryButtons({ showSend: shouldShowSend, showInlineMic: !shouldShowSend });
}


async function streamResponse(payload, elementId, turnId = '', streamOptions = {}) {
    const headers = { 'Content-Type': 'application/json' };
    if (turnId) {
        headers['X-Client-Turn-Id'] = turnId;
    }
    if (AppState.ui.location.currentUserLocation) {
        headers['X-User-Location'] = AppState.ui.location.currentUserLocation;
    }
    if (AppState.chat.stateful.pendingResetReason) {
        headers['X-Stateful-Reset-Reason'] = AppState.chat.stateful.pendingResetReason;
    }
    headers['X-Context-Strategy'] = getNormalizedContextStrategy();
    if (config.keepToolPreamble) {
        headers['X-Keep-Tool-Preamble'] = 'true';
    }

    let response;
    try {
        response = await fetch('/api/chat', buildSessionFetchOptions({
            method: 'POST',
            headers,
            body: JSON.stringify(payload),
            signal: AppState.chat.abortController?.signal
        }));
    } catch (error) {
        console.warn('[Chat] Primary /api/chat request failed before response. Retrying with minimal request options.', error);
        // Preserve the same turn/session headers on retry so the server can continue
        // the same logical turn instead of recording a second one after refresh.
        response = await fetch('/api/chat', buildSessionFetchOptions({
            method: 'POST',
            headers: { ...headers },
            body: JSON.stringify(payload)
        }));
    }

    if (!response.ok) {
        let errorDetails = `Server Error ${response.status}: ${response.statusText}`;
        const errorBody = await response.text();
        if (errorBody) {
            const localizedError = getLocalizedRuntimeErrorMessage(errorBody);
            if (localizedError) {
                errorDetails = localizedError;
                throw new Error(errorDetails);
            }

            if (errorBody.includes("Could not find stored response for previous_response_id")
                || (errorBody.includes("previous_response_id") && errorBody.includes("must start with"))) {
                console.warn("[Stateful] previous_response_id became invalid. Resetting and retrying without it...");
                AppState.chat.stateful.lastResponseId = null;
                AppState.chat.stateful.turnCount = 0;
                AppState.chat.stateful.estimatedChars = AppState.chat.stateful.summary.length;
                AppState.chat.stateful.lastInputTokens = estimateTokensFromText(AppState.chat.stateful.summary);
                AppState.chat.stateful.lastOutputTokens = 0;
                AppState.chat.stateful.resetCount += 1;
                AppState.chat.stateful.pendingResetReason = 'invalid_previous_response_id';
                // Re-attempt without current AppState.chat.stateful.lastResponseId
                delete payload.previous_response_id;
                return await streamResponse(payload, elementId);
            }

            errorDetails += ` - ${errorBody}`;

        }
        throw new Error(errorDetails);
    }
    AppState.chat.stateful.pendingResetReason = null;

    return await processStream(response, elementId, turnId, streamOptions);
}

// Helper to process the stream reader (shared by direct and proxy)
async function processStream(response, elementId, turnId = '', streamOptions = {}) {
    const reader = response.body.getReader();
    const parser = new SSEParser({ parseErrorMessage: t('status.unexpectedStop') });
    const ctx = new StreamState(elementId, turnId, streamOptions);
    startActivityShell(elementId, { startedAt: ctx.requestStartedAt, phase: 'preparing', reset: true });
    let streamError = null;

    try {
        while (true) {
            const { done, value } = await reader.read();
            if (done) break;

            const events = parser.parse(value);
            for (const event of events) {
                await handleStreamEvent(event, ctx);
            }
        }
        for (const event of parser.finish()) {
            await handleStreamEvent(event, ctx);
        }
    } catch (err) {
        if (err.name === 'AbortError') {
            ctx.streamAborted = true;
            console.log('Stream aborted by user');
        } else if (isLikelyStreamDetachError(err)) {
            ctx.streamDetached = true;
            err.streamDetached = true;
            console.warn('Stream detached while server may still be running:', err);
            streamError = err;
        } else {
            console.error('Stream Error:', err);
            streamError = err;
        }
    }

    const finalizedContent = finalizeStream(ctx, streamError);
    if (streamError) throw streamError;
    if (ctx.finalizeError) throw ctx.finalizeError;
    return finalizedContent;
}

function renderUserMessageText(text) {
    const prefix = /^(?:\$(?:builtin|user):[a-z0-9-]+(?:\s+|$))+/i.exec(text);
    if (!prefix) return escapeHtml(text);

    const chips = prefix[0].trim().split(/\s+/).map(invocation => {
        const namespace = invocation.slice(1).toLowerCase();
        const fallback = namespace.split(':')[1].split('-').map(word => word.charAt(0).toUpperCase() + word.slice(1)).join(' ');
        const title = skillDisplayNames.get(namespace) || fallback;
        return `<span class="message-skill-chip" data-skill-namespace="${escapeAttr(namespace)}">${escapeHtml(title)}</span>`;
    });
    const body = text.slice(prefix[0].length);
    return `<div class="message-skill-list">${chips.join('')}</div>` +
        (body ? `<div class="message-skill-body">${escapeHtml(body)}</div>` : '');
}

function createMessageElement(msg) {
    const div = document.createElement('div');
    div.className = `message ${msg.role}`;
    if (msg.id) div.id = msg.id;
    if (msg.turnId) div.dataset.turnId = msg.turnId;

    const textContent = msg.content || '';
    if (msg.role === 'user') {
        const attachmentChipsHtml = Array.isArray(msg.attachments) && msg.attachments.length > 0
            ? `<div class="message-file-attachments">${msg.attachments.map((a) => `
                <span class="message-file-chip" title="${escapeAttr(a.name)}">
                    <span class="material-icons-round">description</span>
                    <span class="message-file-chip__name">${escapeHtml(a.name)}</span>
                    <span>${escapeHtml([formatAttachmentSize(a.size), a.pages ? `${a.pages}p` : ''].filter(Boolean).join(' · '))}</span>
                </span>
            `).join('')}</div>`
            : '';
        div.innerHTML = `
            <div class="message-inner">
                <div class="message-label">You</div>
                ${msg.image ? `<div class="message-media-card"><img src="${escapeAttr(msg.image)}" class="message-image" alt="Attachment"></div>` : ''}
                ${attachmentChipsHtml}
                ${textContent ? `<div class="message-bubble">${renderUserMessageText(textContent)}</div>` : ''}
                ${textContent ? `<div class="user-message-actions">
                    <button type="button" class="icon-btn copy-btn" onclick="copyUserMessage(this)" title="${escapeAttr(t('action.copy'))}" aria-label="${escapeAttr(t('action.copy'))}">
                        <span class="material-icons-round">content_copy</span>
                    </button>
                    <button type="button" class="icon-btn edit-btn" onclick="editUserMessage(this)" title="${escapeAttr(t('action.edit'))}" aria-label="${escapeAttr(t('action.edit'))}">
                        <span class="material-icons-round">edit</span>
                    </button>
                </div>` : ''}
            </div>`;
        const skillChips = div.querySelectorAll('[data-skill-namespace]');
        if (!skillCatalogLoaded && skillChips.length > 0) {
            loadSkillCatalog().then(() => {
                for (const chip of skillChips) {
                    const title = skillDisplayNames.get(chip.dataset.skillNamespace);
                    if (title) chip.textContent = title;
                }
            }).catch(() => {});
        }
    } else if (msg.role === 'system') {
        div.innerHTML = `
            <div class="message-inner">
                <div class="message-label">System</div>
                <div class="assistant-sections">
                    <section class="system-strip-card">
                        <div class="reasoning-header system-strip-header">
                            <span class="reasoning-chevron material-icons-round">info</span>
                            <span class="reasoning-title">${escapeHtml(textContent)}</span>
                        </div>
                    </section>
                </div>
            </div>`;
    } else if (msg.startup) {
        div.classList.add('has-startup-card');
        if (msg.startup.kind === 'reconnect') {
            div.classList.add('has-reconnect-card');
            const reconnectCard = window.DKSTCards?.createErrorRecoveryCard?.({
                title: msg.startup.title,
                message: msg.startup.body,
                t,
                onRetry: () => retryChatReconnect(),
                onDismiss: () => dismissReconnectNoticeCard()
            });
            if (reconnectCard) {
                const inner = document.createElement('div');
                inner.className = 'message-inner';
                const sections = document.createElement('div');
                sections.className = 'assistant-sections';
                sections.appendChild(reconnectCard);
                inner.appendChild(sections);
                div.appendChild(inner);
                return div;
            }
        }
        const startup = msg.startup;
        const issues = Array.isArray(startup.issues) ? startup.issues : [];
        if (window.DKSTCards?.createWelcomeHero && msg.startup.kind !== 'reconnect') {
            const hero = window.DKSTCards.createWelcomeHero({
                t,
                modelName: document.getElementById('header-model-name')?.textContent || config.model || '',
                issues,
                showRestoreButton: !!startup.showRestoreButton,
                restoreLabel: startup.restoreLabel || t('chat.startup.restore'),
                onRestore: () => restoreLastSession(),
                onSelectStarter: (promptText) => {
                    if (!messageInput) return;
                    messageInput.value = promptText;
                    autoResizeInput();
                    updateInlineComposerActionVisibility();
                    focusMessageInput({ preserveChatScroll: true });
                }
            });
            if (hero) {
                const inner = document.createElement('div');
                inner.className = 'message-inner';
                inner.appendChild(hero);
                div.appendChild(inner);
                return div;
            }
        }
        const issuesHtml = issues.length > 0
            ? `<ul class="startup-issues">${issues.map(issue => `<li>${escapeHtml(issue)}</li>`).join('')}</ul>`
            : '';
        const actionButtons = [];
        if (startup.showRestoreButton) {
            actionButtons.push(`<button class="startup-action-btn" onclick="restoreLastSession()">${escapeHtml(startup.restoreLabel || t('chat.startup.restore'))}</button>`);
        }
        if (startup.actionLabel && startup.actionHandler) {
            actionButtons.push(`<button class="startup-action-btn" onclick="${escapeAttr(startup.actionHandler)}">${escapeHtml(startup.actionLabel)}</button>`);
        }
        const actionHtml = actionButtons.length > 0
            ? `<div class="startup-actions">${actionButtons.join('')}</div>`
            : '';

        div.innerHTML = `
            <div class="message-inner">
                <div class="message-label">Assistant</div>
                <div class="assistant-sections">
                    <section class="assistant-response-card startup-response-card">
                        <div class="message-bubble plain-assistant-bubble">
                            <div class="startup-card">
                                <div class="startup-title">${escapeHtml(startup.title || '')}</div>
                                <div class="startup-body">${escapeHtml(startup.body || '')}</div>
                                ${issuesHtml}
                                ${actionHtml}
                            </div>
                        </div>
                    </section>
                </div>
            </div>`;
    } else {
        div.innerHTML = `
            <div class="message-inner">
                <div class="message-label">Assistant</div>
                <div class="assistant-sections">
                    <section class="assistant-activity-shell collapsed is-empty" hidden data-collapsed="true" data-user-expanded="false">
                        <button type="button" class="activity-shell-header" onclick="toggleActivityShell(this)" aria-expanded="false" aria-disabled="true" tabindex="-1">
                            <span class="activity-shell-label"></span>
                            <span class="activity-shell-chevron material-icons-round" aria-hidden="true">expand_more</span>
                        </button>
                        <div class="activity-timeline">
                            <div class="assistant-tools"></div>
                            <div class="assistant-reasoning"></div>
                        </div>
                    </section>
                    <section class="assistant-response-card" ${textContent.trim() ? '' : 'hidden'}>
                        <div class="message-bubble plain-assistant-bubble">
                            ${msg.image ? `<div class="message-media-card"><img src="${escapeAttr(msg.image)}" class="message-image" alt="Attachment"></div>` : ''}
                            <div class="markdown-body">
                                <div class="markdown-committed"></div>
                                <div class="markdown-pending"></div>
                            </div>
                        </div>
                    </section>
                    <div class="assistant-sources"></div>
                </div>
                <div class="message-actions">
                    <button class="icon-btn save-btn" onclick="saveMessageTurn(this)" title="${escapeAttr(t('action.saveTurn'))}">
                        <span class="material-icons-round">bookmark_add</span>
                    </button>
                    <button class="icon-btn copy-btn" onclick="copyMessage(this)" title="${escapeAttr(t('action.copy'))}">
                        <span class="material-icons-round">content_copy</span>
                    </button>
                    <button class="icon-btn speak-btn" onclick="speakMessageFromBtn(this)" title="Speak">
                        <span class="material-icons-round">volume_up</span>
                    </button>
                    <button class="icon-btn regenerate-btn" onclick="regenerateAssistantTurn(this)" title="${escapeAttr(t('action.regenerate'))}" aria-label="${escapeAttr(t('action.regenerate'))}">
                        <span class="material-icons-round">refresh</span>
                    </button>
                </div>
            </div>`;
    }

    if (msg.role === 'assistant' && textContent.trim()) {
        const sanitized = sanitizeAssistantRenderText(textContent);
        const split = typeof window.DKSTChatStreaming?.splitAssistantSources === 'function'
            ? window.DKSTChatStreaming.splitAssistantSources(sanitized)
            : { bodyText: sanitized, sources: [] };
        const cleanText = split.bodyText;
        const committedHost = div.querySelector('.assistant-response-card .markdown-committed');
        const pendingHost = div.querySelector('.assistant-response-card .markdown-pending');
        if (committedHost) {
            renderMarkdownIntoHost(committedHost, cleanText);
        }
        if (pendingHost) {
            pendingHost.innerHTML = '';
            pendingHost.textContent = '';
            pendingHost.dataset.markdownSource = '';
            pendingHost.classList.remove('is-stream-preview');
        }
        div._streamRenderState = {
            committedText: cleanText,
            pendingText: ''
        };
        if (split.sources.length > 0) {
            renderAssistantSourcesCard(div, split.sources);
        }
    }

    return div;
}

function appendMessage(msg, options = {}) {
    const wasNearBottom = isChatNearBottom();
    const div = createMessageElement(msg);
    const target = options.parent || chatMessages;
    target.appendChild(div);
    if (!options.skipScroll) {
        scrollToBottom(wasNearBottom || options.forceScroll === true);
    } else {
        updateScrollToBottomButton();
    }
    return div;
}

function dismissStartupCards() {
    const startupMessages = Array.from(document.querySelectorAll('.message.has-startup-card'));
    startupMessages.forEach((msgEl) => {
        if (msgEl.classList.contains('is-dismissing')) return;
        msgEl.classList.add('is-dismissing');
        window.setTimeout(() => {
            if (msgEl.parentNode) {
                msgEl.remove();
            }
        }, 320);
    });
}

function formatDurationText(durationMs = 0, { live = false } = {}) {
    const ms = Math.max(0, Number(durationMs) || 0);
    if (!live && ms < 9950) {
        const secs = (ms / 1000).toFixed(1).replace(/\.0$/, '');
        return t('activity.durationSeconds').replace('{seconds}', secs);
    }
    const totalSeconds = live ? Math.floor(ms / 1000) : Math.round(ms / 1000);
    if (totalSeconds < 60) {
        return t('activity.durationSeconds').replace('{seconds}', String(totalSeconds));
    }
    const minutes = Math.floor(totalSeconds / 60);
    const seconds = totalSeconds % 60;
    if (seconds === 0) {
        return t('activity.durationMinutes').replace('{minutes}', String(minutes));
    }
    return t('activity.durationMinutesSeconds')
        .replace('{minutes}', String(minutes))
        .replace('{seconds}', String(seconds));
}

function formatWorkedDuration(durationMs = 0) {
    return t('activity.workedFor').replace('{duration}', formatDurationText(durationMs));
}

function formatThoughtDuration(durationMs = 0, options = {}) {
    return t('activity.thoughtFor').replace('{duration}', formatDurationText(durationMs, options));
}

function formatLiveActivityLabel(phase = 'preparing', durationMs = 0, summary = '') {
    const durationText = formatDurationText(durationMs, { live: true });
    if (window.DKSTActivityLabel?.formatLiveActivityLabel) {
        return window.DKSTActivityLabel.formatLiveActivityLabel({
            phase,
            summary,
            durationText,
            preparingLabel: t('activity.preparing'),
            readingLabel: t('activity.reading'),
            thinkingLabel: t('activity.thinking'),
            workingLabel: t('activity.working')
        });
    }
    let prefix = t('activity.thinking');
    if (phase === 'preparing') prefix = t('activity.preparing');
    else if (phase === 'reading') prefix = t('activity.reading');
    else if (phase === 'working') prefix = t('activity.working');
    return `${prefix} ${durationText}`;
}

function getSnapshotReasoningDuration(item) {
    const reasoning = item?.reasoning && typeof item.reasoning === 'object' ? item.reasoning : {};
    const total = Number(reasoning?.duration_ms || item?.reasoning_duration_ms || 0);
    const accumulated = Number(reasoning?.accumulated_ms || item?.reasoning_accumulated_ms || 0);
    const currentPhase = Number(reasoning?.current_phase_ms || item?.reasoning_current_phase_ms || 0);
    return Math.max(0, total, accumulated + currentPhase);
}

function getSnapshotProcessingDuration(item) {
    const direct = Number(item?.processing_duration_ms || item?.reasoning?.processing_duration_ms || 0);
    if (Number.isFinite(direct) && direct > 0) {
        return direct;
    }
    return getSnapshotReasoningDuration(item);
}

function ensureAssistantMessageElement(id, turnId = '') {
    const resolvedTurnId = String(
        turnId
        || AppState.chat.assistantTurnIdMap.get(id)
        || (id === AppState.chat.activeLocalAssistantId ? AppState.chat.activeLocalTurnId : '')
        || ''
    ).trim();
    if (id && resolvedTurnId) {
        AppState.chat.assistantTurnIdMap.set(id, resolvedTurnId);
    }
    let el = document.getElementById(id);
    if (el) {
        if (resolvedTurnId && !el.dataset.turnId) {
            el.dataset.turnId = resolvedTurnId;
        }
        if (resolvedTurnId) {
            placeAssistantMessageForTurn(el, resolvedTurnId);
        }
        attachStreamingAudioButtonToMessage(el);
        syncAssistantMessageShellState(el);
        return el;
    }
    el = createMessageElement({ role: 'assistant', content: '', id, turnId: resolvedTurnId });
    if (!placeAssistantMessageForTurn(el, resolvedTurnId)) {
        chatMessages.appendChild(el);
    }
    updateScrollToBottomButton();
    if (el && AppState.ui.activeStreamingMessageId === id) {
        startStreamingMessageAutoScroll(id);
    }
    attachStreamingAudioButtonToMessage(el);
    syncAssistantMessageShellState(el);
    return el;
}

function isAssistantMessageVisiblyEmpty(msgEl) {
    if (!msgEl || !msgEl.classList?.contains('assistant')) return false;
    if (msgEl.classList.contains('has-startup-card')) return false;
    const markdownHost = msgEl.querySelector('.assistant-response-card .markdown-body');
    const markdownSource = String(markdownHost?.dataset?.markdownSource || '').trim();
    const markdownText = String(markdownHost?.textContent || '').trim();
    const committedHost = msgEl.querySelector('.assistant-response-card .markdown-committed');
    const committedSource = String(committedHost?.dataset?.markdownSource || '').trim();
    const pendingHost = msgEl.querySelector('.assistant-response-card .markdown-pending');
    const pendingSource = String(pendingHost?.dataset?.markdownSource || pendingHost?.textContent || '').trim();
    const streamStateCommitted = String(msgEl._streamRenderState?.committedText || '').trim();
    const streamStatePending = String(msgEl._streamRenderState?.pendingText || '').trim();
    const reasoningText = String(msgEl.querySelector('.assistant-reasoning')?.textContent || '').trim();
    const hasToolCards = msgEl.querySelectorAll('.assistant-tools .tool-status-card, .assistant-tools .desktop-task-card').length > 0;
    const activityShell = msgEl.querySelector('.assistant-activity-shell');
    const hasVisibleActivity = !!(activityShell && !activityShell.hidden && String(activityShell.querySelector('.activity-shell-label')?.textContent || '').trim());
    const hasImage = !!msgEl.querySelector('.message-image');
    const responseCard = msgEl.querySelector('.assistant-response-card');
    const hasVisibleResponse = (!responseCard?.hidden && (!!markdownSource || !!markdownText || !!committedSource || !!pendingSource || !!streamStateCommitted || !!streamStatePending)) || hasImage;
    const hasVisibleReasoning = !!reasoningText;
    return !hasVisibleResponse && !hasVisibleReasoning && !hasToolCards && !hasVisibleActivity;
}

function syncAssistantMessageShellState(msgEl) {
    if (!msgEl || !msgEl.classList?.contains('assistant')) return;
    msgEl.classList.toggle('is-empty-shell', isAssistantMessageVisiblyEmpty(msgEl));
}

function cleanupTrailingEmptyAssistantMessages() {
    if (!chatMessages) return;
    const children = Array.from(chatMessages.children);
    for (let i = children.length - 1; i >= 0; i -= 1) {
        const node = children[i];
        if (!(node instanceof HTMLElement) || !node.classList.contains('message')) {
            continue;
        }
        syncAssistantMessageShellState(node);
        if (!node.classList.contains('assistant')) {
            break;
        }
        if (isAssistantMessageVisiblyEmpty(node)) {
            node.remove();
            continue;
        }
        break;
    }
}

function getAssistantMessageParts(elementId, turnId = '') {
    return chatUIController.getAssistantMessageParts(elementId, turnId);
}

function syncCurrentAudioButtonUI() {
    return ttsController.syncCurrentAudioButtonUI();
}

function attachStreamingAudioButtonToMessage(msgEl) {
    return ttsController.attachStreamingAudioButtonToMessage(msgEl);
}

chatUIController = appChatUI.createChatUIController({
    refs: {
        chatMessages,
        inputArea,
        reasoningControlBar,
        scrollToBottomBtn,
        ttsStatusBar
    },
    deps: {
        attachStreamingAudioButtonToMessage,
        commitChatScrollMetrics,
        getStreamingScrollMode,
        isAssistantMessageVisiblyEmpty,
        pulseMessageRender,
        refreshChatScrollMetrics,
        runAfterViewportStabilizes,
        savedLibraryIsOpen: () => savedLibraryController.isOpen(),
        triggerHaptic,
        updateReasoningControlVisibility
    }
});

chatStreamingController = appChatStreaming.createChatStreamingController({
    deps: {
        attachStreamingAudioButtonToMessage,
        checkAndTriggerLabelPin,
        ensureAssistantMessageElement,
        ensureStreamingMarkdownHosts,
        getMarkdownRenderMode,
        getPassiveSyncWaitingText,
        getStreamingScrollMode,
        holdAutoScrollAtBottom,
        isChatNearBottom,
        observeAutoScrollResizes,
        pulseMessageRender,
        reconcileAssistantActionBarForMessage,
        renderAssistantSourcesCard,
        renderMarkdownIntoHost,
        renderStreamingPreviewIntoHost,
        sanitizeAssistantRenderText,
        scrollToBottom,
        syncAssistantMessageShellState
    }
});

progressController = DKSTProgressUI.createProgressController({
    refs: {
        chatProgressDock,
        inputContainer
    },
    deps: {
        AppState,
        updateMessageInputPlaceholder,
        updateSendButtonStateCore
    }
});

micController = DKSTMic.createMicController({
    refs: {
        messageInput,
        inlineMicBtn,
        giantMicBtn: document.getElementById('giant-mic-btn'),
        micLayoutContainer: document.getElementById('mic-layout-container')
    },
    deps: {
        AppState,
        config,
        t,
        triggerHaptic,
        sendMessage,
        updateSendButtonState,
        updateMessageInputPlaceholder
    }
});

/**
 * Register AppState Reactors (Automatic UI Updates)
 */
function registerReactors() {
    // 1. Chat Generation State
    AppStateEvents.on('chat.isGenerating', () => {
        updateSendButtonState();
        updateMessageInputPlaceholder();
        if (config.micLayout !== 'none') micController.updateLayout();
    });

    // 2. Audio Playback State
    AppStateEvents.on('audio.isPlayingQueue', () => {
        syncCurrentAudioButtonUI();
        updateSendButtonState();
    });
    AppStateEvents.on('audio.streamingTTSActive', () => {
        syncCurrentAudioButtonUI();
        updateSendButtonState();
    });

    // 3. STT State
    AppStateEvents.on('input.isSTTActive', () => {
        // Handled by controller internally or via reactors if needed
    });

    // 4. Mic Layout State
    AppStateEvents.on('ui.micLayout', () => {
        updateMicLayout();
    });
}

registerReactors();
updateMicLayout();

function setAssistantActionBarReady(elementId) {
    return chatUIController.setAssistantActionBarReady(elementId);
}

function reconcileAssistantActionBarForMessage(msgEl) {
    return chatUIController.reconcileAssistantActionBarForMessage(msgEl);
}

function reconcileVisibleAssistantActionBars() {
    return chatUIController.reconcileVisibleAssistantActionBars();
}

function renderProgressDock(label, percent = null, mode = 'prompt-processing', indeterminate = false) {
    return progressController.render(label, percent, mode, indeterminate);
}

function hideProgressDock() {
    return progressController.hide();
}

function isToolExecutionFinishedSummary(text = '') {
    const normalized = String(text || '').trim().toLowerCase();
    if (!normalized) return false;
    return normalized === translations.ko['tool.executionFinished'].toLowerCase()
        || normalized === translations.en['tool.executionFinished'].toLowerCase()
        || normalized === 'tool execution finished'
        || normalized === 'tool execution finished.';
}

function getRunningToolCards(elementId) {
    const { toolsHost } = getAssistantMessageParts(elementId);
    if (!toolsHost) return [];
    return Array.from(toolsHost.querySelectorAll('.tool-status-card.is-running'));
}

function finalizeToolCard(card, outcome = 'done', detail = '') {
    if (!card) return;

    const headerGroupEl = card.querySelector('.tool-header-group');
    const summaryEl = card.querySelector('.tool-header-status');
    const queryEl = card.querySelector('.tool-card-query');
    const historyEl = card.querySelector('.tool-card-history');

    card.classList.remove('is-running', 'is-success', 'is-failure');
    if (outcome === 'failed') {
        card.classList.add('is-failure');
    } else {
        card.classList.add('is-success');
    }
    const keepExpanded = card.dataset.userExpanded === 'true';
    if (keepExpanded) {
        card.dataset.collapsed = 'false';
        card.classList.remove('collapsed');
    } else {
        card.dataset.collapsed = 'true';
        card.classList.add('collapsed');
    }

    if (headerGroupEl) {
        headerGroupEl.classList.remove('is-live');
    }
    if (summaryEl) {
        if (outcome === 'failed') summaryEl.textContent = detail || t('status.failed');
        else if (outcome === 'stopped') summaryEl.textContent = detail || t('status.stopped');
        else summaryEl.textContent = detail || t('status.done');
        summaryEl.classList.remove('is-query-preview', 'is-running', 'is-success', 'is-failure');
        summaryEl.classList.add('card-status-badge', (outcome === 'failed' || outcome === 'stopped') ? 'is-failure' : 'is-success');
        summaryEl.title = summaryEl.textContent;
    }
    if (queryEl) {
        queryEl.hidden = true;
    }
    renderToolHistory(card, historyEl, outcome === 'failed' ? 'failure' : 'success');
}

function getAnchoredElapsedMs(el) {
    if (!el) return 0;
    const base = Math.max(0, Number(el.dataset.baseElapsedMs || 0));
    const syncedAt = Number(el.dataset.baseSyncedAt || Date.now());
    return base + Math.max(0, Date.now() - syncedAt);
}

function anchorElapsedMs(el, elapsedMs, syncedAt = Date.now()) {
    if (!el) return;
    el.dataset.baseElapsedMs = String(Math.max(0, Number(elapsedMs) || 0));
    el.dataset.baseSyncedAt = String(Number.isFinite(Number(syncedAt)) ? Number(syncedAt) : Date.now());
}

function ensureActivityLiveTimer() {
    if (reasoningLiveTimer) return;
    reasoningLiveTimer = window.setInterval(() => {
        const liveShells = document.querySelectorAll('.assistant-activity-shell.is-live');
        const liveReasoningTitles = document.querySelectorAll('.reasoning-status .reasoning-title.is-live');
        if (!liveShells.length && !liveReasoningTitles.length) {
            window.clearInterval(reasoningLiveTimer);
            reasoningLiveTimer = null;
            return;
        }
        liveShells.forEach((shell) => {
            const labelEl = shell.querySelector('.activity-shell-label');
            if (!labelEl) return;
            const phase = shell.dataset.activityPhase || 'thinking';
            const summary = shell.dataset.activitySummary || '';
            const nextLabel = formatLiveActivityLabel(phase, getAnchoredElapsedMs(shell), summary);
            labelEl.textContent = nextLabel;
            labelEl.title = nextLabel;
        });
        liveReasoningTitles.forEach((el) => {
            const hostCard = el.closest('.reasoning-status');
            if (!hostCard) return;
            el.textContent = formatThoughtDuration(getAnchoredElapsedMs(hostCard), { live: true });
        });
    }, 200);
}

function ensureActivityShell(elementId) {
    const { msgEl, activityShell } = getAssistantMessageParts(elementId);
    if (!msgEl) return null;
    if (activityShell) return activityShell;

    const sections = msgEl.querySelector('.assistant-sections');
    if (!sections) return null;

    const shell = document.createElement('section');
    shell.className = 'assistant-activity-shell collapsed is-empty';
    shell.hidden = true;
    shell.dataset.collapsed = 'true';
    shell.dataset.userExpanded = 'false';
    shell.innerHTML = `
        <button type="button" class="activity-shell-header" onclick="toggleActivityShell(this)" aria-expanded="false" aria-disabled="true" tabindex="-1">
            <span class="activity-shell-label"></span>
            <span class="activity-shell-chevron material-icons-round" aria-hidden="true">expand_more</span>
        </button>
        <div class="activity-timeline">
            <div class="assistant-tools"></div>
            <div class="assistant-reasoning"></div>
        </div>`;

    const existingTools = msgEl.querySelector('.assistant-tools');
    const existingReasoning = msgEl.querySelector('.assistant-reasoning');
    const timeline = shell.querySelector('.activity-timeline');
    if (existingTools && timeline) {
        timeline.querySelector('.assistant-tools')?.replaceWith(existingTools);
    }
    if (existingReasoning && timeline) {
        timeline.querySelector('.assistant-reasoning')?.replaceWith(existingReasoning);
    }
    sections.prepend(shell);
    return shell;
}

function syncActivityShellExpandability(elementId) {
    const { activityShell, toolsHost, reasoningHost } = getAssistantMessageParts(elementId);
    if (!activityShell) return;

    const hasTools = !!(toolsHost && toolsHost.querySelector('.tool-status-card, .desktop-task-card'));
    const reasoningCard = reasoningHost?.querySelector('.reasoning-status');
    const hasVisibleReasoning = !!(reasoningCard && !reasoningCard.hidden && !config.hideThink);
    const hasDetails = hasTools || hasVisibleReasoning;

    activityShell.classList.toggle('is-empty', !hasDetails);
    const headerBtn = activityShell.querySelector('.activity-shell-header');
    if (!hasDetails) {
        activityShell.dataset.collapsed = 'true';
        activityShell.classList.add('collapsed');
        if (headerBtn) {
            headerBtn.setAttribute('aria-expanded', 'false');
            headerBtn.setAttribute('aria-disabled', 'true');
            headerBtn.setAttribute('tabindex', '-1');
        }
    } else if (headerBtn) {
        headerBtn.removeAttribute('aria-disabled');
        headerBtn.removeAttribute('tabindex');
        headerBtn.setAttribute('aria-expanded', activityShell.dataset.collapsed === 'false' ? 'true' : 'false');
    }
}

function toggleActivityShell(btn) {
    const shell = btn?.closest('.assistant-activity-shell');
    if (!shell || shell.classList.contains('is-empty')) return;
    const nextCollapsed = shell.dataset.collapsed !== 'true';
    shell.dataset.collapsed = nextCollapsed ? 'true' : 'false';
    shell.classList.toggle('collapsed', nextCollapsed);
    shell.dataset.userExpanded = nextCollapsed ? 'false' : 'true';
    btn.setAttribute('aria-expanded', nextCollapsed ? 'false' : 'true');
}

// Generic provider progress must not replace the more specific current stage
// (tool/skill/task or response preparation) shown in the collapsed header.
// Explicit working updates advance the stage; a new run resets it.
function applyActivityShellActivity(shell, options = {}) {
    const reset = options.reset || shell.dataset.finalized === 'true';
    const phase = options.phase || shell.dataset.activityPhase || 'thinking';
    const hasSpecificActivity = shell.dataset.activityPhase === 'working'
        && !!shell.dataset.activitySummary?.trim();
    const isGenericProgress = (phase === 'thinking' || phase === 'reading')
        && !String(options.summary || '').trim();
    if (!reset && hasSpecificActivity && isGenericProgress) return;

    shell.dataset.activityPhase = phase;
    if (options.summary !== undefined) {
        shell.dataset.activitySummary = String(options.summary || '');
    } else if (reset) {
        shell.dataset.activitySummary = '';
    }
}

function startActivityShell(elementId, options = {}) {
    const shell = ensureActivityShell(elementId);
    if (!shell) return null;

    applyActivityShellActivity(shell, options);
    const phase = shell.dataset.activityPhase;
    shell.hidden = false;
    shell.classList.add('is-live');
    shell.classList.remove('is-completed', 'is-failed');
    shell.dataset.finalized = 'false';

    if (options.elapsedMs !== undefined && options.elapsedMs !== null && Number.isFinite(Number(options.elapsedMs))) {
        anchorElapsedMs(shell, Math.max(0, Number(options.elapsedMs)));
    } else if (!shell.dataset.baseSyncedAt || options.reset) {
        anchorElapsedMs(shell, 0, options.startedAt || Date.now());
    }

    const keepExpanded = shell.dataset.userExpanded === 'true';
    shell.dataset.collapsed = keepExpanded ? 'false' : 'true';
    shell.classList.toggle('collapsed', !keepExpanded);

    const labelEl = shell.querySelector('.activity-shell-label');
    if (labelEl) {
        labelEl.classList.add('is-live');
        const nextLabel = formatLiveActivityLabel(phase, getAnchoredElapsedMs(shell), shell.dataset.activitySummary || '');
        labelEl.textContent = nextLabel;
        labelEl.title = nextLabel;
    }

    syncActivityShellExpandability(elementId);
    ensureActivityLiveTimer();
    syncAssistantMessageShellState(shell.closest('.message.assistant'));
    return shell;
}

function updateActivityShell(elementId, options = {}) {
    const shell = ensureActivityShell(elementId);
    if (!shell) return null;

    applyActivityShellActivity(shell, options);
    if (options.elapsedMs !== undefined && options.elapsedMs !== null && Number.isFinite(Number(options.elapsedMs))) {
        anchorElapsedMs(shell, Math.max(0, Number(options.elapsedMs)));
    }
    if (shell.classList.contains('is-live')) {
        const labelEl = shell.querySelector('.activity-shell-label');
        if (labelEl) {
            const nextLabel = formatLiveActivityLabel(
                shell.dataset.activityPhase || 'thinking',
                getAnchoredElapsedMs(shell),
                shell.dataset.activitySummary || ''
            );
            labelEl.textContent = nextLabel;
            labelEl.title = nextLabel;
        }
    }
    syncActivityShellExpandability(elementId);
    return shell;
}

function finalizeActivityShell(elementId, options = {}) {
    const shell = ensureActivityShell(elementId);
    if (!shell) return null;

    const outcome = options.outcome || 'done';
    const force = options.force === true;
    if (shell.dataset.finalized === 'true' && !force) {
        syncActivityShellExpandability(elementId);
        return shell;
    }

    let finalMs = 0;
    if (options.durationMs !== undefined && options.durationMs !== null && Number.isFinite(Number(options.durationMs))) {
        finalMs = Math.max(0, Number(options.durationMs));
    } else if (shell.dataset.durationMs && Number.isFinite(Number(shell.dataset.durationMs)) && Number(shell.dataset.durationMs) > 0) {
        finalMs = Number(shell.dataset.durationMs);
    } else {
        finalMs = getAnchoredElapsedMs(shell);
    }

    shell.hidden = false;
    shell.classList.remove('is-live', 'is-completed', 'is-failed');
    shell.classList.add(outcome === 'failed' ? 'is-failed' : 'is-completed');
    shell.dataset.finalized = 'true';
    shell.dataset.durationMs = String(finalMs);
    anchorElapsedMs(shell, finalMs);

    const keepExpanded = shell.dataset.userExpanded === 'true';
    shell.dataset.collapsed = keepExpanded ? 'false' : 'true';
    shell.classList.toggle('collapsed', !keepExpanded);

    const labelEl = shell.querySelector('.activity-shell-label');
    if (labelEl) {
        labelEl.classList.remove('is-live');
        if (outcome === 'failed') {
            labelEl.textContent = t('status.failed');
        } else if (outcome === 'stopped') {
            labelEl.textContent = t('status.stopped');
        } else {
            labelEl.textContent = formatWorkedDuration(finalMs);
        }
    }

    syncActivityShellExpandability(elementId);
    syncAssistantMessageShellState(shell.closest('.message.assistant'));
    return shell;
}

function ensureReasoningCard(elementId) {
    const { reasoningHost } = getAssistantMessageParts(elementId);
    if (!reasoningHost) return null;

    let card = reasoningHost.querySelector('.reasoning-status');
    if (!card) {
        card = document.createElement('section');
        card.className = 'reasoning-status';
        card.dataset.collapsed = 'true';
        card.dataset.startedAt = String(Date.now());
        card.dataset.baseElapsedMs = '0';
        card.dataset.baseSyncedAt = String(Date.now());
        card.dataset.accumulatedDurationMs = '0';
        card.dataset.finalized = 'false';
        card.innerHTML = `
            <button type="button" class="reasoning-header" onclick="toggleReasoningCard(this)">
                <span class="reasoning-title is-live">${escapeHtml(formatThoughtDuration(0))}</span>
                <span class="reasoning-chevron material-icons-round" aria-hidden="true">chevron_right</span>
            </button>
            <div class="reasoning-body"></div>`;
        reasoningHost.appendChild(card);
        card.classList.add('collapsed');
    }

    return card;
}

function setReasoningCardStartedAt(elementId, startedAtValue) {
    if (config.hideThink) return;
    const card = ensureReasoningCard(elementId);
    if (!card || !startedAtValue) return;
    const timestamp = new Date(startedAtValue).getTime();
    if (Number.isFinite(timestamp) && timestamp > 0) {
        card.dataset.startedAt = String(timestamp);
    }
}

function toggleReasoningCard(btn) {
    const card = btn.closest('.reasoning-status, .tool-status-card');
    if (!card) return;
    const nextCollapsed = card.dataset.collapsed !== 'true';
    card.dataset.collapsed = nextCollapsed ? 'true' : 'false';
    card.classList.toggle('collapsed', nextCollapsed);
    card.dataset.userExpanded = nextCollapsed ? 'false' : 'true';
}

function ensureToolCard(elementId, toolName = 'Tool') {
    const { msgEl, toolsHost } = getAssistantMessageParts(elementId);
    if (!msgEl || !toolsHost) return null;

    const activeCard = getActiveToolCard(elementId);
    if (activeCard) {
        if (toolName) {
            activeCard.dataset.toolName = toolName;
        }
        return activeCard;
    }

    const card = document.createElement('section');
    card.className = 'tool-status-card is-running collapsed';
    card.id = `${elementId}-tool-${Date.now()}-${toolsHost.children.length}`;
    card.dataset.collapsed = 'true';
    card.dataset.toolName = toolName;
    card.dataset.startedAt = String(Date.now());
    card._history = [];
    const toolIcon = window.DKSTCards?.getToolIconName?.(toolName) || 'extension';
    card.innerHTML = `
        <button type="button" class="reasoning-header tool-strip-header" onclick="toggleReasoningCard(this)">
            <span class="material-icons-round tool-category-icon" aria-hidden="true">${escapeHtml(toolIcon)}</span>
            <span class="tool-header-group is-live">
                <span class="reasoning-title">Tool</span>
                <span class="tool-header-separator" aria-hidden="true">•</span>
                <span class="tool-header-name">${escapeHtml(formatToolDisplayName(toolName))}</span>
                <span class="tool-header-status card-status-badge is-running">${escapeHtml(t('status.running'))}</span>
            </span>
            <span class="reasoning-chevron material-icons-round" aria-hidden="true">chevron_right</span>
        </button>
        <div class="tool-card-body">
            <div class="tool-card-query" hidden></div>
            <div class="tool-card-history" hidden></div>
        </div>`;
    toolsHost.appendChild(card);
    msgEl.dataset.activeToolCard = card.id;
    syncActivityShellExpandability(elementId);
    checkAndTriggerLabelPin(); // Transition to assistant view when tool starts
    return card;
}

function renderAppliedSkills(elementId, skills) {
    const { msgEl, toolsHost } = getAssistantMessageParts(elementId);
    if (!msgEl || !toolsHost || !Array.isArray(skills)) return;

    skills.forEach((skill) => {
        const namespace = String(skill?.namespace || skill?.name || '').trim();
        if (!namespace) return;
        const duplicate = Array.from(toolsHost.querySelectorAll('.skill-status-card'))
            .some((card) => card.dataset.skillNamespace === namespace);
        if (duplicate) return;

        const displayName = String(skill?.display_name || skill?.name || namespace).trim();
        const card = document.createElement('section');
        card.className = 'tool-status-card skill-status-card is-success';
        card.dataset.skillNamespace = namespace;
        card.innerHTML = `
            <div class="reasoning-header tool-strip-header skill-strip-header">
                <svg class="reasoning-chevron skill-status-icon" width="16" height="16" viewBox="0 0 24 24"
                    fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
                    aria-hidden="true" focusable="false"><use href="#skill-puzzle-icon"></use></svg>
                <span class="tool-header-group">
                    <span class="reasoning-title">${escapeHtml(t('skill.label'))}</span>
                    <span class="tool-header-separator" aria-hidden="true">•</span>
                    <span class="tool-header-name">${escapeHtml(displayName)}</span>
                    <span class="tool-header-status card-status-badge is-success">${escapeHtml(t('status.applied'))}</span>
                </span>
            </div>`;
        toolsHost.appendChild(card);
    });

    syncActivityShellExpandability(elementId);
    syncAssistantMessageShellState(msgEl);
    checkAndTriggerLabelPin();
}

function desktopTaskMarkup(task, language = 'ko') {
    const ko = language === 'ko';
    const labels = ko
        ? {
            pending: '대기',
            in_progress: '진행 중',
            completed: '완료',
            running: '진행 중',
            awaiting_confirmation: '승인 대기',
            paused_by_user: '사용자 일시 중지',
            blocked: '중단',
            cancelled: '취소'
        }
        : {
            pending: 'Pending',
            in_progress: 'In progress',
            completed: 'Complete',
            running: 'In progress',
            awaiting_confirmation: 'Awaiting approval',
            paused_by_user: 'Paused by user',
            blocked: 'Blocked',
            cancelled: 'Cancelled'
        };
    const steps = Array.isArray(task?.steps) ? task.steps : [];
    const done = steps.filter(step => step.status === 'completed').length;
    const isRunning = task?.status === 'running';
    const stopBtn = isRunning && task?.request_id
        ? `<button type="button" class="desktop-task-stop-btn" data-task-abort="${escapeHtml(task.request_id)}">${ko ? '즉시 중단' : 'Stop'}</button>`
        : '';
    const confirm = task?.pending_confirmation;
    const previewUrl = confirm?.preview_url || task?.preview_url || '';
    const previewHtml = previewUrl
        ? `<div class="desktop-task-preview"><img class="desktop-task-preview-img" src="${escapeHtml(previewUrl)}" alt="${ko ? '실시간 화면 프리뷰' : 'Live screen preview'}" loading="lazy" /></div>`
        : '';
    let confirmHtml = '';
    if (confirm && confirm.confirmation_id) {
        const cid = escapeHtml(confirm.confirmation_id);
        const takeover = Boolean(confirm.takeover_recommended);
        const isPaused = task?.status === 'paused_by_user';
        confirmHtml = `<div class="desktop-task-confirm" data-confirmation-id="${cid}">
            <div class="desktop-task-confirm-header">
                <span class="desktop-task-confirm-badge">${ko ? (isPaused ? '사용자 개입 감지' : '승인 필요') : (isPaused ? 'User takeover' : 'Approval required')}</span>
                <strong>${escapeHtml(confirm.action_summary || confirm.tool || '')}</strong>
            </div>
            <p class="desktop-task-confirm-reason">${escapeHtml(confirm.risk_reason || '')}</p>
            <div class="desktop-task-confirm-actions">
                ${!isPaused ? `<button type="button" class="desktop-confirm-btn is-primary" data-confirm-decision="approve" data-confirmation-id="${cid}">${ko ? '승인 후 실행' : 'Approve'}</button>` : ''}
                <button type="button" class="desktop-confirm-btn ${takeover || isPaused ? 'is-primary' : ''}" data-confirm-decision="takeover_done" data-confirmation-id="${cid}">${ko ? '직접 조작 완료 후 계속' : 'Takeover done & resume'}</button>
                ${!isPaused ? `<button type="button" class="desktop-confirm-btn" data-confirm-decision="deny" data-confirmation-id="${cid}">${ko ? '거절' : 'Deny'}</button>` : ''}
                <button type="button" class="desktop-confirm-btn is-danger" data-confirm-decision="abort" data-confirmation-id="${cid}">${ko ? '작업 중단' : 'Abort'}</button>
            </div>
        </div>`;
    }
    return `<div class="desktop-task-heading"><strong>${escapeHtml(task?.goal || (ko ? '작업 계획' : 'Task plan'))}</strong><span class="desktop-task-heading-meta">${done}/${steps.length} · ${escapeHtml(labels[task?.status] || labels.running)}${stopBtn}</span></div>
        ${previewHtml}
        ${confirmHtml}
        <ol>${steps.map(step => `<li><span class="desktop-task-step">${step.status === 'completed' ? '✓' : step.status === 'in_progress' ? '◉' : '○'} ${escapeHtml(step.title || '')}<small>${escapeHtml(labels[step.status] || labels.pending)}</small></span><div class="desktop-task-criterion">${escapeHtml(step.done_when || '')}</div></li>`).join('')}</ol>${task?.status === 'blocked' || task?.status === 'cancelled' ? `<p>${escapeHtml(task.reason || '')}</p>` : ''}`;
}

function renderDesktopTask(elementId, task) {
    if (!task || !Array.isArray(task.steps)) return;
    const message = document.getElementById(elementId) || ensureAssistantMessageElement(elementId);
    const host = message?.querySelector('.assistant-tools');
    if (!host) return;
    let card = host.querySelector('.desktop-task-card');
    if (!card) {
        card = document.createElement('section');
        card.className = 'desktop-task-card';
        card.addEventListener('click', async (event) => {
            const previewImg = event.target.closest('.desktop-task-preview-img');
            if (previewImg) {
                previewImg.classList.toggle('is-expanded');
                return;
            }
            const stopBtn = event.target.closest('[data-task-abort]');
            if (stopBtn) {
                const requestId = stopBtn.getAttribute('data-task-abort');
                stopBtn.disabled = true;
                try {
                    await fetch('/api/computer/control', buildSessionFetchOptions({
                        method: 'POST',
                        headers: { 'Content-Type': 'application/json' },
                        body: JSON.stringify({ request_id: requestId, action: 'abort' })
                    }));
                } catch (_) {
                    stopBtn.disabled = false;
                }
                return;
            }
            const confirmBtn = event.target.closest('[data-confirm-decision]');
            if (confirmBtn) {
                const confirmationId = confirmBtn.getAttribute('data-confirmation-id');
                const decision = confirmBtn.getAttribute('data-confirm-decision');
                const box = confirmBtn.closest('.desktop-task-confirm');
                if (box) {
                    box.querySelectorAll('button').forEach(btn => { btn.disabled = true; });
                }
                try {
                    await fetch('/api/computer/confirm', buildSessionFetchOptions({
                        method: 'POST',
                        headers: { 'Content-Type': 'application/json' },
                        body: JSON.stringify({ confirmation_id: confirmationId, decision })
                    }));
                } catch (_) {
                    if (box) {
                        box.querySelectorAll('button').forEach(btn => { btn.disabled = false; });
                    }
                }
            }
        });
        host.prepend(card);
    }
    card.innerHTML = desktopTaskMarkup(task, config.language || 'ko');
    syncAssistantMessageShellState(message);
}

function getActiveToolCard(elementId) {
    const { msgEl } = getAssistantMessageParts(elementId);
    if (!msgEl || !msgEl.dataset.activeToolCard) return null;
    return document.getElementById(msgEl.dataset.activeToolCard);
}

function setToolCardState(elementId, state, summary = '', args = null, toolName = '', replaceArguments = false) {
    let card = getActiveToolCard(elementId);
    if (!card && state === 'running') {
        card = ensureToolCard(elementId, toolName || 'Tool');
    }
    if (!card) return;

    const titleEl = card.querySelector('.reasoning-title');
    const headerGroupEl = card.querySelector('.tool-header-group');
    const nameEl = card.querySelector('.tool-header-name');
    const summaryEl = card.querySelector('.tool-header-status');
    const queryEl = card.querySelector('.tool-card-query');
    const historyEl = card.querySelector('.tool-card-history');
    const activeToolName = toolName || card.dataset.toolName || 'Tool';
    const previewText = extractToolPreview(args, summary, activeToolName);
    const lastPreviewText = card.dataset.lastPreviewText || '';
    const shouldKeepExpanded = card.dataset.userExpanded === 'true';

    card.classList.remove('is-running', 'is-success', 'is-failure');
    if (state === 'failure') {
        card.classList.add('is-failure');
        if (shouldKeepExpanded) {
            card.dataset.collapsed = 'false';
            card.classList.remove('collapsed');
        } else {
            card.dataset.collapsed = 'true';
            card.classList.add('collapsed');
        }
    } else if (state === 'success') {
        card.classList.add('is-success');
        if (shouldKeepExpanded) {
            card.dataset.collapsed = 'false';
            card.classList.remove('collapsed');
        } else {
            card.dataset.collapsed = 'true';
            card.classList.add('collapsed');
        }
    } else {
        card.classList.add('is-running');
        if (shouldKeepExpanded) {
            card.dataset.collapsed = 'false';
            card.classList.remove('collapsed');
        } else {
            card.dataset.collapsed = 'true';
            card.classList.add('collapsed');
        }
    }

    if (titleEl) {
        titleEl.textContent = 'Tool';
    }
    if (nameEl) {
        nameEl.textContent = formatToolDisplayName(activeToolName);
    }
    card.dataset.toolName = activeToolName;
    if (previewText) {
        card.dataset.lastPreviewText = previewText;
    }

    if (summaryEl) {
        let statusLabel = t('status.done');
        if (state === 'running') statusLabel = previewText || lastPreviewText || t('status.running');
        else if (state === 'failure') statusLabel = summary || t('status.failed');
        else if (summary && !isToolExecutionFinishedSummary(summary)) statusLabel = summary;
        summaryEl.textContent = statusLabel;
        summaryEl.classList.remove('is-running', 'is-success', 'is-failure');
        summaryEl.classList.add('card-status-badge', state === 'running' ? 'is-running' : (state === 'failure' ? 'is-failure' : 'is-success'));
        summaryEl.classList.toggle('is-query-preview', state === 'running' && !!(previewText || lastPreviewText));
        summaryEl.title = state === 'running' && (previewText || lastPreviewText) ? (previewText || lastPreviewText) : statusLabel;
    }
    if (headerGroupEl) {
        headerGroupEl.classList.toggle('is-live', state === 'running');
    }

    if (state === 'running' && replaceArguments && Array.isArray(card._history)) {
        while (card._history.length > 0 && card._history[card._history.length - 1]?.tool !== 'Web Source') {
            card._history.pop();
        }
    }
    if (state === 'running' && (previewText || activeToolName)) {
        appendToolHistory(card, activeToolName, previewText, args);
    }

    if (queryEl) {
        const detailText = previewText || (state === 'failure' ? summary : '');
        queryEl.hidden = !detailText || state !== 'running';
        queryEl.textContent = detailText || '';
    }
    renderToolHistory(card, historyEl, state);
    syncAssistantMessageShellState(card.closest('.message.assistant'));

    // Explicitly refresh send button to ensure Stop icon is visible during tool use
    updateSendButtonStateCore();
}

function extractToolPreview(args, summary = '', toolName = '') {
    const normalizedTool = String(toolName || '').trim().toLowerCase();

    if (normalizedTool === 'get_current_time') {
        return t('tool.currentTimeChecked');
    }
    if (normalizedTool === 'get_current_location') {
        return t('tool.currentLocationChecked');
    }

    if (args && typeof args === 'object') {
        const detail = formatToolPreviewFromObject(args, normalizedTool);
        if (detail) return detail;
    }

    if (typeof args === 'string' && args.trim()) {
        if (normalizedTool === 'get_current_time' && args.trim() === '{}') {
            return t('tool.currentTimeChecked');
        }
        if (normalizedTool === 'get_current_location' && args.trim() === '{}') {
            return t('tool.currentLocationChecked');
        }
        return args.trim();
    }

    if (summary && !/^running$/i.test(summary.trim()) && !isToolExecutionFinishedSummary(summary.trim())) {
        return summary.trim();
    }

    return '';
}

function formatToolPreviewFromObject(args, normalizedTool) {
    const queryLike = extractToolObjectValue(args, ['query', 'keyword', 'title', 'input', 'prompt', 'text']);
    const url = extractToolObjectValue(args, ['url']);
    const sourceID = extractToolObjectValue(args, ['source_id']);
    const command = extractToolObjectValue(args, ['command']);
    const memoryID = extractToolObjectValue(args, ['memory_id']);

    switch (normalizedTool) {
        case 'search_web':
        case 'namu_wiki':
        case 'naver_search':
            if (queryLike) return t('tool.searchQuery').replace('{value}', queryLike);
            break;
        case 'read_web_page':
            if (url) return t('tool.openUrl').replace('{value}', url);
            break;
        case 'read_buffered_source':
            if (queryLike) return t('tool.readBufferedSource').replace('{value}', queryLike);
            if (sourceID) return t('tool.readBufferedSource').replace('{value}', sourceID);
            break;
        case 'search_memory':
            if (queryLike) return t('tool.searchMemory').replace('{value}', queryLike);
            break;
        case 'read_memory':
            if (memoryID) return t('tool.readMemory').replace('{value}', memoryID);
            break;
        case 'delete_memory':
            if (memoryID) return t('tool.deleteMemory').replace('{value}', memoryID);
            break;
        case 'execute_command':
            if (command) return t('tool.executeCommand').replace('{value}', command);
            break;
        case 'get_current_location':
            return t('tool.currentLocationChecked');
        case 'get_current_time':
            return t('tool.currentTimeChecked');
        case 'read_skill': {
            const ns = extractToolObjectValue(args, ['namespace']);
            if (ns) return ns;
            break;
        }
        case 'create_user_skill': {
            const skillID = extractToolObjectValue(args, ['skill_id']);
            if (skillID) return `user:${skillID}`;
            break;
        }
    }

    const candidateKeys = ['query', 'url', 'text', 'prompt', 'input', 'title'];
    for (const key of candidateKeys) {
        const value = args[key];
        if (typeof value === 'string' && value.trim()) {
            return value.trim();
        }
    }

    const compactJson = stringifyToolArgs(args);
    if (compactJson && compactJson !== '{}') {
        return compactJson;
    }
    return '';
}

function extractToolObjectValue(args, keys) {
    for (const key of keys) {
        const value = args?.[key];
        if (typeof value === 'string' && value.trim()) {
            return value.trim();
        }
        if (typeof value === 'number' && Number.isFinite(value)) {
            return String(value);
        }
    }
    return '';
}

function stringifyToolArgs(args) {
    try {
        const json = JSON.stringify(args);
        if (!json) return '';
        if (json.length <= 220) return json;
        return `${json.slice(0, 220)}...`;
    } catch (_) {
        return '';
    }
}

function formatToolDisplayName(toolName = '') {
    const cleaned = String(toolName || '').trim();
    if (!cleaned) return t('tool.fallbackName');

    const normalized = cleaned.toLowerCase();
    const knownLabels = {
        get_current_time: 'Get Current Time',
        get_current_location: 'Get Current Location',
        execute_command: 'Execute Command',
        computer_observe: 'Observe Screen',
        computer_list_apps: 'List Applications',
        computer_launch_app: 'Launch Application',
        computer_switch_app: 'Switch Application',
        computer_click: 'Click',
        computer_type: 'Type Text',
        computer_key: 'Press Key',
        computer_scroll: 'Scroll',
        search_web: 'Search Web',
        search_web_multi: 'Search Web',
        web_source: 'Web Source',
        namu_wiki: 'Namu Wiki',
        naver_search: 'Naver Search',
        read_web_page: 'Read Web Page',
        read_buffered_source: 'Read Buffered Source',
        search_memory: 'Search Memory',
        read_memory: 'Read Memory',
        delete_memory: 'Delete Memory',
        list_skills: 'List Skills',
        read_skill: 'Read Skill',
        create_user_skill: 'Create User Skill',
        attach_image: 'Attach Image',
        show_file_in_chat: 'Show File in Chat'
    };
    if (knownLabels[normalized]) {
        return knownLabels[normalized];
    }

    return cleaned
        .replace(/[_-]+/g, ' ')
        .replace(/\s+/g, ' ')
        .replace(/\b\w/g, char => char.toUpperCase());
}

function appendToolHistory(card, toolName, previewText, args) {
    if (!card) return;
    if (!Array.isArray(card._history)) card._history = [];

    const normalizedTool = String(toolName || '').trim().toLowerCase();
    if (normalizedTool === 'search_web_multi' && Array.isArray(args?.queries)) {
        args.queries.forEach(query => {
            const detail = String(query || '').trim();
            if (detail) appendToolHistory(card, 'search_web', t('tool.searchQuery').replace('{value}', detail), { query: detail });
        });
        return;
    }

    const displayTool = formatToolDisplayName(toolName);
    const detail = (previewText || extractToolPreview(args, '', toolName) || '').trim();
    if (!detail) return;
    const signature = `${displayTool}::${detail}`;
    const last = card._history[card._history.length - 1];
    if (last && last.signature === signature) return;

    card._history.push({
        signature,
        tool: displayTool,
        detail
    });
}

function formatSourceHostname(rawUrl) {
    try {
        return new URL(rawUrl).hostname.replace(/^www\./i, '');
    } catch {
        return '';
    }
}

function renderAssistantSourcesCard(targetElOrId, sources, options = {}) {
    const msgEl = typeof targetElOrId === 'string'
        ? document.getElementById(targetElOrId)
        : targetElOrId;
    if (!msgEl) return;
    let host = msgEl.querySelector('.assistant-sources');
    if (!host) {
        const sections = msgEl.querySelector('.assistant-sections');
        if (!sections) return;
        host = document.createElement('div');
        host.className = 'assistant-sources';
        sections.appendChild(host);
    }

    const incoming = Array.isArray(sources) ? sources : [];
    const existing = options.merge && Array.isArray(msgEl._assistantSources) ? msgEl._assistantSources : [];
    const seen = new Set();
    const merged = [];
    [...existing, ...incoming].forEach((item) => {
        const url = String(item?.url || '').trim();
        if (!url || !/^https?:\/\//i.test(url)) return;
        const key = url.toLowerCase();
        if (seen.has(key)) return;
        seen.add(key);
        const title = String(item?.title || '').trim() || url;
        merged.push({ title, url });
    });

    msgEl._assistantSources = merged;
    if (merged.length === 0) {
        host.innerHTML = '';
        return;
    }

    let card = host.querySelector('.sources-status-card');
    const wasExpanded = card && (card.dataset.userExpanded === 'true' || !card.classList.contains('collapsed'));
    if (!card) {
        card = document.createElement('section');
        card.className = 'tool-status-card sources-status-card collapsed';
        card.dataset.collapsed = 'true';
        host.appendChild(card);
    }

    const signature = merged.map((s) => `${s.title}|${s.url}`).join('\n');
    if (card.dataset.sourcesSignature === signature) return;
    card.dataset.sourcesSignature = signature;

    const label = t('sources.label');
    const countText = t('sources.count').replace('{count}', String(merged.length));
    const itemsHtml = merged.map((item) => {
        const hostName = formatSourceHostname(item.url);
        return `
            <li class="sources-card-item">
                <a class="sources-card-link" href="${escapeAttr(item.url)}" target="_blank" rel="noopener noreferrer">
                    <span class="sources-card-title">${escapeHtml(item.title)}</span>
                    ${hostName ? `<span class="sources-card-domain">${escapeHtml(hostName)}</span>` : ''}
                </a>
            </li>`;
    }).join('');

    card.innerHTML = `
        <button type="button" class="reasoning-header tool-strip-header sources-strip-header" onclick="toggleReasoningCard(this)">
            <span class="material-icons-round sources-strip-icon" aria-hidden="true">public</span>
            <span class="sources-strip-label">${escapeHtml(label)}</span>
            <span class="sources-strip-count">${escapeHtml(countText)}</span>
            <span class="sources-strip-chevron material-icons-round" aria-hidden="true">expand_more</span>
        </button>
        <div class="tool-card-body sources-card-body"></div>`;

    const sourcesBody = card.querySelector('.sources-card-body');
    if (sourcesBody) {
        const citationGrid = window.DKSTCards?.renderCitationGrid?.(merged, { t });
        if (citationGrid) {
            sourcesBody.appendChild(citationGrid);
        } else {
            sourcesBody.innerHTML = `<ul class="sources-card-list">${itemsHtml}</ul>`;
        }
    }

    if (wasExpanded) {
        card.classList.remove('collapsed');
        card.dataset.collapsed = 'false';
        card.dataset.userExpanded = 'true';
    } else {
        card.classList.add('collapsed');
        card.dataset.collapsed = 'true';
    }
}

function appendToolEvidenceHistory(elementId, evidence) {
    if (!Array.isArray(evidence) || evidence.length === 0) return;
    const card = getActiveToolCard(elementId);
    if (!card) return;
    evidence.forEach(item => {
        const title = String(item?.title || '').trim();
        const url = String(item?.url || '').trim();
        if (!url) return;
        appendToolHistory(card, 'web_source', title ? `${title} — ${url}` : url, null);
    });
}

function getWebEvidenceSummary(elementId) {
    const card = getActiveToolCard(elementId);
    const history = Array.isArray(card?._history) ? card._history : [];
    const searches = history.filter(entry => ['Search Web', 'Naver Search'].includes(formatToolDisplayName(entry?.tool || ''))).length;
    const sources = history.filter(entry => formatToolDisplayName(entry?.tool || '') === 'Web Source').length;
    if (searches === 0 || sources === 0) return '';
    return t('tool.webEvidenceSummary')
        .replace('{searches}', String(searches))
        .replace('{sources}', String(sources));
}

function renderToolHistory(card, historyEl, state) {
    if (!historyEl || !card) return;
    const history = Array.isArray(card._history) ? card._history : [];

    if (history.length === 0) {
        historyEl.hidden = true;
        historyEl.innerHTML = '';
        return;
    }

    historyEl.hidden = false;
    const renderedCount = Number(card.dataset.renderedHistoryCount || 0);

    if (renderedCount > history.length || renderedCount === 0) {
        historyEl.innerHTML = history.map((entry, index) => `
            <div class="tool-history-item">
                <div class="tool-history-title">${escapeHtml(`${index + 1}. ${formatToolDisplayName(entry.tool)}`)}</div>
                <div class="tool-history-detail">${escapeHtml(entry.detail || t('tool.noQueryDetails'))}</div>
            </div>
        `).join('');
    } else if (history.length > renderedCount) {
        const fragment = document.createDocumentFragment();
        history.slice(renderedCount).forEach((entry, index) => {
            const item = document.createElement('div');
            item.className = 'tool-history-item is-new';
            item.innerHTML = `
                <div class="tool-history-title">${escapeHtml(`${renderedCount + index + 1}. ${formatToolDisplayName(entry.tool)}`)}</div>
                <div class="tool-history-detail">${escapeHtml(entry.detail || t('tool.noQueryDetails'))}</div>
            `;
            fragment.appendChild(item);
            requestAnimationFrame(() => item.classList.remove('is-new'));
        });
        historyEl.appendChild(fragment);
    }

    card.dataset.renderedHistoryCount = String(history.length);
}

// New helper functions
// New helper functions
async function saveMessageTurn(btn) {
    if (btn?.dataset?.saving === 'true') return;
    triggerHaptic('error');
    const turnData = getTurnDataFromAssistantButton(btn);
    if (!turnData) {
        console.warn('[SavedTurn] saveMessageTurn aborted because turnData is missing');
        showToast(t('library.saveFailed'), true);
        return;
    }
    if (btn) {
        btn.dataset.saving = 'true';
        btn.disabled = true;
    }
    try {
        await saveTurn(turnData.promptText, turnData.responseText);
    } finally {
        if (btn) {
            delete btn.dataset.saving;
            btn.disabled = false;
        }
    }
}

async function copyMessage(btn) {
    const bubble = btn.closest('.message-inner').querySelector('.markdown-body');
    if (!bubble) return;

    // Get text content (try to get clean text without HTML if possible, or just innerText)
    const text = bubble.innerText;
    try {
        await navigator.clipboard.writeText(text);
        triggerHaptic('success');
        showToast(t('clipboard.copied'));
    } catch (err) {
        console.warn('Clipboard API failed, trying fallback', err);
        fallbackCopyTextToClipboard(text);
    }
}

function fallbackCopyTextToClipboard(text) {
    var textArea = document.createElement("textarea");
    textArea.value = text;

    // Avoid scrolling to bottom
    textArea.style.top = "0";
    textArea.style.left = "0";
    textArea.style.position = "fixed";

    document.body.appendChild(textArea);
    textArea.focus();
    textArea.select();

    try {
        var successful = document.execCommand('copy');
        if (successful) {
            triggerHaptic('success');
            showToast(t('clipboard.copied'));
        } else {
            showToast(t('clipboard.copyFailed'), true);
        }
    } catch (err) {
        console.error('Fallback: Oops, unable to copy', err);
        showToast(t('clipboard.copyFailed'), true);
    }
    document.body.removeChild(textArea);
}

function showToast(message, isError = false) {
    let toast = document.getElementById('toast-notification');
    if (!toast) {
        toast = document.createElement('div');
        toast.id = 'toast-notification';
        toast.className = 'toast';
        document.body.appendChild(toast);
    }

    const icon = isError ? 'warning' : 'info';
    const color = isError ? 'var(--danger-color)' : 'var(--success-color)';

    toast.innerHTML = `
        <span class="material-icons-round" style="color: ${color}">${icon}</span>
        <span>${message}</span>
    `;
    toast.style.bottom = `${getToastBottomOffset()}px`;

    // Trigger reflow
    void toast.offsetWidth;

    toast.classList.add('show');

    // Hide after 3s
    if (toast.timeoutId) clearTimeout(toast.timeoutId);
    toast.timeoutId = setTimeout(() => {
        toast.classList.remove('show');
    }, 3000);
}

function speakMessageFromBtn(btn) {
    return ttsController.speakMessageFromBtn(btn);
}

function getToastBottomOffset() {
    if (!inputArea) return 20;
    const rect = inputArea.getBoundingClientRect();
    return Math.max(20, window.innerHeight - rect.top + 16);
}

/**
 * Stop all audio playback and clear queues
 */
function stopAllAudio() {
    return ttsController.stopAllAudio();
}

// Show/Hide Reasoning Status Helper with Streaming Support
function showReasoningStatus(elementId, text, isFinal = false, elapsedOverrideMs = null) {
    if (config.hideThink) return;

    const card = ensureReasoningCard(elementId);
    if (!card) return;

    const metaEl = card.querySelector('.section-meta');
    const titleEl = card.querySelector('.reasoning-title');
    const bodyEl = card.querySelector('.reasoning-body');
    if (!bodyEl) return;

    const parsedOverride = parseFiniteMs(elapsedOverrideMs);
    if (parsedOverride !== null) {
        anchorElapsedMs(card, parsedOverride);
    } else if (!card.dataset.baseSyncedAt || card.dataset.finalized === 'true') {
        const baseAcc = Math.max(0, Number(card.dataset.accumulatedDurationMs || card.dataset.durationMs || 0));
        anchorElapsedMs(card, baseAcc, Date.now());
    }
    const durationMs = getAnchoredElapsedMs(card);

    if (isFinal) {
        finalizeReasoningStatus(elementId, 'done', '', parsedOverride !== null ? parsedOverride : durationMs);
        return;
    }

    let cleanText = (text || '')
        .replace(/<think>/g, '')
        .replace(/<\/think>/g, '')
        .trim();

    if (!cleanText) {
        cleanText = 'Thinking...';
    }

    const MAX_DISPLAY_LENGTH = 2400;
    if (cleanText.length > MAX_DISPLAY_LENGTH) {
        cleanText = '...\n' + cleanText.slice(-MAX_DISPLAY_LENGTH);
    }

    const shouldKeepExpanded = card.dataset.userExpanded === 'true';
    if (shouldKeepExpanded) {
        card.dataset.collapsed = 'false';
        card.classList.remove('collapsed');
    } else {
        card.dataset.collapsed = 'true';
        card.classList.add('collapsed');
    }
    card.dataset.finalized = 'false';
    card.classList.remove('completed', 'failed');
    if (metaEl) {
        metaEl.textContent = t('status.live');
        metaEl.classList.remove('is-success', 'is-failure');
        metaEl.classList.add('card-status-badge', 'is-running');
    }
    if (titleEl) {
        titleEl.classList.add('is-live');
        titleEl.textContent = formatThoughtDuration(durationMs, { live: true });
        if (text && text.trim()) checkAndTriggerLabelPin();
    }
    ensureActivityLiveTimer();
    bodyEl.textContent = cleanText;
    syncActivityShellExpandability(elementId);
    syncAssistantMessageShellState(card.closest('.message.assistant'));

    // Refresh send button during active reasoning
    updateSendButtonStateCore();
}

function finalizeReasoningStatus(elementId, outcome = 'done', detail = '', durationOverrideMs = null) {
    if (config.hideThink) return;

    const card = ensureReasoningCard(elementId);
    if (!card) return;

    const metaEl = card.querySelector('.section-meta');
    const titleEl = card.querySelector('.reasoning-title');
    const bodyEl = card.querySelector('.reasoning-body');
    const parsedOverride = parseFiniteMs(durationOverrideMs);
    let durationMs;
    if (parsedOverride !== null) {
        durationMs = parsedOverride;
    } else if (card.dataset.finalized === 'true' && Number.isFinite(Number(card.dataset.durationMs))) {
        durationMs = Math.max(0, Number(card.dataset.durationMs));
    } else {
        durationMs = getAnchoredElapsedMs(card);
    }
    const shouldKeepExpanded = card.dataset.userExpanded === 'true';

    card.classList.remove('completed', 'failed');
    card.classList.add(outcome === 'failed' ? 'failed' : 'completed');
    if (shouldKeepExpanded) {
        card.dataset.collapsed = 'false';
        card.classList.remove('collapsed');
    } else {
        card.dataset.collapsed = 'true';
        card.classList.add('collapsed');
    }
    card.dataset.finalized = 'true';
    card.dataset.durationMs = String(durationMs);
    card.dataset.accumulatedDurationMs = String(durationMs);
    anchorElapsedMs(card, durationMs);
    card.dataset.startedAt = String(Date.now());

    if (metaEl) {
        if (outcome === 'failed') metaEl.textContent = t('status.failed');
        else if (outcome === 'stopped') metaEl.textContent = t('status.stopped');
        else metaEl.textContent = t('status.done');
        metaEl.classList.remove('is-running', 'is-success', 'is-failure');
        metaEl.classList.add('card-status-badge', (outcome === 'failed' || outcome === 'stopped') ? 'is-failure' : 'is-success');
    }

    if (titleEl) {
        titleEl.classList.remove('is-live');
        if (outcome === 'failed') titleEl.textContent = t('status.failed');
        else if (outcome === 'stopped') titleEl.textContent = t('status.stopped');
        else titleEl.textContent = formatThoughtDuration(durationMs);
    }

    if (bodyEl) {
        let cleanText = (detail || '').replace(/<think>/g, '').replace(/<\/think>/g, '').trim();
        if (!cleanText) {
            cleanText = (AppState.session.replay.reasoningBuffers.get(elementId) || '').replace(/<think>/g, '').replace(/<\/think>/g, '').trim();
        }
        if (cleanText) {
            bodyEl.textContent = cleanText;
        }
    }
    syncActivityShellExpandability(elementId);
    syncAssistantMessageShellState(card.closest('.message.assistant'));

    // Refresh send button when reasoning ends
    updateSendButtonStateCore();
}

function finalizeAssistantStatusCards(elementId, outcome = 'done', detail = '') {
    if (!elementId) return;

    const runningToolCards = getRunningToolCards(elementId);
    if (runningToolCards.length > 0) {
        runningToolCards.forEach((card) => {
            finalizeToolCard(card, outcome, detail);
        });
    }

    const parts = getAssistantMessageParts(elementId);
    const reasoningCard = parts.reasoningHost?.querySelector('.reasoning-status');
    if (reasoningCard && reasoningCard.querySelector('.reasoning-title')?.classList.contains('is-live')) {
        const storedDuration = Number(reasoningCard.dataset.durationMs || reasoningCard.dataset.accumulatedDurationMs || 0);
        finalizeReasoningStatus(
            elementId,
            outcome,
            detail,
            Number.isFinite(storedDuration) && storedDuration > 0 ? storedDuration : null
        );
    }

    if (parts.activityShell && parts.activityShell.classList.contains('is-live')) {
        finalizeActivityShell(elementId, { outcome });
    } else if (parts.activityShell) {
        syncActivityShellExpandability(elementId);
    }

    // Comprehensive refresh on finalization
    updateSendButtonStateCore();
}

function renderInitialAssistantMarkdown(text) {
    const rendered = buildRenderedMarkdownState(text || '');
    if (!rendered.normalized.trim()) {
        return '<div class="markdown-committed"></div><div class="markdown-pending"></div>';
    }
    return `
        <div class="markdown-committed">${rendered.html}</div>
        <div class="markdown-pending"></div>
    `;
}

function ensureStreamingMarkdownHosts(bubble) {
    if (!bubble) return {};

    let markdownBody = bubble.querySelector('.markdown-body');
    if (!markdownBody) {
        markdownBody = document.createElement('div');
        markdownBody.className = 'markdown-body';
        bubble.prepend(markdownBody);
    }

    let committedHost = markdownBody.querySelector('.markdown-committed');
    let pendingHost = markdownBody.querySelector('.markdown-pending');
    if (!committedHost || !pendingHost) {
        const existingHtml = markdownBody.innerHTML;
        markdownBody.innerHTML = `
            <div class="markdown-committed">${existingHtml}</div>
            <div class="markdown-pending"></div>
        `;
        committedHost = markdownBody.querySelector('.markdown-committed');
        pendingHost = markdownBody.querySelector('.markdown-pending');
    }

    return { markdownBody, committedHost, pendingHost };
}

function renderStreamingPreviewIntoHost(host, text) {
    if (!host) return;
    const normalized = String(text || '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
    host.dataset.markdownSource = normalized;
    host.classList.toggle('is-stream-preview', !!normalized.trim());
    host.textContent = normalized;
}

function getMarkdownRenderMode() {
    const mode = String(config.markdownRenderMode || 'balanced').trim();
    if (mode === 'fast' || mode === 'final') return mode;
    return 'balanced';
}

const MERMAID_CODE_LANGUAGE_RE = /(?:^|\s)(?:language-)?(?:mermaid|mmd)(?:\s|$)/i;
let mermaidRenderSequence = 0;

function isMermaidCodeBlock(block) {
    if (!block) return false;
    const className = `${block.className || ''} ${block.parentElement?.className || ''}`;
    return MERMAID_CODE_LANGUAGE_RE.test(className);
}

function highlightMarkdownBlocks(container) {
    if (!container) return;
    const hljs = window.hljs;
    if (!hljs?.highlightElement) return;
    container.querySelectorAll('pre code').forEach((block) => {
        if (isMermaidCodeBlock(block)) return;
        hljs.highlightElement(block);
        block.dataset.highlighted = 'true';
    });
}

function getMermaidRenderer() {
    if (window.mermaid?.render) return Promise.resolve(window.mermaid);
    if (window.mermaidReady?.then) return window.mermaidReady;
    return Promise.resolve(null);
}

function getMermaidHostBatch(host) {
    if (!host) return '';
    const nextBatch = `${Date.now()}-${++mermaidRenderSequence}`;
    host.dataset.mermaidRenderBatch = nextBatch;
    return nextBatch;
}

function isMermaidRenderCurrent(wrapper, batchId) {
    if (!wrapper?.isConnected) return false;
    const host = wrapper.closest('.markdown-committed, .markdown-pending, #saved-turn-modal-response');
    return !!host && host.dataset.mermaidRenderBatch === batchId;
}

function renderMermaidFallback(wrapper, source, error) {
    if (!wrapper) return;
    wrapper.classList.remove('is-loading', 'is-rendered');
    wrapper.classList.add('is-error');
    wrapper.innerHTML = '';

    const status = document.createElement('div');
    status.className = 'mermaid-diagram-status';
    status.textContent = error?.code === 'MERMAID_INVALID_SYNTAX'
        ? t('mermaid.invalidSyntax')
        : t('mermaid.renderFailed');

    const pre = document.createElement('pre');
    const code = document.createElement('code');
    code.className = 'language-mermaid';
    code.textContent = source || '';
    pre.appendChild(code);
    wrapper.append(status, pre);
}

function createMermaidRenderSandbox(wrapper) {
    const sandbox = document.createElement('div');
    sandbox.className = 'mermaid-render-sandbox';
    sandbox.setAttribute('aria-hidden', 'true');
    wrapper.appendChild(sandbox);
    return sandbox;
}

function cleanupMermaidRenderArtifacts(renderId, sandbox) {
    sandbox?.remove();
    if (!renderId) return;
    // Mermaid creates these temporary nodes when a render fails before its own
    // cleanup completes. Remove only artifacts belonging to this render.
    [renderId, `d${renderId}`].forEach((id) => {
        const artifact = document.getElementById(id);
        if (artifact && !artifact.closest('iframe')) artifact.remove();
    });
}

function buildMermaidFrameHtml(svgHtml) {
    const sanitizedSvg = sanitizeRenderedMarkdownHtml(svgHtml || '');
    const frameTextColor = document.documentElement.dataset.theme === 'light' ? '#1f2937' : '#d7deea';
    return `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<style>
html, body {
  margin: 0;
  padding: 0;
  background: transparent;
  color: ${frameTextColor};
  overflow: hidden;
}
svg {
  display: block;
  width: 100%;
  height: auto;
  max-width: 100%;
}
</style>
</head>
<body>${sanitizedSvg}</body>
</html>`;
}

function getMermaidSvgAspectRatio(svgHtml) {
    try {
        const parsed = new DOMParser().parseFromString(String(svgHtml || ''), 'image/svg+xml');
        const svg = parsed.documentElement?.localName === 'svg'
            ? parsed.documentElement
            : parsed.querySelector('svg');
        if (!svg) return null;

        const viewBox = String(svg.getAttribute('viewBox') || '')
            .trim()
            .split(/[\s,]+/)
            .map(Number);
        if (viewBox.length === 4 && viewBox.every(Number.isFinite) && viewBox[2] > 0 && viewBox[3] > 0) {
            const maxWidth = Number.parseFloat(svg.style?.maxWidth || '');
            return {
                width: viewBox[2],
                height: viewBox[3],
                maxWidth: Number.isFinite(maxWidth) && maxWidth > 0 ? maxWidth : null,
            };
        }

        const width = Number.parseFloat(svg.getAttribute('width'));
        const height = Number.parseFloat(svg.getAttribute('height'));
        if (Number.isFinite(width) && width > 0 && Number.isFinite(height) && height > 0) {
            return { width, height };
        }
    } catch (error) {
        console.warn('[Mermaid] Could not determine SVG dimensions.', error);
    }
    return null;
}

function keepMermaidFrameHeightInSync(frame, wrapper, dimensions) {
    if (!frame || !wrapper || !dimensions) return;
    let lastWidth = 0;

    const resize = () => {
        if (!frame.isConnected) {
            frame._mermaidResizeObserver?.disconnect();
            return;
        }
        const availableWidth = frame.getBoundingClientRect().width;
        if (!Number.isFinite(availableWidth) || availableWidth <= 0 || Math.abs(availableWidth - lastWidth) < 0.5) return;
        lastWidth = availableWidth;

        const renderedWidth = dimensions.maxWidth
            ? Math.min(availableWidth, dimensions.maxWidth)
            : availableWidth;
        const renderedHeight = Math.ceil(renderedWidth * dimensions.height / dimensions.width);
        frame.style.height = `${Math.max(1, renderedHeight)}px`;
    };

    resize();
    requestAnimationFrame(resize);
    if (typeof ResizeObserver === 'function') {
        frame._mermaidResizeObserver = new ResizeObserver(resize);
        frame._mermaidResizeObserver.observe(wrapper);
    }
}

function closeMermaidDiagramModal() {
    const modal = document.getElementById('mermaid-diagram-modal');
    const body = document.getElementById('mermaid-diagram-modal-body');
    const frame = body?.querySelector('.mermaid-diagram-frame');
    frame?._mermaidResizeObserver?.disconnect();
    if (body) body.innerHTML = '';
    modal?.classList.remove('active');
}

function openMermaidDiagramModal(svgHtml) {
    const modal = document.getElementById('mermaid-diagram-modal');
    const body = document.getElementById('mermaid-diagram-modal-body');
    if (!modal || !body) return;

    writeMermaidFrame(body, svgHtml, { autoHeight: true, showExpandButton: false });
    modal.classList.add('active');
    modal.querySelector('.modal-close')?.focus({ preventScroll: true });
}

function createMermaidExpandButton(svgHtml) {
    const button = document.createElement('button');
    const label = t('mermaid.expand');
    button.type = 'button';
    button.className = 'mermaid-expand-btn';
    button.title = label;
    button.setAttribute('aria-label', label);

    const icon = document.createElement('span');
    icon.className = 'material-icons-round';
    icon.setAttribute('aria-hidden', 'true');
    icon.textContent = 'open_in_full';
    button.appendChild(icon);
    button.addEventListener('click', (event) => {
        event.preventDefault();
        event.stopPropagation();
        openMermaidDiagramModal(svgHtml);
    });
    return button;
}

function writeMermaidFrame(wrapper, svgHtml, options = {}) {
    wrapper.innerHTML = '';
    const autoHeight = options.autoHeight === true;
    const showExpandButton = options.showExpandButton !== false;

    const frame = document.createElement('iframe');
    frame.className = 'mermaid-diagram-frame';
    frame.setAttribute('title', 'Mermaid diagram');
    frame.setAttribute('sandbox', '');
    frame.setAttribute('loading', 'lazy');
    const aspectRatio = getMermaidSvgAspectRatio(svgHtml);
    if (autoHeight && aspectRatio) {
        frame.classList.add('is-auto-height');
    }
    frame.srcdoc = buildMermaidFrameHtml(svgHtml);
    if (showExpandButton) wrapper.appendChild(createMermaidExpandButton(svgHtml));
    wrapper.appendChild(frame);
    if (autoHeight) keepMermaidFrameHeightInSync(frame, wrapper, aspectRatio);
}

async function renderMermaidDiagram(wrapper, source, batchId, index) {
    let renderId = '';
    let renderSandbox = null;
    try {
        const mermaid = await getMermaidRenderer();
        if (!mermaid?.render) {
            throw new Error('Mermaid renderer is unavailable.');
        }
        if (!isMermaidRenderCurrent(wrapper, batchId)) return;

        if (typeof mermaid.parse === 'function') {
            const valid = await mermaid.parse(source, { suppressErrors: true });
            if (valid === false) {
                const syntaxError = new Error('Invalid Mermaid syntax.');
                syntaxError.code = 'MERMAID_INVALID_SYNTAX';
                throw syntaxError;
            }
        }
        if (!isMermaidRenderCurrent(wrapper, batchId)) return;

        renderId = `dkst-mermaid-${Date.now()}-${++mermaidRenderSequence}-${index}`;
        renderSandbox = createMermaidRenderSandbox(wrapper);
        const rendered = await mermaid.render(renderId, source, renderSandbox);
        if (!isMermaidRenderCurrent(wrapper, batchId)) return;
        if (!String(rendered?.svg || '').trim()) {
            throw new Error('Mermaid returned an empty diagram.');
        }

        writeMermaidFrame(wrapper, rendered?.svg || '');
        wrapper.classList.remove('is-loading', 'is-error');
        wrapper.classList.add('is-rendered');
    } catch (error) {
        console.warn('[Mermaid] Render failed.', error);
        if (isMermaidRenderCurrent(wrapper, batchId)) {
            renderMermaidFallback(wrapper, source, error);
        }
    } finally {
        cleanupMermaidRenderArtifacts(renderId, renderSandbox);
    }
}

function renderMermaidDiagramsInHost(host) {
    if (!host) return;
    const blocks = Array.from(host.querySelectorAll('pre code')).filter(isMermaidCodeBlock);
    if (blocks.length === 0) return;

    const batchId = getMermaidHostBatch(host);
    blocks.forEach((block, index) => {
        const source = String(block.textContent || '').trim();
        const pre = block.closest('pre');
        if (!source || !pre) return;

        const wrapper = document.createElement('div');
        wrapper.className = 'mermaid-diagram is-loading';
        wrapper.dataset.mermaidSource = source;
        wrapper.setAttribute('role', 'group');
        wrapper.setAttribute('aria-label', t('mermaid.modalTitle'));

        const status = document.createElement('div');
        status.className = 'mermaid-diagram-status';
        status.textContent = t('mermaid.rendering');
        wrapper.appendChild(status);

        pre.replaceWith(wrapper);
        renderMermaidDiagram(wrapper, source, batchId, index);
    });
}

function renderMathInHost(host) {
    if (!host) return;

    const mathJax = window.MathJax;
    if (mathJax?.typesetPromise) {
        try {
            if (typeof mathJax.typesetClear === 'function') {
                mathJax.typesetClear([host]);
            }
            mathJax.typesetPromise([host]).catch((error) => {
                console.warn('[Math] MathJax typeset failed, falling back to KaTeX', error);
                renderMathWithKatex(host);
            });
            return;
        } catch (error) {
            console.warn('[Math] MathJax render failed, falling back to KaTeX', error);
        }
    }

    renderMathWithKatex(host);
}

function renderMathWithKatex(host) {
    if (!host || typeof window.renderMathInElement !== 'function') return;
    try {
        window.renderMathInElement(host, {
            throwOnError: false,
            strict: 'ignore',
            delimiters: [
                { left: '$$', right: '$$', display: true },
                { left: '\\[', right: '\\]', display: true },
                { left: '$', right: '$', display: false },
                { left: '\\(', right: '\\)', display: false }
            ]
        });
    } catch (error) {
        console.warn('[Math] KaTeX fallback failed', error);
    }
}

function buildRenderedMarkdownState(markdownText) {
    const normalized = normalizeMarkdownForRender(markdownText || '');
    const renderer = getMarkdownRenderer();
    const standaloneSvgHtml = renderStandaloneSvgMarkdown(normalized);
    const html = standaloneSvgHtml || (normalized.trim()
        ? sanitizeRenderedMarkdownHtml(renderer.render(normalized))
        : '');

    return { normalized, renderer, html };
}

function getStandaloneSvgMarkdown(markdownText) {
    let source = String(markdownText || '').trim();
    if (!source) return '';

    source = source
        .replace(/^\uFEFF/, '')
        .replace(/^<\?xml[\s\S]*?\?>\s*/i, '');

    if (!/^<svg(?:\s|>)/i.test(source) || !/<\/svg>\s*$/i.test(source)) {
        return '';
    }

    const template = document.createElement('template');
    template.innerHTML = source;
    const significantNodes = Array.from(template.content.childNodes).filter((node) => {
        if (node.nodeType === Node.TEXT_NODE) return !!String(node.textContent || '').trim();
        if (node.nodeType === Node.COMMENT_NODE) return false;
        return true;
    });

    if (significantNodes.length !== 1) return '';
    const svg = significantNodes[0];
    if (svg.nodeType !== Node.ELEMENT_NODE || svg.tagName.toLowerCase() !== 'svg') return '';
    return source;
}

function renderStandaloneSvgMarkdown(markdownText) {
    const rawSvg = getStandaloneSvgMarkdown(markdownText);
    if (!rawSvg) return '';

    const sanitized = sanitizeRenderedMarkdownHtml(rawSvg);
    const template = document.createElement('template');
    template.innerHTML = sanitized;
    return template.content.querySelector('svg') ? sanitized : '';
}

function renderMarkdownIntoHost(host, markdownText, options = {}) {
    if (!host) return;
    const allowLooseFallback = options.allowLooseFallback !== false;
    const deferEnhancements = options.deferEnhancements === true;
    const rawMarkdown = String(markdownText || '');
    const rendered = buildRenderedMarkdownState(rawMarkdown);
    host.dataset.markdownSource = rawMarkdown;
    host.innerHTML = rendered.html;
    if (allowLooseFallback && shouldFallbackToLooseMarkdown(host, rendered.normalized)) {
        host.innerHTML = sanitizeRenderedMarkdownHtml(renderLooseMarkdownToHtml(rendered.normalized));
    }
    host.querySelectorAll('a').forEach((link) => {
        link.setAttribute('target', '_blank');
        link.setAttribute('rel', 'noopener noreferrer');
    });
    if (deferEnhancements) return;
    if (rendered.renderer.name !== 'remark') {
        renderMathInHost(host);
    }
    highlightMarkdownBlocks(host);
    window.DKSTCards?.enhanceCodeBlocks?.(host, {
        t,
        onCopy: async (codeText) => {
            try {
                if (navigator.clipboard?.writeText) {
                    await navigator.clipboard.writeText(codeText);
                } else {
                    fallbackCopyTextToClipboard(codeText);
                }
                triggerHaptic('success');
                showToast(t('clipboard.copied'));
                return true;
            } catch (_) {
                showToast(t('clipboard.copyFailed'), true);
                return false;
            }
        }
    });
    renderMermaidDiagramsInHost(host);
}

function pulseMessageRender(el) {
    if (!el) return;
    if (getMarkdownRenderMode() !== 'fast') return;
    const targets = [el, el.querySelector('.markdown-body')].filter(Boolean);
    targets.forEach((target) => {
        target.classList.remove('is-stream-updated');
        void target.offsetWidth;
        target.classList.add('is-stream-updated');
    });
}

function sanitizeAssistantRenderText(text) {
    let cleanText = stripHiddenAssistantProtocolText(text);
    cleanText = cleanText.replace(/<commentary[\s\S]*?>/gi, '');
    cleanText = cleanText.replace(/commentary to=[a-z_]+(\s+(json|code|text))?/gi, '');
    cleanText = cleanText.trim().replace(/^(json|code|text)\s*/gi, '');
    cleanText = deduplicateTrailingParagraph(cleanText);
    return cleanText;
}

function stripHiddenAssistantProtocolText(text) {
    let cleanText = String(text || '');

    const appToolNames = 'search_web|search_web_multi|read_web_page|read_buffered_source|read_help|get_current_time|search_memory|read_memory|read_memory_context|delete_memory|save_user_fact|delete_user_fact|naver_search|namu_wiki|get_current_location|execute_command|list_skills|read_skill|create_user_skill|attach_image|show_file_in_chat';
    const appToolTagPattern = new RegExp(`<\\/?(?:${appToolNames})\\b[^>]*>`, 'gi');
    const containsAppToolTag = new RegExp(`<\\/?(?:${appToolNames})\\b`, 'i').test(cleanText);

    const isAppToolJSON = (candidate) => {
        const normalizedCandidate = String(candidate || '').trim();
        if (!normalizedCandidate.startsWith('{') || !normalizedCandidate.endsWith('}')) return false;
        try {
            const parsed = JSON.parse(normalizedCandidate);
            const toolName = parsed?.tool || parsed?.name || parsed?.tool_name;
            const hasArguments = Object.prototype.hasOwnProperty.call(parsed || {}, 'arguments') ||
                Object.prototype.hasOwnProperty.call(parsed || {}, 'tool_arguments') ||
                Object.prototype.hasOwnProperty.call(parsed || {}, 'parameters') ||
                Object.prototype.hasOwnProperty.call(parsed || {}, 'params');
            return typeof toolName === 'string' &&
                new RegExp(`^(?:${appToolNames})$`, 'i').test(toolName.trim()) &&
                hasArguments;
        } catch (_) {
            return false;
        }
    };
    const trimmedToolText = cleanText.trim();
    const fencedToolMatch = trimmedToolText.match(/^```(?:json)?\s*([\s\S]*?)\s*```/i);
    if (fencedToolMatch && isAppToolJSON(fencedToolMatch[1])) {
        cleanText = trimmedToolText.slice(fencedToolMatch[0].length);
    } else if (isAppToolJSON(trimmedToolText)) {
        cleanText = '';
    }

    cleanText = cleanText.replace(/<tool_call>\s*[\s\S]*?<\/tool_call>/gi, '');
    cleanText = cleanText.replace(/(?:<tool_code>|<\|tool_code\|>)[\s\S]*?(?:<\/tool_code>|<\|\/tool_code\|>)/gi, '');
    cleanText = cleanText.replace(/<\/?tool_code>?/gi, '');
    cleanText = cleanText.replace(/<\|\/?tool_code\|>/gi, '');
    cleanText = cleanText.replace(/<([a-zA-Z_][a-zA-Z0-9_]*)>\s*\{[\s\S]*?\}\s*<\/\1>/gi, '');
    if (containsAppToolTag) {
        cleanText = cleanText.replace(appToolTagPattern, '');
        cleanText = cleanText.replace(/^\s*\{[^{}\n]*(?:"(?:query|queries|source_id|source_ids|memory_id|chunk_index|fact_key|fact_value|category|keyword|url|command)"\s*:)[^{}\n]*\}\s*$/gmi, '');
    }
    if (new RegExp(`^\\s*(?:${appToolNames})\\s*\\([\\s\\S]*\\)\\s*$`, 'i').test(cleanText)) {
        cleanText = '';
    }
    if (new RegExp(`^\\s*print\\s*\\(\\s*(?:${appToolNames})\\s*\\([\\s\\S]*\\)\\s*\\)\\s*$`, 'i').test(cleanText)) {
        cleanText = '';
    }
    cleanText = cleanText.replace(/<think>[\s\S]*?<\/think>/g, '');
    cleanText = cleanText.replace(/<\|channel\|>analysis[\s\S]*?(?=<\|channel\|>final|$)/g, '');
    cleanText = cleanText.replace(/<\|channel\|>(analysis|final|message)/g, '');
    cleanText = cleanText.replace(/<\|end\|>/g, '');
    cleanText = cleanText.replace(/\{"name"\s*:\s*"[^"]+"\s*,\s*"arguments"\s*:\s*\{[^}]*\}\}/g, '');
    cleanText = cleanText.replace(/\{"name"\s*:\s*"[^"]+"[^}]*\}/g, '');
    cleanText = cleanText.replace(new RegExp(`\\{"tool"\\s*:\\s*"(?:${appToolNames})"\\s*,\\s*"(?:arguments|parameters|params)"\\s*:\\s*\\{[^}]*\\}\\}`, 'gi'), '');
    cleanText = cleanText.replace(/<\|[\s\S]*?\|>/g, '');

    // Strip Gemma 4 reasoning channels
    const gemmaStartRegex = /<\|channel(?:\||>)?\s*thought/i;
    const gemmaEndRegex = /<channel\|>|<\/channel\|>|<\|channel(?:\||>)?\s*(?:message|final|instruction|response)/i;

    if (gemmaStartRegex.test(cleanText)) {
        const startMatch = cleanText.match(gemmaStartRegex);
        const startIndex = startMatch.index;
        const remaining = cleanText.slice(startIndex + startMatch[0].length);
        const endMatch = remaining.match(gemmaEndRegex);
        if (endMatch) {
            const endIndex = startIndex + startMatch[0].length + endMatch.index + endMatch[0].length;
            cleanText = cleanText.slice(0, startIndex) + cleanText.slice(endIndex);
        } else {
            cleanText = cleanText.slice(0, startIndex);
        }
    }

    cleanText = cleanText.replace(/<\|channel(?:\||>)?\s*thought/gi, '');
    cleanText = cleanText.replace(/<channel\|>/gi, '');
    cleanText = cleanText.replace(/<\/channel\|>/gi, '');

    if (cleanText.includes('</think>')) {
        cleanText = cleanText.split('</think>').pop().trim();
    }
    if (cleanText.includes('<think>')) {
        cleanText = cleanText.split('<think>')[0];
    }

    return cleanText;
}

function detachCurrentAudioPlaybackListeners() {
    return ttsController.detachCurrentAudioPlaybackListeners();
}

function appendStreamDelta(existingText, nextChunk) {
    return chatStreamingController.appendStreamDelta(existingText, nextChunk);
}

function deduplicateTrailingParagraph(text) {
    return chatStreamingController.deduplicateTrailingParagraph(text);
}

function normalizeComparableTail(text) {
    return chatStreamingController.normalizeComparableTail(text);
}

function deduplicateCommittedPending(committedText, pendingText) {
    return chatStreamingController.deduplicateCommittedPending(committedText, pendingText);
}

function finalizeMessageContent(id, text) {
    return chatStreamingController.finalizeMessageContent(id, text);
}

function updateSyncedMessageContent(id, text, options = {}) {
    return chatStreamingController.updateSyncedMessageContent(id, text, options);
}

function getSpeakableTextFromMarkdownHost(host) {
    return chatStreamingController.getSpeakableTextFromMarkdownHost(host);
}

function schedulePendingMarkdownRender(el, pendingHost, pendingText) {
    return chatStreamingController.schedulePendingMarkdownRender(el, pendingHost, pendingText);
}

function flushStreamMessageRender(id) {
    return chatStreamingController.flushStreamMessageRender(id);
}

function scheduleStreamMessageRender(id, text) {
    return chatStreamingController.scheduleStreamMessageRender(id, text);
}

function updateMessageContent(id, text) {
    return chatStreamingController.updateMessageContent(id, text);
}


function isChatNearBottom() {
    if (!chatUIController) return true;
    return chatUIController.isChatNearBottom();
}

function hasLongScrollableChat() {
    if (!chatUIController) return false;
    return chatUIController.hasLongScrollableChat();
}

function updateScrollToBottomButton() {
    if (AppState.session.isRestoring || !chatUIController) return;
    return chatUIController.updateScrollToBottomButton();
}

function jumpToLatestMessages() {
    if (!chatUIController) return;
    return chatUIController.jumpToLatestMessages();
}

function scrollToBottom(force = false, options = {}) {
    if (!chatUIController) return;
    return chatUIController.scrollToBottom(force, options);
}

function holdAutoScrollAtBottom(durationMs = 700) {
    return chatUIController.holdAutoScrollAtBottom(durationMs);
}

function scheduleChatScrollToBottom() {
    return chatUIController.scheduleChatScrollToBottom();
}

function observeAutoScrollResizes(elements) {
    return chatUIController.observeAutoScrollResizes(elements);
}

function scrollActiveMessageIntoView() {
    return chatUIController.scrollActiveMessageIntoView();
}

function pinActiveMessageLabelToTop() {
    return chatUIController.pinActiveMessageLabelToTop();
}

function checkAndTriggerLabelPin() {
    return chatUIController.checkAndTriggerLabelPin();
}

function pinTurnToTop(turnId) {
    return chatUIController.pinTurnToTop(turnId);
}

function startStreamingMessageAutoScroll(messageId) {
    return chatUIController.startStreamingMessageAutoScroll(messageId);
}

function stopStreamingMessageAutoScroll() {
    return chatUIController.stopStreamingMessageAutoScroll();
}

// TTS: Speak a message using the Go server's /api/tts endpoint
async function speakMessage(text, btn = null) {
    if (btn) {
        triggerHaptic('nudge');
    }
    return ttsController.speakMessage(text, btn);
}

// ============================================================================
// Streaming TTS Functions
// These enable TTS generation to start while LLM is still streaming
// ============================================================================

/**
 * Clean text for TTS - removes emojis, markdown, and non-speakable characters
 */
/**
 * Clean text for TTS - removes emojis, markdown, and non-speakable characters
 * Optimized to prevent duplicates and improve performance
 */
function cleanTextForTTS(text) {
    return ttsController.cleanTextForTTS(text);
}

/**
 * Initialize streaming TTS for a new message
 */
function initStreamingTTS(elementId) {
    return ttsController.initStreamingTTS(elementId);
}

function getStreamingChunkTargets() {
    return ttsController.getStreamingChunkTargets();
}

function detectStreamingBoundary(newText) {
    return ttsController.detectStreamingBoundary(newText);
}

function shouldCommitStreamingBoundary(length, boundaryKind, hasQueuedAudio) {
    return ttsController.shouldCommitStreamingBoundary(length, boundaryKind, hasQueuedAudio);
}

function splitTTSParagraphByPriority(text, maxChunkSize, minChunkLength, force = false) {
    return ttsController.splitTTSParagraphByPriority(text, maxChunkSize, minChunkLength, force);
}

/**
 * Feed new display text to the streaming TTS processor
 * This is called every time the LLM emits new tokens
 */
function feedStreamingTTS(displayText) {
    return ttsController.feedStreamingTTS(displayText);
}


/**
 * Finalize streaming TTS when LLM stream ends
 * Commits any remaining uncommitted text
 */
function finalizeStreamingTTS(finalDisplayText) {
    return ttsController.finalizeStreamingTTS(finalDisplayText);
}

/**
 * Push a text segment to the TTS queue and ensure processing is running
 * @param {string} text - Text to speak
 * @param {boolean} force - If true, ignores MIN_CHUNK_LENGTH check (use for final chunk)
 */
function pushToStreamingTTSQueue(text, force = false) {
    return ttsController.pushToStreamingTTSQueue(text, force);
}

// ============================================================================
// Global TTS Audio Cache and Prefetch System
// ============================================================================
const ttsAudioCache = new Map(); // text -> Promise<url>

function firstChunkPlayedInCurrentSession() {
    return ttsController.firstChunkPlayedInCurrentSession();
}

async function processOSTTSQueue() {
    return ttsController.processOSTTSQueue();
}

/**
 * Prefetch audio for a given text chunk
 * Can be called anytime - will use cached promise if already fetching/fetched
 */
function prefetchTTSAudio(text) {
    return ttsController.prefetchTTSAudio(text);
}

/**
 * Clear the audio cache (called on stopAllAudio)
 */
function clearTTSAudioCache() {
    return ttsController.clearTTSAudioCache();
}

async function processTTSQueue(isFirstChunk = false) {
    return ttsController.processTTSQueue(isFirstChunk);
}

/**
 * Reset TTS UI state after playback completes
 */
function endTTS(btn, sessionId) {
    return ttsController.endTTS(btn, sessionId);
}

async function checkSystemHealth() {
    let health;

    // 1. Try Wails (Desktop)
    if (typeof window.go !== 'undefined' && window.go.main && window.go.core.App) {
        try {
            health = await window.go.core.App.CheckHealth();
        } catch (e) {
            console.error("Wails health check failed:", e);
        }
    }

    // 2. Fallback to API (Web Mode)
    if (!health) {
        let retries = 3;
        while (retries > 0 && !health) {
            try {
                const res = await fetch('/api/health', {
                    headers: { 'Cache-Control': 'no-cache' }
                });
                if (res.ok) {
                    health = await res.json();
                    break;
                }
            } catch (e) {
                console.error(`API health check failed (${retries} retries left):`, e);
            }
            retries--;
            if (retries > 0) {
                await new Promise(r => setTimeout(r, 1000));
            }
        }
    }

    if (!health) {
        const errorMsg = {
            role: 'assistant',
            content: `### ❌ ${t('health.checkFailed')}\n\n${t('health.backendError')}`
        };
        appendMessage(errorMsg);
        return;
    }

    try {
        await ensureLastSessionCacheLoaded(true);
        const issues = [];

        if (health.llmStatus !== 'ok') {
            let errorDetail = health.llmMessage;
            if (errorDetail.includes('401')) {
                errorDetail += t('health.checkToken');
            } else if (errorDetail.includes('connect') || errorDetail.includes('refused')) {
                errorDetail += t('health.checkServer');
            }
            issues.push(`${t('health.llm')}: ${errorDetail}`);
        }

        if (health.ttsStatus !== 'ok') {
            if (health.ttsStatus !== 'disabled') {
                issues.push(`${t('health.tts')}: ${health.ttsMessage}`);
            }
        }

        const shouldShowStartupCard = !hasSubstantiveChatMessages();
        if (shouldShowStartupCard) {
            const healthMsg = {
                role: 'assistant',
                startup: {
                    title: issues.length === 0 ? t('chat.startup.welcomeTitle') : t('health.checkRequired'),
                    body: issues.length === 0 ? t('chat.startup.welcomeBody') : t('chat.startup.issueBody'),
                    issues,
                    showRestoreButton: !!AppState.session.lastCache,
                    restoreLabel: t('chat.startup.restore')
                }
            };

            appendMessage(healthMsg);
        }

    } catch (e) {
        console.error("Health check rendering failed:", e);
    }
}

/**
 * Updates UI layout based on mic layout setting
 */
function updateMicLayout() {
    micController.updateLayout();
    updateInlineComposerActionVisibility();
}

/**
 * Toggles Speech-to-Text (STT) AppState.input.recognition
 */
function toggleSTT() {
    triggerHaptic('nudge');
    if (AppState.input.isSTTActive) return micController.stop({ suppressAutoSend: true, forceAbort: true });
    // 1. If generating response, stop it (Mic acts as stop button)
    if (AppState.chat.isGenerating) {
        return stopGeneration();
    }

    // 2. If TTS is currently playing, stop it (interruption support)
    if (AppState.audio.isPlayingQueue) {
        stopAllAudio();
    }

    // 3. STT Logic
    return micController.toggle();
}

function stopSTT(options = {}) {
    return micController.stop(options);
}

function updateMicUIForGeneration(generating) {
    // Legacy wrapper if still called elsewhere
    return micController.updateLayout();
}

function updateMessageInputPlaceholder() {
    if (!messageInput) return;

    const backgroundTask = getActiveComposerBackgroundTask();
    const isSpeakingTTS = !!(AppState.audio?.isPlayingQueue
        || AppState.audio?.currentAudio
        || AppState.audio?.streamingTTSActive
        || window.speechSynthesis?.speaking);
    const isSTTPaused = isSpeakingTTS || !!AppState.chat.isGenerating || !!AppState.input.isSTTProcessing;
    const sttLabel = isSpeakingTTS
        ? (t('input.speaking') || '말하고 있는 중')
        : AppState.chat.isGenerating
            ? (t('input.processing') || '처리 중')
            : AppState.input.isSTTProcessing
                ? (t('input.transcribing') || '음성 인식 중')
                : t('input.listening');
    const nextPlaceholder = AppState.input.isSTTActive
        ? `${sttLabel}...`
        : AppState.session.isRestoring
            ? t('input.placeholder.restoring')
            : (AppState.ui.progress.active
                ? [AppState.ui.progress.label, AppState.ui.progress.percent].filter(Boolean).join(' - ')
                : (AppState.chat.passive.placeholder || backgroundTask?.label || t('input.placeholder')));

    messageInput.placeholder = nextPlaceholder;
    messageInput.classList.toggle('stt-listening', AppState.input.isSTTActive && !isSTTPaused);
    messageInput.classList.toggle('stt-busy', AppState.input.isSTTActive && isSTTPaused);
}

// ============================================================================
// Theme Toggle & Card Actions
// ============================================================================

function toggleQuickWebTheme() {
    triggerHaptic('light');
    const currentResolved = document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
    const nextTheme = currentResolved === 'light' ? 'dark' : 'light';
    config.webTheme = nextTheme;
    applyWebTheme({ persist: true });
    persistClientConfig();
}

function renderEmptyWelcomeHero() {
    if (!chatMessages) return;
    if (hasSubstantiveChatMessages()) return;
    chatMessages.innerHTML = '';
    appendMessage({
        role: 'assistant',
        startup: {
            title: t('chat.startup.welcomeTitle'),
            body: t('chat.startup.welcomeBody'),
            issues: [],
            showRestoreButton: false
        }
    }, { skipScroll: true });
}

async function copyUserMessage(btn) {
    const bubble = btn?.closest('.message-inner')?.querySelector('.message-bubble');
    if (!bubble) return;
    const text = bubble.innerText || bubble.textContent || '';
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(text);
        } else {
            fallbackCopyTextToClipboard(text);
        }
        triggerHaptic('success');
        showToast(t('clipboard.copied'));
    } catch (_) {
        showToast(t('clipboard.copyFailed'), true);
    }
}

function editUserMessage(btn) {
    const bubble = btn?.closest('.message-inner')?.querySelector('.message-bubble');
    if (!bubble || !messageInput) return;
    const text = (bubble.innerText || bubble.textContent || '').trim();
    if (!text) return;
    triggerHaptic('light');
    messageInput.value = text;
    autoResizeInput();
    updateInlineComposerActionVisibility();
    focusMessageInput({ preserveChatScroll: true });
}

async function regenerateAssistantTurn(btnOrEl) {
    const msgEl = btnOrEl?.closest?.('.message.assistant') || btnOrEl;
    if (!msgEl || !messageInput) return;
    const turnId = String(msgEl.dataset?.turnId || '').trim();
    const userMsgEl = turnId ? findTurnMessageElement(turnId, 'user') : null;
    const userText = (userMsgEl?.querySelector('.message-bubble')?.innerText || '').trim();
    if (!userText) return;
    triggerHaptic('light');
    messageInput.value = userText;
    autoResizeInput();
    updateInlineComposerActionVisibility();
    await sendMessage();
}

/* Chat Export Modal Controller */
const chatExportState = {
    format: 'markdown',
    theme: 'current',
    scale: 2,
    busy: false
};

function getExportDisplayModelName() {
    const headerModelName = document.getElementById('header-model-name')?.textContent?.trim();
    if (headerModelName && headerModelName !== 'Loading...' && headerModelName !== 'No Model Set') {
        return headerModelName;
    }
    return String(config?.model || '').trim() || 'DKST LLM Chat';
}

function updateExportModalUI() {
    const isImage = chatExportState.format !== 'markdown';
    document.querySelectorAll('[data-export-format]').forEach((btn) => {
        btn.classList.toggle('is-active', btn.dataset.exportFormat === chatExportState.format);
    });
    document.querySelectorAll('[data-export-theme]').forEach((btn) => {
        btn.classList.toggle('is-active', btn.dataset.exportTheme === chatExportState.theme);
    });
    document.querySelectorAll('[data-export-scale]').forEach((btn) => {
        btn.classList.toggle('is-active', Number(btn.dataset.exportScale) === chatExportState.scale);
    });

    const imageOptionsEl = document.getElementById('export-image-options');
    if (imageOptionsEl) imageOptionsEl.hidden = !isImage;

    const reasoningRowEl = document.getElementById('export-reasoning-option-row');
    if (reasoningRowEl) reasoningRowEl.hidden = isImage;

    const summaryEl = document.getElementById('export-chat-summary');
    if (summaryEl && window.DKSTChatExport) {
        const exportable = window.DKSTChatExport.filterExportableMessages(AppState.chat.messages);
        const turns = exportable.filter((m) => m.role === 'user').length;
        summaryEl.textContent = t('export.summary')
            .replace('{messages}', String(exportable.length))
            .replace('{turns}', String(turns));
    }

    const downloadBtn = document.getElementById('export-download-btn');
    const copyBtn = document.getElementById('export-copy-btn');
    if (downloadBtn) downloadBtn.disabled = chatExportState.busy;
    if (copyBtn) copyBtn.disabled = chatExportState.busy;
}

function openExportModal() {
    const exporter = window.DKSTChatExport;
    if (!exporter) return;
    const exportable = exporter.filterExportableMessages(AppState.chat.messages);
    if (exportable.length === 0) {
        showToast(t('export.empty'), true);
        return;
    }
    triggerHaptic('light');
    updateExportModalUI();
    document.getElementById('export-chat-modal')?.classList.add('active');
}

function closeExportModal() {
    if (chatExportState.busy) return;
    document.getElementById('export-chat-modal')?.classList.remove('active');
}

function selectExportFormat(format) {
    chatExportState.format = window.DKSTChatExport?.normalizeExportFormat(format) || 'markdown';
    updateExportModalUI();
}

function setExportImageTheme(theme) {
    chatExportState.theme = ['current', 'light', 'dark'].includes(theme) ? theme : 'current';
    updateExportModalUI();
}

function setExportImageScale(scale) {
    chatExportState.scale = Number(scale) === 1 ? 1 : 2;
    updateExportModalUI();
}

function setExportBusy(isBusy) {
    chatExportState.busy = Boolean(isBusy);
    const downloadBtn = document.getElementById('export-download-btn');
    const labelSpan = downloadBtn?.querySelector('span[data-i18n]');
    if (labelSpan) {
        labelSpan.textContent = isBusy ? t('export.working') : t('export.download');
    }
    updateExportModalUI();
}

async function runChatExport() {
    const exporter = window.DKSTChatExport;
    if (!exporter || chatExportState.busy) return;
    const exportable = exporter.filterExportableMessages(AppState.chat.messages);
    if (exportable.length === 0) {
        showToast(t('export.empty'), true);
        return;
    }

    const includeHeader = Boolean(document.getElementById('export-include-header')?.checked);
    const includeReasoning = Boolean(document.getElementById('export-include-reasoning')?.checked);
    const modelName = getExportDisplayModelName();
    const exportedAt = new Date();

    setExportBusy(true);
    try {
        if (chatExportState.format === 'markdown') {
            const md = exporter.serializeChatToMarkdown(exportable, {
                includeHeader,
                includeReasoning,
                modelName,
                language: config?.language || 'ko',
                exportedAt
            });
            const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' });
            exporter.triggerBlobDownload(blob, exporter.buildExportFilename('markdown', 0, 1, exportedAt));
            showToast(t('export.success'));
            setExportBusy(false);
            closeExportModal();
            return;
        }

        const pages = await exporter.renderChatToImageBlobs({
            chatMessagesEl: chatMessages,
            messages: exportable,
            format: chatExportState.format,
            theme: chatExportState.theme,
            scale: chatExportState.scale,
            includeHeader,
            modelName,
            exportedAt
        });
        for (let i = 0; i < pages.length; i++) {
            exporter.triggerBlobDownload(pages[i].blob, pages[i].filename);
            if (i < pages.length - 1) {
                await new Promise((r) => setTimeout(r, 250));
            }
        }
        showToast(pages.length > 1
            ? t('export.successSplit').replace('{count}', String(pages.length))
            : t('export.success'));
        setExportBusy(false);
        closeExportModal();
    } catch (error) {
        console.error('[Export] Failed:', error);
        showToast(t('export.failed').replace('{error}', String(error?.message || error)), true);
        setExportBusy(false);
    }
}

async function copyChatExport() {
    const exporter = window.DKSTChatExport;
    if (!exporter || chatExportState.busy) return;
    const exportable = exporter.filterExportableMessages(AppState.chat.messages);
    if (exportable.length === 0) {
        showToast(t('export.empty'), true);
        return;
    }

    const includeHeader = Boolean(document.getElementById('export-include-header')?.checked);
    const includeReasoning = Boolean(document.getElementById('export-include-reasoning')?.checked);
    const modelName = getExportDisplayModelName();
    const exportedAt = new Date();

    setExportBusy(true);
    try {
        if (chatExportState.format === 'markdown') {
            const md = exporter.serializeChatToMarkdown(exportable, {
                includeHeader,
                includeReasoning,
                modelName,
                language: config?.language || 'ko',
                exportedAt
            });
            await exporter.copyTextToClipboard(md);
            showToast(t('export.copied'));
            setExportBusy(false);
            closeExportModal();
            return;
        }

        const pages = await exporter.renderChatToImageBlobs({
            chatMessagesEl: chatMessages,
            messages: exportable,
            format: chatExportState.format,
            theme: chatExportState.theme,
            scale: chatExportState.scale,
            includeHeader,
            modelName,
            exportedAt
        });
        if (!pages.length) throw new Error('No image generated');
        const copied = await exporter.copyImageBlobToClipboard(pages[0].blob);
        if (!copied) {
            showToast(t('export.copyUnsupported'), true);
            setExportBusy(false);
            return;
        }
        showToast(t('export.copied'));
        setExportBusy(false);
        closeExportModal();
    } catch (error) {
        console.error('[Export] Copy failed:', error);
        showToast(t('export.failed').replace('{error}', String(error?.message || error)), true);
        setExportBusy(false);
    }
}

document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
        const modal = document.getElementById('export-chat-modal');
        if (modal && modal.classList.contains('active')) {
            closeExportModal();
        }
    }
});



// ============================================================================
// PWA Web Push Notification Controls (Gateway Timers)
// ============================================================================

function urlBase64ToUint8Array(base64String) {
    const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
    const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
    const rawData = window.atob(base64);
    const outputArray = new Uint8Array(rawData.length);
    for (let i = 0; i < rawData.length; ++i) {
        outputArray[i] = rawData.charCodeAt(i);
    }
    return outputArray;
}

function isKoreanUI() {
    const lang = (typeof config !== 'undefined' && config?.language)
        || document.getElementById('cfg-lang')?.value
        || document.documentElement.lang
        || 'ko';
    return String(lang).toLowerCase().startsWith('ko');
}

function setPushStatusUI(checked, message, showTestBtn) {
    const toggle = document.getElementById('cfg-enable-push');
    const statusEl = document.getElementById('push-notification-status');
    const testBtn = document.getElementById('btn-test-push');
    if (toggle) toggle.checked = Boolean(checked);
    if (statusEl) statusEl.textContent = message || '';
    if (testBtn) testBtn.style.display = showTestBtn ? 'flex' : 'none';
}

async function refreshWebPushStatus() {
    const ko = isKoreanUI();
    if (!window.isSecureContext) {
        setPushStatusUI(false, ko
            ? '웹 푸시는 HTTPS (또는 localhost) 환경에서만 사용할 수 있습니다.'
            : 'Web Push requires HTTPS (or localhost).', false);
        return;
    }
    if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
        setPushStatusUI(false, ko
            ? '이 브라우저에서는 웹 푸시가 지원되지 않습니다. (iOS는 "홈 화면에 추가"한 PWA에서 실행하세요.)'
            : 'Web Push is not supported in this browser. (On iOS, open from the Home Screen PWA.)', false);
        return;
    }
    if (Notification.permission === 'denied') {
        setPushStatusUI(false, ko
            ? '브라우저 알림 권한이 차단되어 있습니다. 사이트 설정에서 알림을 허용하세요.'
            : 'Notification permission is blocked. Enable notifications in browser site settings.', false);
        return;
    }
    try {
        const reg = await navigator.serviceWorker.ready;
        const sub = await reg.pushManager.getSubscription();
        if (sub) {
            setPushStatusUI(true, ko
                ? '이 기기에 웹 푸시 알림이 활성화되어 있습니다.'
                : 'Web Push notifications are active on this device.', true);
        } else {
            setPushStatusUI(false, ko
                ? '비활성화됨 — 스위치를 켜면 타이머 알림을 받을 수 있습니다.'
                : 'Disabled — turn on to receive proactive timer notifications.', false);
        }
    } catch (err) {
        console.warn('[WebPush] Status check failed:', err);
    }
}

async function handlePushNotificationToggle(fromCheckbox = false) {
    const toggle = document.getElementById('cfg-enable-push');
    if (!toggle) return;
    const wantEnabled = fromCheckbox ? toggle.checked : !toggle.checked;
    const ko = isKoreanUI();

    if (!window.isSecureContext || !('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
        await refreshWebPushStatus();
        return;
    }

    try {
        const reg = await navigator.serviceWorker.ready;
        if (!wantEnabled) {
            const existing = await reg.pushManager.getSubscription();
            if (existing) {
                await fetch('/api/push/unsubscribe', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ endpoint: existing.endpoint })
                }).catch(() => {});
                await existing.unsubscribe();
            }
            await refreshWebPushStatus();
            return;
        }

        const permission = await Notification.requestPermission();
        if (permission !== 'granted') {
            await refreshWebPushStatus();
            return;
        }

        const keyResp = await fetch('/api/push/vapid-public-key');
        if (!keyResp.ok) throw new Error(await keyResp.text());
        const { public_key: vapidPublicKey } = await keyResp.json();
        if (!vapidPublicKey) throw new Error('VAPID public key is empty');

        let sub = await reg.pushManager.getSubscription();
        if (!sub) {
            sub = await reg.pushManager.subscribe({
                userVisibleOnly: true,
                applicationServerKey: urlBase64ToUint8Array(vapidPublicKey)
            });
        }

        const subResp = await fetch('/api/push/subscribe', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(sub.toJSON())
        });
        if (!subResp.ok) throw new Error(await subResp.text());

        await refreshWebPushStatus();
        if (typeof showToast === 'function') {
            showToast(ko ? '웹 푸시 알림이 활성화되었습니다.' : 'Web Push notifications enabled.');
        }
    } catch (err) {
        console.error('[WebPush] Toggle failed:', err);
        setPushStatusUI(false, (ko ? '웹 푸시 설정 실패: ' : 'Web Push setup failed: ') + String(err?.message || err), false);
    }
}

async function sendTestPushNotification() {
    const ko = isKoreanUI();
    const btn = document.getElementById('btn-test-push');
    if (btn) btn.disabled = true;
    try {
        const resp = await fetch('/api/push/test', { method: 'POST' });
        if (!resp.ok) throw new Error(await resp.text());
        if (typeof showToast === 'function') {
            showToast(ko ? '테스트 푸시 알림을 전송했습니다.' : 'Test push notification sent.');
        }
    } catch (err) {
        console.error('[WebPush] Test push failed:', err);
        if (typeof showToast === 'function') {
            showToast((ko ? '테스트 알림 실패: ' : 'Test notification failed: ') + String(err?.message || err), true);
        }
    } finally {
        if (btn) btn.disabled = false;
    }
}
