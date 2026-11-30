import test from 'node:test';
import assert from 'node:assert/strict';
import { KWSClient, englishKWSKeywords, kwsWebSocketUrl } from './kws-client.mjs';

test('englishKWSKeywords filters non-ASCII and deduplicates case-insensitively', () => {
  assert.deepEqual(englishKWSKeywords(['이디스', 'Edith', 'edith', 'Hey Edith']), ['Edith', 'Hey Edith']);
  assert.deepEqual(englishKWSKeywords(['이븐', '이디스']), []);
});

test('kwsWebSocketUrl maps http and https to ws and wss', () => {
  assert.equal(kwsWebSocketUrl('http://127.0.0.1:8080/'), 'ws://127.0.0.1:8080/api/stt/kws/ws');
  assert.equal(kwsWebSocketUrl('https://gw.local:8443'), 'wss://gw.local:8443/api/stt/kws/ws');
});

test('KWSClient authenticates, batches PCM frames, emits debounced wake, and closes cleanly', () => {
  const sent = [];
  let socket = null;
  let clock = 10000;
  const wakes = [];
  const statuses = [];

  const client = new KWSClient({
    createSocket: (url) => {
      socket = {
        url,
        bufferedAmount: 0,
        closed: false,
        send(data) { sent.push(data); },
        close() { this.closed = true; },
      };
      return socket;
    },
    onWake: (evt) => wakes.push(evt),
    onStatus: (st) => statuses.push(st),
    minChunkBytes: 3200,
    debounceMs: 1200,
    now: () => clock,
  });

  const started = client.connect({
    serverUrl: 'http://127.0.0.1:8080',
    token: 'tok-123',
    keywords: ['이디스', 'Edith', 'Hey Edith'],
  });
  assert.equal(started, true);
  assert.equal(socket.url, 'ws://127.0.0.1:8080/api/stt/kws/ws');

  socket.onopen();
  assert.equal(sent.length, 1);
  assert.deepEqual(JSON.parse(sent[0]), {
    type: 'auth',
    token: 'tok-123',
    keywords: ['Edith', 'Hey Edith'],
    score: 1.5,
    threshold: 0.25,
    codec: 'pcm',
  });

  socket.onmessage({ data: JSON.stringify({ type: 'ready', keywords: ['Edith', 'Hey Edith'], codec: 'pcm' }) });
  assert.equal(client.ready, true);
  assert.equal(statuses.at(-1).state, 'ready');

  // Sub-threshold chunks accumulate before sending.
  client.sendPCM(new Uint8Array(1600));
  assert.equal(sent.length, 1);
  client.sendPCM(new Uint8Array(1600));
  assert.equal(sent.length, 2);
  assert.equal(sent[1].length, 3200);

  // Wake fires once and debounces rapid duplicate.
  socket.onmessage({ data: JSON.stringify({ type: 'wake', keyword: 'Edith', at: clock }) });
  clock += 400;
  socket.onmessage({ data: JSON.stringify({ type: 'wake', keyword: 'Edith', at: clock }) });
  assert.equal(wakes.length, 1);
  assert.equal(wakes[0].keyword, 'Edith');

  // After debounce window, wake fires again.
  clock += 1000;
  socket.onmessage({ data: JSON.stringify({ type: 'wake', keyword: 'Hey Edith', at: clock }) });
  assert.equal(wakes.length, 2);
  assert.equal(wakes[1].keyword, 'Hey Edith');

  client.close();
  assert.equal(client.ready, false);
  assert.equal(socket.closed, true);
});

test('KWSClient silenceGate suppresses silence, flushes pre-roll on speech, and encodes ADPCM (~4x smaller)', () => {
  const sent = [];
  let socket = null;
  const client = new KWSClient({
    createSocket: (url) => {
      socket = { url, bufferedAmount: 0, send(data) { sent.push(data); }, close() {} };
      return socket;
    },
    minChunkBytes: 3200,
    preRollMaxBytes: 3200,
    hangoverBytes: 6400,
  });

  client.connect({
    serverUrl: 'http://127.0.0.1:8080',
    token: 'tok',
    keywords: ['Edith'],
    codec: 'adpcm',
    silenceGate: true,
  });
  socket.onopen();
  socket.onmessage({ data: JSON.stringify({ type: 'ready', keywords: ['Edith'], codec: 'adpcm' }) });
  assert.equal(sent.length, 1);

  // Pure silence sends nothing.
  client.sendPCM(new Uint8Array(3200), { speech: false });
  client.sendPCM(new Uint8Array(3200), { speech: false });
  assert.equal(sent.length, 1);

  // Speech flushes pre-roll (3200) + speech (3200) = 6400 PCM -> 1604 ADPCM bytes!
  client.sendPCM(new Uint8Array(3200), { speech: true });
  assert.equal(sent.length, 2);
  assert.equal(sent[1].length, 1604);

  // Hangover expires after 6400 silent bytes and sends reset.
  client.sendPCM(new Uint8Array(3200), { speech: false });
  client.sendPCM(new Uint8Array(3200), { speech: false });
  assert.equal(JSON.parse(sent.at(-1)).type, 'reset');

  // Subsequent silence sends nothing again.
  const afterResetCount = sent.length;
  client.sendPCM(new Uint8Array(3200), { speech: false });
  assert.equal(sent.length, afterResetCount);
});
