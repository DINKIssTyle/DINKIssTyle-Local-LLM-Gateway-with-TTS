import assert from 'node:assert/strict';
import test from 'node:test';
import './app-export.js';

const exporter = globalThis.DKSTChatExport;

test('serializeChatToMarkdown excludes system messages and strips thinking by default', () => {
    const messages = [
        { role: 'system', content: 'Stateful context compacted' },
        { role: 'user', content: '서울 날씨 알려줘' },
        { role: 'assistant', content: '<think>내부 추론 내용</think>\n오늘 서울은 맑습니다.' }
    ];
    const md = exporter.serializeChatToMarkdown(messages, {
        includeHeader: true,
        includeReasoning: false,
        modelName: '[oMLX] Qwen4-35B-A3B',
        language: 'ko',
        exportedAt: new Date(2026, 11, 7, 1, 30)
    });

    assert.ok(md.includes('# DKST LLM Chat'));
    assert.ok(md.includes('[oMLX] Qwen4-35B-A3B'));
    assert.ok(md.includes('## User\n\n서울 날씨 알려줘'));
    assert.ok(md.includes('## Assistant\n\n오늘 서울은 맑습니다.'));
    assert.ok(!md.includes('내부 추론 내용'));
    assert.ok(!md.includes('Stateful context compacted'));
});

test('serializeChatToMarkdown includes reasoning in details block when requested', () => {
    const messages = [
        { role: 'user', content: '비교표 정리해줘' },
        { role: 'assistant', content: '<think>단계 1 검토</think>\n| A | B |\n|---|---|\n| 1 | 2 |' }
    ];
    const md = exporter.serializeChatToMarkdown(messages, {
        includeHeader: false,
        includeReasoning: true,
        language: 'ko'
    });

    assert.ok(!md.includes('# DKST LLM Chat'));
    assert.ok(md.includes('<details>'));
    assert.ok(md.includes('<summary>생각 과정</summary>'));
    assert.ok(md.includes('단계 1 검토'));
    assert.ok(md.includes('| A | B |'));
});

test('buildExportFilename formats single and multi-page filenames cleanly', () => {
    const date = new Date(2026, 11, 7, 9, 5, 3);
    assert.equal(exporter.buildExportFilename('markdown', 0, 1, date), 'dkst-chat-20261207-090503.md');
    assert.equal(exporter.buildExportFilename('png', 0, 1, date), 'dkst-chat-20261207-090503.png');
    assert.equal(exporter.buildExportFilename('jpeg', 1, 3, date), 'dkst-chat-20261207-090503-p2.jpg');
    assert.equal(exporter.buildExportFilename('webp', 2, 3, date), 'dkst-chat-20261207-090503-p3.webp');
});

test('partitionMessageHeights splits long conversations cleanly at message boundaries', () => {
    const pages = exporter.partitionMessageHeights([1200, 1500, 1800, 1400, 900], 3500, 200);
    assert.deepEqual(pages, [
        [0, 1],
        [2, 3],
        [4]
    ]);
});

test('computeMaxPageCssHeight respects WebP and Safari canvas area limits', () => {
    const pngHigh = exporter.computeMaxPageCssHeight('png', 820, 2);
    const webpHigh = exporter.computeMaxPageCssHeight('webp', 820, 2);
    assert.ok(pngHigh > 1200 && pngHigh <= 4000);
    assert.ok(webpHigh <= 8000);
});
