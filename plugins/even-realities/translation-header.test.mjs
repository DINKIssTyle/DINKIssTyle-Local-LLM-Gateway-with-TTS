import assert from 'node:assert/strict';
import { getTextWidth } from '@evenrealities/pretext';
import { rightAlignedStatusText, modeHeaderText, translationHeaderText, hudNoticeText, stripToolTagsForGlasses, stripSourcesForGlasses } from './hud-status.mjs';

const base = { source: 'en', target: 'ko', running: true, micOn: true };
const prompt = translationHeaderText({ ...base, phase: '프롬프트 처리 중 (32%)' });
assert.equal(prompt, '[EN ⇔ KO] ● 처리 중... 32%');
assert.equal(hudNoticeText(prompt), prompt, 'percentage must fit without truncation');
assert.ok(getTextWidth(prompt) <= 396);

for (const phase of ['생각 중.', '생각 중..', '생각 중...', '답변 작성 중', '프롬프트 처리 중 (100%)']) {
    assert.ok(translationHeaderText({ ...base, phase }).startsWith('[EN ⇔ KO] ● '));
}
assert.equal(translationHeaderText({ ...base, phase: '생각 중.' }), translationHeaderText({ ...base, phase: '생각 중...' }), 'animated dots must not move the header');
assert.equal(translationHeaderText({ source: 'auto', target: 'ko', micOn: false }), '[AUTO ⇔ KO] ○ 음성인식 꺼짐');
assert.equal(translationHeaderText({ source: 'ko', target: 'en', micOn: true, phase: '예상답변 생성 중', elapsedSec: 2 }), '[KO ⇔ EN] ● 예상답변 생성 중... 2초');
assert.equal(translationHeaderText({ ...base, error: '오류' }), '[EN ⇔ KO] ● 오류');
assert.equal(translationHeaderText({ ...base, source: 'ko', target: 'en', translating: true }), '[KO ⇔ EN] ● 번역 중...');

// AI mode scenarios
assert.equal(modeHeaderText({ mode: 'ai', micOn: true, trigger: '이븐', phase: '생각 중', elapsedSec: 2 }), '[AI 이븐] ● 생각 중... 2초');
assert.equal(modeHeaderText({ mode: 'ai', micOn: true, trigger: '이븐', phase: '웹 검색 중', elapsedSec: 3 }), '[AI 이븐] ● 처리 중... 3초');
assert.equal(modeHeaderText({ mode: 'ai', micOn: false, trigger: '이븐' }), '[AI 이븐] ○ 음성인식 꺼짐');
assert.equal(modeHeaderText({ mode: 'ai', micOn: true, trigger: '이븐' }), '[AI 이븐] ● 듣는 중');
assert.equal(modeHeaderText({ mode: 'ai', micOn: true }), '[AI] ● 듣는 중');

// CHAT mode scenarios
assert.equal(modeHeaderText({ mode: 'chat', micOn: true, phase: '도구 실행 중', elapsedSec: 3 }), '[CHAT] ● 처리 중... 3초');
assert.equal(modeHeaderText({ mode: 'chat', micOn: false }), '[CHAT] ○ 음성인식 꺼짐');

// Compact mode (AI & CHAT)
assert.equal(modeHeaderText({ mode: 'ai', compact: true, micOn: true, phase: '생각 중', elapsedSec: 2 }), '● 생각 중... 2초');
assert.equal(modeHeaderText({ mode: 'chat', compact: true, micOn: true, phase: '처리 중', elapsedSec: 3 }), '● 처리 중... 3초');
assert.equal(modeHeaderText({ mode: 'chat', compact: true, micOn: false }), '○ 음성인식 꺼짐');

for (const battery of [0, 9, 75, 100, undefined]) {
    const date = new Date(2026, 10, 13, 16, 14), text = rightAlignedStatusText(battery, date);
    assert.ok(text.startsWith(' '));
    assert.ok(getTextWidth(text) <= 174);
    assert.ok(174 - getTextWidth(text) < getTextWidth(' ') + .01, 'right edge must remain within one native space glyph');
    assert.match(text.trim(), /^16:14 \| /);
}

assert.equal(stripToolTagsForGlasses('<tool_call>{"name":"search_web","arguments":{"query":"날씨"}}</tool_call>서울은 맑음입니다.'), '서울은 맑음입니다.');
assert.equal(stripToolTagsForGlasses('<search_web>{"query":"환율"}</search_web>'), '');
assert.equal(stripToolTagsForGlasses('잠시 확인 중<tool_call><function=read_web_page><parameter=url>https://a.b'), '잠시 확인 중');
assert.equal(stripSourcesForGlasses('<|call:search_web|>{"query":"test"}<|end|>결과는 10입니다.'), '결과는 10입니다.');
console.log('PASS: pure-text headers for AI, CHAT, compact, and translate modes');
