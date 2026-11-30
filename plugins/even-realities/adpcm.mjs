const IMA_INDEX_TABLE = new Int8Array([
  -1, -1, -1, -1, 2, 4, 6, 8,
  -1, -1, -1, -1, 2, 4, 6, 8,
]);

const IMA_STEP_TABLE = new Int16Array([
  7, 8, 9, 10, 11, 12, 13, 14, 16, 17,
  19, 21, 23, 25, 28, 31, 34, 37, 41, 45,
  50, 55, 60, 66, 73, 80, 88, 97, 107, 118,
  130, 143, 157, 173, 190, 209, 230, 253, 279, 307,
  337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
  876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066,
  2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358,
  5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899,
  15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767,
]);

export function encodeIMAADPCM(pcmBytes) {
  const bytes = pcmBytes instanceof Uint8Array ? pcmBytes : new Uint8Array(pcmBytes);
  const samples = Math.floor(bytes.length / 2);
  if (samples === 0) return new Uint8Array(0);
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const first = view.getInt16(0, true);
  const nibbles = samples - 1;
  const out = new Uint8Array(4 + ((nibbles + 1) >> 1));
  const outView = new DataView(out.buffer);
  outView.setInt16(0, first, true);
  out[2] = 0;
  out[3] = (nibbles & 1) ? 1 : 0;

  let predictor = first;
  let index = 0;
  for (let i = 0; i < nibbles; i++) {
    const sample = view.getInt16((i + 1) * 2, true);
    let step = IMA_STEP_TABLE[index];
    let diff = sample - predictor;
    let code = 0;
    if (diff < 0) {
      code = 8;
      diff = -diff;
    }
    let vpdiff = step >> 3;
    if (diff >= step) {
      code |= 4;
      diff -= step;
      vpdiff += step;
    }
    step >>= 1;
    if (diff >= step) {
      code |= 2;
      diff -= step;
      vpdiff += step;
    }
    step >>= 1;
    if (diff >= step) {
      code |= 1;
      vpdiff += step;
    }
    predictor = (code & 8) ? predictor - vpdiff : predictor + vpdiff;
    if (predictor > 32767) predictor = 32767;
    else if (predictor < -32768) predictor = -32768;
    index += IMA_INDEX_TABLE[code];
    if (index < 0) index = 0;
    else if (index > 88) index = 88;

    const byteIdx = 4 + (i >> 1);
    if ((i & 1) === 0) out[byteIdx] = code & 0x0f;
    else out[byteIdx] |= (code & 0x0f) << 4;
  }
  return out;
}

export function decodeIMAADPCM(data) {
  const bytes = data instanceof Uint8Array ? data : new Uint8Array(data);
  if (bytes.length < 4) throw new Error('invalid ADPCM block');
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  let predictor = view.getInt16(0, true);
  let index = bytes[2];
  if (index > 88) throw new Error('invalid ADPCM step index');
  const oddTail = (bytes[3] & 1) === 1;
  let nibbles = (bytes.length - 4) * 2;
  if (oddTail) {
    if (nibbles === 0) throw new Error('invalid ADPCM odd-tail flag');
    nibbles -= 1;
  }
  const out = new Uint8Array((1 + nibbles) * 2);
  const outView = new DataView(out.buffer);
  outView.setInt16(0, predictor, true);
  for (let i = 0; i < nibbles; i++) {
    const b = bytes[4 + (i >> 1)];
    const code = (i & 1) === 0 ? (b & 0x0f) : ((b >> 4) & 0x0f);
    const step = IMA_STEP_TABLE[index];
    let vpdiff = step >> 3;
    if (code & 4) vpdiff += step;
    if (code & 2) vpdiff += step >> 1;
    if (code & 1) vpdiff += step >> 2;
    predictor = (code & 8) ? predictor - vpdiff : predictor + vpdiff;
    if (predictor > 32767) predictor = 32767;
    else if (predictor < -32768) predictor = -32768;
    index += IMA_INDEX_TABLE[code];
    if (index < 0) index = 0;
    else if (index > 88) index = 88;
    outView.setInt16((i + 1) * 2, predictor, true);
  }
  return out;
}
