import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';
import './app-activity-label.js';

const api = globalThis.DKSTActivityLabel;

test('collapsed activity header follows specific stages across generic reasoning events and resets for a new run', () => {
    const source = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const start = source.indexOf('function applyActivityShellActivity(');
    const end = source.indexOf('\nfunction startActivityShell(', start);
    const context = {};
    runInNewContext(source.slice(start, end), context);
    const shell = { dataset: { activityPhase: 'preparing', activitySummary: '', finalized: 'false' } };
    const update = (options) => context.applyActivityShellActivity(shell, options);
    const label = () => api.formatLiveActivityLabel({
        phase: shell.dataset.activityPhase, summary: shell.dataset.activitySummary, durationText: '2초'
    });

    update({ phase: 'thinking', summary: '' });
    assert.equal(label(), '생각 중 2초');
    for (const summary of ['Skill: 날씨 조회...', 'Search Web: 서울 날씨...', 'Read Web Page: example.com...', '검색창 클릭...', '답변 정리 중...']) {
        update({ phase: 'working', summary });
        for (const event of [
            { phase: 'thinking', summary: '' }, // direct SSE reasoning delta
            { phase: 'thinking' }, // replay/poll reasoning delta
            { phase: 'reading', summary: '' }, // provider prefill progress
            { elapsedMs: 2000 } // timer anchor update
        ]) {
            update(event);
            assert.equal(label(), `${summary} · 2초`);
        }
    }
    // A completed tool is replaced by response preparation, never left running.
    assert.equal(label(), '답변 정리 중... · 2초');
    shell.dataset.finalized = 'true';
    update({ phase: 'thinking', summary: '' });
    assert.equal(label(), '생각 중 2초');
    shell.dataset.finalized = 'false';
    update({ phase: 'working', summary: 'Search Web...' });
    update({ phase: 'preparing', reset: true });
    assert.equal(label(), '답변 준비 중 2초');
});

test('formatLiveActivityLabel shows specific current tool in a single line when summary is present', () => {
    assert.equal(
        api.formatLiveActivityLabel({
            phase: 'working',
            summary: 'Search Web: 서울 날씨...',
            durationText: '2.4초',
            thinkingLabel: '생각 중',
            workingLabel: '작업 중'
        }),
        'Search Web: 서울 날씨... · 2.4초'
    );

    assert.equal(
        api.formatLiveActivityLabel({
            phase: 'thinking',
            summary: '',
            durationText: '1.2초',
            thinkingLabel: '생각 중',
            workingLabel: '작업 중'
        }),
        '생각 중 1.2초'
    );

    assert.equal(
        api.formatLiveActivityLabel({
            phase: 'preparing',
            summary: '',
            durationText: '0.4초',
            preparingLabel: '답변 준비 중',
            readingLabel: '입력 읽는 중',
            thinkingLabel: '생각 중',
            workingLabel: '작업 중'
        }),
        '답변 준비 중 0.4초'
    );

    assert.equal(
        api.formatLiveActivityLabel({
            phase: 'reading',
            summary: '',
            durationText: '0.9초',
            preparingLabel: '답변 준비 중',
            readingLabel: '입력 읽는 중',
            thinkingLabel: '생각 중',
            workingLabel: '작업 중'
        }),
        '입력 읽는 중 0.9초'
    );
});

test('describeToolActivity formats recognizable tool names with ellipsis and optional detail', () => {
    assert.equal(
        api.describeToolActivity('search_web', null, 'ko'),
        'Search Web...'
    );
    assert.equal(
        api.describeToolActivity('search_web', { query: '오늘 서울 날씨' }, 'ko'),
        'Search Web: 오늘 서울 날씨...'
    );
    assert.equal(
        api.describeToolActivity('read_web_page', { url: 'https://example.com/news/today' }, 'ko'),
        'Read Web Page: example.com/news/today...'
    );
    assert.equal(
        api.describeToolActivity('read_buffered_source', { source_id: 'src-1' }, 'ko'),
        'Read Buffered Source: src-1...'
    );
    assert.equal(
        api.describeToolActivity('execute_command', { command: 'ls -la' }, 'ko'),
        'Execute Command: ls -la...'
    );
    assert.equal(
        api.describeToolActivity('custom_calendar_lookup', { query: '회의 일정' }, 'ko'),
        'Custom Calendar Lookup: 회의 일정...'
    );
});

test('describeSkillActivity formats single and multiple skills cleanly', () => {
    assert.equal(
        api.describeSkillActivity([{ display_name: '날씨 조회' }], 'ko'),
        'Skill: 날씨 조회...'
    );
    assert.equal(
        api.describeSkillActivity([{ display_name: '날씨 조회' }, { name: 'calendar' }], 'ko'),
        'Skill: 날씨 조회 외 1개...'
    );
    assert.equal(
        api.describeSkillActivity([{ display_name: 'Weather' }], 'en'),
        'Skill: Weather...'
    );
});

test('describeDesktopTaskActivity picks active in-progress step', () => {
    assert.equal(
        api.describeDesktopTaskActivity({
            goal: '브라우저 열기',
            steps: [
                { title: '화면 확인', status: 'completed' },
                { title: '검색창 클릭', status: 'in_progress' }
            ]
        }, 'ko'),
        '검색창 클릭...'
    );
});

test('describePostToolActivity keeps completed tool context instead of falling back to generic preparing label', () => {
    assert.equal(
        api.describePostToolActivity('en', 'execute_command'),
        'Analyzing Execute Command...'
    );
    assert.equal(
        api.describePostToolActivity('ko', 'execute_command'),
        'Execute Command 결과 처리 중...'
    );
    assert.equal(
        api.describePostToolActivity('en'),
        'Preparing response...'
    );
    assert.equal(
        api.describeToolActivity('show_file_in_chat', { path: '~/Desktop/image.jpg' }, 'ko'),
        'Show File in Chat: ~/Desktop/image.jpg...'
    );
});
