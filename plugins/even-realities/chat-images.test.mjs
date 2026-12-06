import assert from 'node:assert/strict';
import test from 'node:test';
import {chatImageContainers, fitChatImage, isSupportedChatImageType, splitChatImages} from './chat-images.mjs';

const screenshot = suffix => '/api/computer/screenshots/0123456789ab-' + suffix.repeat(24) + '.png';
const chatMedia = (suffix, ext = 'png') => '/api/chat-media/0123456789ab-' + suffix.repeat(24) + '.' + ext;

test('extracts only protected Gateway screenshots and chat-media images, deduplicating and limiting the preview', () => {
  const result = splitChatImages([
    'Answer',
    `![first](${screenshot('a')}) ![duplicate](${screenshot('a')})`,
    `![second](${chatMedia('b', 'jpg')}) ![third](${chatMedia('c', 'webp')})`,
    '![external](https://example.invalid/x.png)',
    '![relative](/api/computer/screenshots/invalid.png)',
    '![badmedia](/api/chat-media/invalid.jpg)',
  ].join('\n'));
  assert.deepEqual(result.paths, [screenshot('a'), chatMedia('b', 'jpg')]);
  assert.deepEqual(result.captions, ['first', 'second']);
  assert.match(result.text, /^Answer/);
  assert.match(result.text, /https:\/\/example\.invalid/);
  assert.doesNotMatch(result.text, /third/);
});

test('supports all gateway chat-media extensions and MIME types', () => {
  const exts = ['png', 'jpg', 'webp', 'gif', 'svg'];
  for (const ext of exts) {
    const path = chatMedia('d', ext);
    const result = splitChatImages(`차트입니다\n\n![매출 차트](${path})`);
    assert.deepEqual(result.paths, [path]);
    assert.deepEqual(result.captions, ['매출 차트']);
    assert.equal(result.text, '차트입니다');
  }
  assert.equal(isSupportedChatImageType('image/png'), true);
  assert.equal(isSupportedChatImageType('image/jpeg; charset=binary'), true);
  assert.equal(isSupportedChatImageType('image/webp'), true);
  assert.equal(isSupportedChatImageType('image/gif'), true);
  assert.equal(isSupportedChatImageType('image/svg+xml; charset=utf-8'), true);
  assert.equal(isSupportedChatImageType('text/html'), false);
  assert.equal(isSupportedChatImageType('application/octet-stream'), false);
});

test('letterboxes captures within SDK dimensions and centers one or two containers', () => {
  assert.deepEqual(fitChatImage(1920, 1080), {x: 16, y: 0, width: 256, height: 144});
  assert.deepEqual(fitChatImage(720, 1440), {x: 108, y: 0, width: 72, height: 144});
  assert.deepEqual(fitChatImage(2400, 600), {x: 0, y: 36, width: 288, height: 72});
  assert.deepEqual(chatImageContainers(1).map(c => c.xPosition), [144]);
  assert.deepEqual(chatImageContainers(2).map(c => [c.xPosition, c.width, c.height]), [[0, 288, 144], [288, 288, 144]]);
});
