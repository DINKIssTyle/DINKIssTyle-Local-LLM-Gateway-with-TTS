import test from 'node:test';
import assert from 'node:assert/strict';
import { AIChatHistory, AI_CHAT_HISTORY_DEFAULTS, formatChatToolLabel, horizontalHUDRule } from './ai-chat-history.mjs';

test('AIChatHistory right-aligns user messages and shows single-line live/completed AI status on the left', () => {
  let clock = 10000;
  const history = new AIChatHistory({ visibleLines: 6, now: () => clock });
  history.startTurn('t1', '주간 날씨에 대해서 찾아보고 일주일 동안 비가 오는 날짜들을 알려줘');
  clock += 3000;
  history.setStatus('t1', `${formatChatToolLabel('search_web')}...`);
  history.setAnswer('t1', '날씨를 알아볼게요');

  let win = history.window(6);
  const lines = win.fullText.split('\n');
  // User lines are right-aligned with leading spaces (no "나:" prefix)
  assert.ok(lines[0].startsWith(' '), 'user message should be right-aligned with leading spaces');
  assert.doesNotMatch(win.fullText, /^나:/m);
  assert.match(win.fullText, /^Search Web\.\.\. · 3초$/m);
  assert.match(win.fullText, /^날씨를 알아볼게요$/m);

  // Completed turn freezes elapsed seconds and shows 작업 완료
  clock += 10000;
  history.setAnswer('t1', '다음주에는 비가 오는 날이 없습니다.');
  history.finishTurn('t1');
  clock += 5000;

  win = history.window(6);
  assert.match(win.fullText, /^작업 완료 · 13초$/m);
  assert.match(win.fullText, /^다음주에는 비가 오는 날이 없습니다\.$/m);
});

test('AIChatHistory bounds turns, lines, chars, and wire payload to SDK limits', () => {
  const history = new AIChatHistory();
  for (let i = 1; i <= 15; i += 1) {
    history.startTurn(`t${i}`, `질문 ${i}: ${'가나다라마바사 '.repeat(8)}`);
    history.setStatus(`t${i}`, 'Search Web...');
    history.setAnswer(`t${i}`, `답변 ${i}: ${'테스트 응답 문장입니다. '.repeat(10)}`);
    history.finishTurn(`t${i}`);
  }

  assert.equal(history.length, AI_CHAT_HISTORY_DEFAULTS.maxTurns);
  const win = history.window(6);
  assert.ok(win.totalLines <= AI_CHAT_HISTORY_DEFAULTS.maxLines);
  assert.ok(win.fullText.length <= AI_CHAT_HISTORY_DEFAULTS.maxChars);
  assert.ok(win.visibleText.length <= AI_CHAT_HISTORY_DEFAULTS.maxWireChars);
  assert.equal(win.lines.length, 6);
  assert.ok(horizontalHUDRule(570).length >= 10);
});

test('AIChatHistory scrolls up to read older turns and re-enables follow at bottom', () => {
  const history = new AIChatHistory({ visibleLines: 4 });
  for (let i = 1; i <= 4; i += 1) {
    history.startTurn(`t${i}`, `질문 ${i}`);
    history.setAnswer(`t${i}`, `답변 ${i}`);
    history.finishTurn(`t${i}`);
  }

  const bottom = history.window(4);
  assert.equal(bottom.follow, true);
  assert.equal(bottom.offsetLine, bottom.maxOffset);

  const up = history.scroll(-2, 4);
  assert.equal(up.follow, false);
  assert.equal(up.offsetLine, Math.max(0, bottom.maxOffset - 2));

  const backDown = history.scroll(5, 4);
  assert.equal(backDown.follow, true);
  assert.equal(backDown.offsetLine, backDown.maxOffset);
});
