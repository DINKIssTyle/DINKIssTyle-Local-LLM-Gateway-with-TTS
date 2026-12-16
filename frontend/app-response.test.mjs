import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';

globalThis.window = globalThis;
await import('./app-chat-streaming.js');
await import('./app-tts.js');
await import('./supertonic3.js');

const { appendStreamDelta } = globalThis.DKSTChatStreaming.createChatStreamingController();
const { cleanTextForTTS } = globalThis.DKSTTTS.createTTSController();

test('task cards show actual step states and escape model-generated text', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function desktopTaskMarkup(');
    const end = source.indexOf('\nfunction renderDesktopTask(', start);
    const context = { escapeHtml: value => String(value).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;') };
    runInNewContext(source.slice(start, end), context);
    const html = context.desktopTaskMarkup({ goal: '<script>unsafe</script>', status: 'running', steps: [
        { title: '앱 찾기', done_when: 'PID 확인', status: 'completed' },
        { title: '상태 확인', done_when: '진행률이 보임', status: 'in_progress' }
    ] });
    assert.ok(html.includes('1/2'));
    assert.ok(html.includes('✓ 앱 찾기'));
    assert.ok(html.includes('◉ 상태 확인'));
    assert.ok(html.includes('진행률이 보임'));
    assert.ok(!html.includes('<script>'));
    assert.ok(html.includes('&lt;script&gt;'));
});

test('delta assembly preserves repeated characters, spaces and overlapping phrases', () => {
    for (const parts of [['하', '하', '하'], ['10', '0'], ['a ', ' ', 'b'], ['반복되는 문장입니다.', '반복되는 문장입니다.']]) {
        assert.equal(parts.reduce(appendStreamDelta, ''), parts.join(''));
    }
});

test('replayed SSE/poll events do not update the UI twice', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function applyCurrentChatSessionEvent(');
    const end = source.indexOf('\nasync function ', start);
    // Execute the production handler; an old event must return before touching UI dependencies.
    const context = { AppState: { session: { eventSeq: 42 } } };
    runInNewContext(source.slice(start, end), context);
    for (const EventSeq of [41, 42]) {
        context.applyCurrentChatSessionEvent({ EventSeq, EventType: 'message.delta', PayloadJSON: '{"content":"하"}' });
        context.applyCurrentChatSessionEvent({ EventSeq, EventType: 'tool_call.success' });
    }
});

test('completion without a turn ID cannot overwrite the displayed answer', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function applyCurrentChatSessionEvent(');
    const end = source.indexOf('\nasync function ', start);
    const context = { AppState: { session: { eventSeq: 42 } } };
    runInNewContext(source.slice(start, end), context);
    for (const EventType of ['chat.end', 'request.complete', 'generation.finished']) {
        context.applyCurrentChatSessionEvent({ EventSeq: 43, EventType, TurnID: '', PayloadJSON: '{"final_assistant_content":"unassigned"}' });
    }
});

test('TTS omits complete and unfinished reasoning before stripping HTML', () => {
    assert.equal(cleanTextForTTS('<think>비공개 추론입니다.</think><b>최종 답변입니다.</b>'), '최종 답변입니다.');
    assert.equal(cleanTextForTTS('<THINK>아직 추론 중입니다.'), '');
    assert.equal(cleanTextForTTS('답변입니다. <think>추론 중'), '답변입니다.');
});

test('streaming TTS keeps reasoning silent across multiple sentence chunks', () => {
    const state = { streamingTTSActive: true, streamingTTSCommittedIndex: 0 };
    const controller = globalThis.DKSTTTS.createTTSController({ deps: {
        getPlaybackState: () => state,
        setPlaybackState: (patch) => Object.assign(state, patch)
    } });
    controller.feedStreamingTTS('<think>첫 번째 추론입니다. ');
    controller.feedStreamingTTS('<think>첫 번째 추론입니다. 두 번째 추론입니다. ');
    assert.equal(state.streamingTTSCommittedIndex, 0);
});

test('server completion immediately replaces provisional text and source links', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function applyServerCompletion(');
    const end = source.indexOf('\nfunction finalizeStream(', start);
    const rendered = [], saved = [];
    const context = {
        AppState: { session: { replay: { messageBuffers: new Map() } } },
        finalizeMessageContent: (id, text) => rendered.push(text),
        upsertChatMessageState: message => saved.push(message),
        setAssistantActionBarReady: () => {},
        finalizeActivityShell: () => {},
        getAssistantMessageParts: () => ({}),
        finalizeReasoningStatus: () => {},
        config: { hideThink: false },
        parseFiniteMs: (v) => (Number.isFinite(Number(v)) ? Number(v) : 0)
    };
    runInNewContext(source.slice(start, end), context);
    const ctx = { elementId: 'answer', turnId: 'turn', fullText: 'provisional URL' };
    const final = '답변\n\n[출처](https://example.com/correct)';
    context.applyServerCompletion({ final_assistant_content: final }, ctx);
    assert.equal(ctx.fullText, final);
    assert.equal(rendered.at(-1), final);
    assert.equal(saved.at(-1).content, final);
    context.applyServerCompletion({ final_assistant_content: '' }, ctx);
    assert.equal(rendered.at(-1), '');
    assert.equal(ctx.fullText, '');
});

test('reconnect probe uses server liveness rather than upstream model health', async () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('async function probeServerReachability(');
    const end = source.indexOf('\nfunction ', start);
    const requests = [];
    const context = {
        fetch: async url => { requests.push(url); return { ok: true }; }
    };
    runInNewContext(source.slice(start, end), context);
    assert.equal(await context.probeServerReachability(), true);
    assert.deepEqual(requests, ['/api/health/live']);
});

test('finalized response replaces provisional streaming TTS when content changes after tool/search', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function shouldReplaceStreamingTTSWithFinal(');
    const end = source.indexOf('\nasync function handleStreamEvent(', start);
    const stopped = [];
    const spoken = [];
    const finalized = [];
    const context = {
        cleanTextForTTS: text => String(text || '').trim(),
        document: { getElementById: () => ({ querySelector: () => 'speak-btn' }) },
        stopAllAudio: () => stopped.push(true),
        speakMessage: (text, btn) => spoken.push({ text, btn }),
        finalizeStreamingTTS: text => finalized.push(text)
    };
    runInNewContext(source.slice(start, end), context);

    // Case 1: Gemma 4 / web search completely changed the response -> stop old TTS and speak final text
    const divergedCtx = {
        elementId: 'msg-1',
        useStreamingTTS: true,
        hadToolActivity: true,
        speechBuffer: '잠시 검색해 보겠습니다.',
        finalSpeechSynced: false
    };
    context.syncFinalizedStreamingTTS(divergedCtx, '오늘 서울의 날씨는 맑고 15도입니다.');
    assert.equal(stopped.length, 1);
    assert.equal(spoken.length, 1);
    assert.equal(spoken[0].text, '오늘 서울의 날씨는 맑고 15도입니다.');
    assert.equal(finalized.length, 0);

    // Case 2: Normal streaming response without divergence -> finish smoothly without restarting TTS
    const normalCtx = {
        elementId: 'msg-2',
        useStreamingTTS: true,
        hadToolActivity: false,
        speechBuffer: '안녕하세요, 반갑습니다.',
        finalSpeechSynced: false
    };
    context.syncFinalizedStreamingTTS(normalCtx, '안녕하세요, 반갑습니다.');
    assert.equal(stopped.length, 1);
    assert.equal(spoken.length, 1);
    assert.equal(finalized.length, 1);
    assert.equal(finalized[0], '안녕하세요, 반갑습니다.');

    // Case 3: keepToolPreamble kept preamble + post-tool answer -> finalize smoothly without repeating from start
    const keptPreambleCtx = {
        elementId: 'msg-3',
        useStreamingTTS: true,
        hadToolActivity: true,
        speechBuffer: '검색해볼게요.\n\n오늘 서울의 날씨는 맑고 15도입니다.',
        preservedToolSpeech: '검색해볼게요.\n\n',
        finalSpeechSynced: false
    };
    context.syncFinalizedStreamingTTS(keptPreambleCtx, '검색해볼게요.\n\n오늘 서울의 날씨는 맑고 15도입니다.');
    assert.equal(stopped.length, 1);
    assert.equal(spoken.length, 1);
    assert.equal(finalized.length, 2);
    assert.equal(finalized[1], '검색해볼게요.\n\n오늘 서울의 날씨는 맑고 15도입니다.');

    // Case 4: keepToolPreamble streamed only preamble, final answer arrived in request.complete -> append only suffix
    const preambleOnlyCtx = {
        elementId: 'msg-4',
        useStreamingTTS: true,
        hadToolActivity: true,
        speechBuffer: '검색해볼게요.\n\n',
        preservedToolSpeech: '검색해볼게요.\n\n',
        finalSpeechSynced: false
    };
    context.syncFinalizedStreamingTTS(preambleOnlyCtx, '검색해볼게요.\n\n오늘 서울의 날씨는 맑고 15도입니다.');
    assert.equal(stopped.length, 1);
    assert.equal(spoken.length, 1);
    assert.equal(finalized.length, 3);
    assert.equal(finalized[2], '검색해볼게요.\n\n오늘 서울의 날씨는 맑고 15도입니다.');

    // Case 5: keepToolPreamble had a diverged post-tool draft -> replace only post-preamble part without repeating preamble
    const divergedAfterPreambleCtx = {
        elementId: 'msg-5',
        useStreamingTTS: true,
        hadToolActivity: true,
        speechBuffer: '검색해볼게요.\n\n잠시만요 확인 중입니다.',
        preservedToolSpeech: '검색해볼게요.\n\n',
        finalSpeechSynced: false
    };
    context.syncFinalizedStreamingTTS(divergedAfterPreambleCtx, '검색해볼게요.\n\n오늘 서울의 날씨는 맑고 15도입니다.');
    assert.equal(stopped.length, 2);
    assert.equal(spoken.length, 2);
    assert.equal(spoken[1].text, '오늘 서울의 날씨는 맑고 15도입니다.');
});

test('keepToolPreamble tool_call.start aligns speechBuffer and avoids repeating preamble on final sync', async () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function handleSpeechAddition(');
    const end = source.indexOf('\nfunction applyServerCompletion(', start);
    const state = { streamingTTSActive: true, streamingTTSCommittedIndex: 0 };
    const spokenUtterances = [];
    const stopped = [];
    const spoken = [];
    const origUtterance = globalThis.SpeechSynthesisUtterance;
    const origSynthesis = globalThis.speechSynthesis;
    globalThis.SpeechSynthesisUtterance = class FakeUtterance {
        constructor(text) { this.text = text; }
    };
    globalThis.speechSynthesis = {
        cancel: () => {},
        getVoices: () => [],
        speak: (utterance) => {
            spokenUtterances.push(utterance.text);
            queueMicrotask(() => utterance.onend?.());
        }
    };
    const tts = globalThis.DKSTTTS.createTTSController({
        deps: {
            config: { ttsEngine: 'os', enableTTS: true, osTtsRate: 1.0, osTtsPitch: 1.0 },
            getPlaybackState: () => state,
            setPlaybackState: (patch) => Object.assign(state, patch)
        }
    });
    const context = {
        config: { keepToolPreamble: true, language: 'ko' },
        AppState: { session: { replay: { messageBuffers: new Map() } }, chat: { stateful: {} } },
        window: { DKSTActivityLabel: { describeToolActivity: () => '' } },
        document: { getElementById: () => ({ querySelector: () => 'speak-btn' }) },
        parseFiniteMs: () => 0,
        startActivityShell: () => {},
        updateActivityShell: () => {},
        setToolCardState: () => {},
        updateMessageContent: () => {},
        cleanTextForTTS: tts.cleanTextForTTS,
        initStreamingTTS: tts.initStreamingTTS,
        feedStreamingTTS: tts.feedStreamingTTS,
        finalizeStreamingTTS: tts.finalizeStreamingTTS,
        stopAllAudio: () => { stopped.push(true); tts.stopAllAudio(); },
        speakMessage: (text, btn) => spoken.push({ text, btn }),
        handleContentAddition: async (contentToAdd, speechToAdd, ctx) => {
            ctx.fullText += contentToAdd;
            if (ctx.useStreamingTTS && speechToAdd) {
                context.handleSpeechAddition(speechToAdd, ctx);
            }
        }
    };
    runInNewContext(source.slice(start, end), context);

    const ctx = {
        elementId: 'msg-keep',
        fullText: '',
        speechBuffer: '',
        preservedToolSpeech: '',
        currentlyReasoning: false,
        useStreamingTTS: true,
        speechResetForTool: false,
        hadToolActivity: false,
        finalSpeechSynced: false,
        processingFinalized: false,
        toolEvents: []
    };

    // 1) Preamble without trailing punctuation
    try {
        await context.handleStreamEvent({ type: 'message.delta', content: '검색해볼게요' }, ctx);
        // 2) Tool call starts -> speechBuffer gets paragraph break and flushes preamble immediately
        await context.handleStreamEvent({ type: 'tool_call.start', tool: 'search_web' }, ctx);
        // 3) Post-tool final answer streams
        await context.handleStreamEvent({ type: 'message.delta', content: '오늘 서울의 날씨는 맑습니다.' }, ctx);
        // 4) Server final_assistant_content arrives with preamble + \n\n + final answer
        context.syncFinalizedStreamingTTS(ctx, '검색해볼게요\n\n오늘 서울의 날씨는 맑습니다.');

        // Wait briefly for streaming queue loop to drain
        await new Promise((resolve) => setTimeout(resolve, 120));
        tts.stopAllAudio();

        assert.equal(stopped.length, 0);
        assert.equal(spoken.length, 0);
        // The speech cleaner adds a pause at the paragraph boundary.
        assert.deepEqual(spokenUtterances, ['검색해볼게요.', '오늘 서울의 날씨는 맑습니다.']);
    } finally {
        tts.stopAllAudio();
        globalThis.SpeechSynthesisUtterance = origUtterance;
        globalThis.speechSynthesis = origSynthesis;
    }
});

test('splitAssistantSources strips dangling emoji line, bold heading, and extracts bare-URL source bullets', () => {
    const { splitAssistantSources } = globalThis.DKSTChatStreaming;
    const input = [
        '사이버 먼데이(Cyber Monday)는 추수감사절 다음 월요일에 열리는 대규모 온라인 쇼핑 행사입니다.',
        '',
        '📖',
        '',
        '**출처**',
        '',
        '- [Wikipedia] Cyber Monday: https://en.wikipedia.org/wiki/Cyber_Monday',
        '- [qt3355.tistory.com] 사이버 먼데이( Cyber Monday )의 유래와 뜻: https://qt3355.tistory.com/330',
        '- [infor1235.com] 사이버 먼데이 (Cyber Monday) 뜻, 역사적 유래, 주요 풍습: https://infor1235.com/cyber-monday',
        '- [ribbitkegul.tistory.com] [미국행사] 사이버 먼데이 - Cyber Monday: https://ribbitkegul.tistory.com/110'
    ].join('\n');

    const parsed = splitAssistantSources(input);
    assert.equal(parsed.bodyText, '사이버 먼데이(Cyber Monday)는 추수감사절 다음 월요일에 열리는 대규모 온라인 쇼핑 행사입니다.');
    assert.equal(parsed.sources.length, 4);
    assert.deepEqual(parsed.sources[0], {
        title: '[Wikipedia] Cyber Monday',
        url: 'https://en.wikipedia.org/wiki/Cyber_Monday'
    });
    assert.deepEqual(parsed.sources[3], {
        title: '[ribbitkegul.tistory.com] [미국행사] 사이버 먼데이 - Cyber Monday',
        url: 'https://ribbitkegul.tistory.com/110'
    });

    // Also verify inline emoji heading
    const inlineEmoji = '본문입니다.\n\n### 📖 출처\n1. https://example.com/a';
    const parsedInline = splitAssistantSources(inlineEmoji);
    assert.equal(parsedInline.bodyText, '본문입니다.');
    assert.deepEqual(parsedInline.sources, [{ title: 'https://example.com/a', url: 'https://example.com/a' }]);
});

test('desktop task cards render live preview, stop button, and escaped HITL confirmation actions', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function desktopTaskMarkup(');
    const end = source.indexOf('\nfunction renderDesktopTask(', start);
    const context = { escapeHtml: value => String(value).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;') };
    runInNewContext(source.slice(start, end), context);

    const runningHtml = context.desktopTaskMarkup({
        goal: '메일 확인',
        status: 'running',
        request_id: 'req-42',
        preview_url: '/api/computer/screenshots/abc-123.png',
        steps: [{ title: '화면 관찰', done_when: '목록 표시', status: 'in_progress' }]
    });
    assert.ok(runningHtml.includes('data-task-abort="req-42"'));
    assert.ok(runningHtml.includes('/api/computer/screenshots/abc-123.png'));

    const confirmHtml = context.desktopTaskMarkup({
        goal: '메일 전송',
        status: 'awaiting_confirmation',
        steps: [{ title: '전송 클릭', done_when: '전송 완료', status: 'in_progress' }],
        pending_confirmation: {
            confirmation_id: 'cf-99',
            tool: 'computer_click',
            action_summary: 'Mail의 "보내기" <img onerror=x> 클릭',
            risk_reason: '외부 전송 전 승인이 필요합니다.',
            preview_url: '/api/computer/screenshots/target-99.png',
            takeover_recommended: false
        }
    });
    assert.ok(confirmHtml.includes('승인 대기'));
    assert.ok(confirmHtml.includes('data-confirm-decision="approve"'));
    assert.ok(confirmHtml.includes('data-confirm-decision="takeover_done"'));
    assert.ok(confirmHtml.includes('data-confirm-decision="deny"'));
    assert.ok(confirmHtml.includes('data-confirm-decision="abort"'));
    assert.ok(confirmHtml.includes('/api/computer/screenshots/target-99.png'));
    assert.ok(!confirmHtml.includes('<img onerror=x>'));
});

test('partial completion overrides earlier activity and clears stale native continuity', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function applyServerCompletion(');
    const end = source.indexOf('function finalizeStream(', start);
    const stateful = { lastResponseId: 'resp_old' };
    let outcome;
    const context = {
        AppState: { chat: { stateful }, session: { replay: { messageBuffers: new Map() } } },
        parseFiniteMs: () => 0,
        finalizeActivityShell: (_, options) => { outcome = options; },
        getAssistantMessageParts: () => ({}),
        finalizeMessageContent() {}, upsertChatMessageState() {}, setAssistantActionBarReady() {}
    };
    runInNewContext(source.slice(start, end), context);
    const ctx = { elementId: 'a', processingFinalized: true };
    context.applyServerCompletion({ mode: 'stateful', partial: true, response_id: '', final_assistant_content: 'unfinished' }, ctx);
    assert.equal(outcome.outcome, 'stopped');
    assert.equal(outcome.force, true);
    assert.equal(stateful.lastResponseId, null);
    assert.equal(ctx.fullText, 'unfinished');
});
