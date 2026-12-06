import assert from 'node:assert/strict';
import test from 'node:test';
import './app-activity-label.js';

const api = globalThis.DKSTActivityLabel;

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
