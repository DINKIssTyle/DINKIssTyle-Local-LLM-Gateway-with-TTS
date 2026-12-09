import test from 'node:test';
import assert from 'node:assert/strict';
import { requestOneShotLocation } from './one-shot-location.mjs';

test('requestOneShotLocation uses Even Hub bridge.getAppLocation without touching browser geolocation', async () => {
  let geoCalled = false;
  let capturedOpts = null;
  const bridge = {
    async getAppLocation(opts) {
      capturedOpts = opts;
      return { latitude: 37.5665, longitude: 126.978, accuracy: 12 };
    },
  };
  const geo = {
    getCurrentPosition() {
      geoCalled = true;
    },
  };
  const result = await requestOneShotLocation({ bridge, geolocation: geo, timeoutMs: 1200 });
  assert.deepEqual(JSON.parse(result), { lat: 37.5665, lon: 126.978, acc: 12 });
  assert.equal(capturedOpts.accuracy, 'medium');
  assert.equal(capturedOpts.timeoutMs, 1200);
  assert.equal(geoCalled, false);
});

test('requestOneShotLocation does not fall back to browser geolocation when bridge returns null', async () => {
  let geoCalled = false;
  const bridge = { async getAppLocation() { return null; } };
  const geo = { getCurrentPosition() { geoCalled = true; } };
  assert.equal(await requestOneShotLocation({ bridge, geolocation: geo }), null);
  assert.equal(geoCalled, false);
});

test('requestOneShotLocation falls back to browser geolocation when bridge is absent', async () => {
  const geo = {
    getCurrentPosition(success) {
      success({ coords: { latitude: 37.5665, longitude: 126.978, accuracy: 18 } });
    },
  };
  const result = await requestOneShotLocation({ bridge: null, geolocation: geo, timeoutMs: 500 });
  assert.deepEqual(JSON.parse(result), { lat: 37.5665, lon: 126.978, acc: 18 });
});

test('requestOneShotLocation respects abort signal and timeout', async () => {
  const hangingBridge = { getAppLocation: () => new Promise(() => {}) };
  const ac = new AbortController();
  const pending = requestOneShotLocation({ bridge: hangingBridge, signal: ac.signal, timeoutMs: 5000 });
  ac.abort();
  assert.equal(await pending, null);

  const timedOut = await requestOneShotLocation({ bridge: hangingBridge, timeoutMs: 200 });
  assert.equal(timedOut, null);
});
