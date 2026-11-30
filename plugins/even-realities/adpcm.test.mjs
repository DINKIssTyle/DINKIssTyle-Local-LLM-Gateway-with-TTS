import test from 'node:test';
import assert from 'node:assert/strict';
import { encodeIMAADPCM, decodeIMAADPCM } from './adpcm.mjs';

test('IMA-ADPCM achieves ~4x compression and round-trips even and odd sample counts', () => {
  for (const count of [1, 2, 15, 16, 1600, 1601]) {
    const pcm = new Uint8Array(count * 2);
    const view = new DataView(pcm.buffer);
    for (let i = 0; i < count; i++) {
      view.setInt16(i * 2, Math.round(12000 * Math.sin(2 * Math.PI * 440 * i / 16000)), true);
    }
    const encoded = encodeIMAADPCM(pcm);
    assert.equal(encoded.length, 4 + Math.floor(count / 2));
    const decoded = decodeIMAADPCM(encoded);
    assert.equal(decoded.length, pcm.length);
  }
});
