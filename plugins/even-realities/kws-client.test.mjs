import test from 'node:test';
import assert from 'node:assert/strict';
import { KWSClient, englishKWSKeywords, filterKWSKeywords, kwsWebSocketUrl } from './kws-client.mjs';

test('filterKWSKeywords supports en, ko, and zh-en models', () => {
  assert.deepEqual(englishKWSKeywords(['이디스', 'Edith', 'edith', 'Hey Edith']), ['Edith', 'Hey Edith']);
  assert.deepEqual(filterKWSKeywords(['Edith', '이디스', '헤이 이디스'], 'ko'), ['이디스', '헤이 이디스']);
  assert.deepEqual(filterKWSKeywords(['이디스', '你好', 'Edith'], 'zh-en'), ['你好', 'Edith']);
});

test('kwsWebSocketUrl maps http and https to ws and wss', () => {
  assert.equal(kwsWebSocketUrl('http://127.0.0.1:8080/'), 'ws://127.0.0.1:8080/api/stt/kws/ws');
  assert.equal(kwsWebSocketUrl('https://gw.local:8443'), 'wss://gw.local:8443/api/stt/kws/ws');
});

test('KWSClient authenticates, sends keepalive ping, auto-reconnects on drop, and closes cleanly', () => {
  const sent = [];
  const sockets = [];
  const timers = [];
  const intervals = [];
  let clock = 10000;
  const wakes = [];

  const client = new KWSClient({
    createSocket: (url) => {
      const s = { url, bufferedAmount: 0, closed: false, send(data) { sent.push(data); }, close() { this.closed = true; } };
      sockets.push(s);
      return s;
    },
    onWake: (evt) => wakes.push(evt),
    minChunkBytes: 3200,
    debounceMs: 1200,
    pingIntervalMs: 30000,
    setTimer: (fn) => { timers.push(fn); return timers.length; },
    clearTimer: () => {},
    setKeepalive: (fn) => { intervals.push(fn); return intervals.length; },
    clearKeepalive: () => {},
    now: () => clock,
  });

  const started = client.connect({
    serverUrl: 'http://127.0.0.1:8080',
    token: 'tok-123',
    keywords: ['이디스', '헤이 이디스'],
    model: 'ko',
  });
  assert.equal(started, true);
  sockets[0].onopen();
  assert.deepEqual(JSON.parse(sent[0]), {
    type: 'auth',
    token: 'tok-123',
    keywords: ['이디스', '헤이 이디스'],
    score: 1.5,
    threshold: 0.25,
    codec: 'pcm',
    model: 'ko',
  });

  sockets[0].onmessage({ data: JSON.stringify({ type: 'ready', keywords: ['이디스', '헤이 이디스'], codec: 'pcm', model: 'ko' }) });
  assert.equal(client.ready, true);

  // Keepalive ping fires while idle.
  assert.equal(intervals.length, 1);
  intervals[0]();
  assert.deepEqual(JSON.parse(sent.at(-1)), { type: 'ping' });

  // Unexpected close schedules auto-reconnect.
  sockets[0].onclose();
  assert.equal(client.ready, false);
  assert.equal(timers.length, 1);
  timers[0]();
  assert.equal(sockets.length, 2);

  client.close();
  assert.equal(client.ready, false);
  assert.equal(sockets[1].closed, true);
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
    pingIntervalMs: 0,
  });

  client.connect({
    serverUrl: 'http://127.0.0.1:8080',
    token: 'tok',
    keywords: ['Edith'],
    codec: 'adpcm',
    model: 'en',
    silenceGate: true,
  });
  socket.onopen();
  socket.onmessage({ data: JSON.stringify({ type: 'ready', keywords: ['Edith'], codec: 'adpcm', model: 'en' }) });
  assert.equal(sent.length, 1);

  client.sendPCM(new Uint8Array(3200), { speech: false });
  client.sendPCM(new Uint8Array(3200), { speech: false });
  assert.equal(sent.length, 1);

  client.sendPCM(new Uint8Array(3200), { speech: true });
  assert.equal(sent.length, 2);
  assert.equal(sent[1].length, 1604);

  client.sendPCM(new Uint8Array(3200), { speech: false });
  client.sendPCM(new Uint8Array(3200), { speech: false });
  assert.equal(JSON.parse(sent.at(-1)).type, 'reset');

  const afterResetCount = sent.length;
  client.sendPCM(new Uint8Array(3200), { speech: false });
  assert.equal(sent.length, afterResetCount);
});
