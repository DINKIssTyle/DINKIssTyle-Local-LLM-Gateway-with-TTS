import { mergePCM } from './audio-segments.mjs';
import { encodeIMAADPCM } from './adpcm.mjs';

export function englishKWSKeywords(labels = []) {
  const seen = new Set();
  const out = [];
  for (const raw of labels) {
    const label = String(raw || '').replace(/[/\r\n:@#]+/g, ' ').trim();
    if (!label) continue;
    const cleaned = label.replace(/[^A-Za-z'\s]+/g, ' ').replace(/\s+/g, ' ').trim().toUpperCase();
    if (!cleaned || seen.has(cleaned)) continue;
    seen.add(cleaned);
    out.push(label);
  }
  return out;
}

export function kwsWebSocketUrl(serverUrl) {
  const base = String(serverUrl || '').trim().replace(/\/+$/, '');
  if (!base) return '';
  if (/^https:\/\//i.test(base)) return `${base.replace(/^https:/i, 'wss:')}/api/stt/kws/ws`;
  if (/^http:\/\//i.test(base)) return `${base.replace(/^http:/i, 'ws:')}/api/stt/kws/ws`;
  return '';
}

export class KWSClient {
  constructor({
    createSocket = (url) => (typeof WebSocket === 'function' ? new WebSocket(url) : null),
    onWake = () => {},
    onStatus = () => {},
    minChunkBytes = 3200,
    maxBufferedAmount = 65536,
    debounceMs = 1200,
    preRollMaxBytes = 8000,
    hangoverBytes = 16000,
    now = () => Date.now(),
  } = {}) {
    this.createSocket = createSocket;
    this.onWake = onWake;
    this.onStatus = onStatus;
    this.minChunkBytes = minChunkBytes;
    this.maxBufferedAmount = maxBufferedAmount;
    this.debounceMs = debounceMs;
    this.preRollMaxBytes = preRollMaxBytes;
    this.hangoverBytes = hangoverBytes;
    this.now = now;
    this.ws = null;
    this.ready = false;
    this.generation = 0;
    this.pendingParts = [];
    this.pendingBytes = 0;
    this.preRollParts = [];
    this.preRollBytes = 0;
    this.gateActive = false;
    this.silentBytes = 0;
    this.silenceGate = false;
    this.codec = 'pcm';
    this.lastWakeAt = 0;
    this.activeKeywords = [];
  }

  connect({ serverUrl, token = '', keywords = [], score = 1.5, threshold = 0.25, codec = 'pcm', silenceGate = false } = {}) {
    this.close();
    const engKeywords = englishKWSKeywords(keywords);
    if (!engKeywords.length) {
      this.onStatus({ state: 'idle', reason: 'no_english_keyword', message: 'KWS는 영문 호출어(예: Edith)가 필요합니다 · 텍스트 트리거 사용' });
      return false;
    }
    const url = kwsWebSocketUrl(serverUrl);
    if (!url) {
      this.onStatus({ state: 'error', reason: 'invalid_url', message: 'KWS 서버 주소가 올바르지 않습니다' });
      return false;
    }
    let ws;
    try {
      ws = this.createSocket(url);
    } catch (err) {
      this.onStatus({ state: 'error', reason: 'connect_failed', message: err?.message || 'KWS 연결 실패' });
      return false;
    }
    if (!ws) {
      this.onStatus({ state: 'idle', reason: 'unsupported', message: 'WebSocket 미지원 환경 · 텍스트 트리거 사용' });
      return false;
    }

    const gen = ++this.generation;
    const requestedCodec = codec === 'adpcm' ? 'adpcm' : 'pcm';
    this.ws = ws;
    this.ready = false;
    this.codec = requestedCodec;
    this.silenceGate = Boolean(silenceGate);
    this.pendingParts = [];
    this.pendingBytes = 0;
    this.preRollParts = [];
    this.preRollBytes = 0;
    this.gateActive = false;
    this.silentBytes = 0;
    this.onStatus({ state: 'connecting', message: 'KWS 연결 중...' });

    ws.onopen = () => {
      if (this.generation !== gen || this.ws !== ws) return;
      try {
        ws.send(JSON.stringify({
          type: 'auth',
          token: String(token || ''),
          keywords: engKeywords,
          score,
          threshold,
          codec: requestedCodec,
        }));
      } catch (err) {
        this.onStatus({ state: 'error', reason: 'auth_send_failed', message: err?.message || 'KWS 인증 전송 실패' });
        this.close();
      }
    };

    ws.onmessage = (event) => {
      if (this.generation !== gen || this.ws !== ws) return;
      let msg;
      try {
        msg = JSON.parse(String(event?.data || ''));
      } catch {
        return;
      }
      if (msg.type === 'ready') {
        this.ready = true;
        this.codec = msg.codec === 'adpcm' ? 'adpcm' : 'pcm';
        this.activeKeywords = Array.isArray(msg.keywords) ? msg.keywords : engKeywords;
        const codecTag = this.codec === 'adpcm' ? ' · ADPCM 1/4' : '';
        const gateTag = this.silenceGate ? ' · 무음 절약' : '';
        this.onStatus({ state: 'ready', keywords: this.activeKeywords, codec: this.codec, message: `KWS 활성 (${this.activeKeywords.join(', ')}${codecTag}${gateTag})` });
        this._flushPending();
      } else if (msg.type === 'wake') {
        const at = Number(msg.at) || this.now();
        if (this.now() - this.lastWakeAt < this.debounceMs) return;
        this.lastWakeAt = this.now();
        this.pendingParts = [];
        this.pendingBytes = 0;
        this.preRollParts = [];
        this.preRollBytes = 0;
        this.gateActive = false;
        this.silentBytes = 0;
        this.onWake({ keyword: String(msg.keyword || this.activeKeywords[0] || ''), at });
      } else if (msg.type === 'error') {
        this.ready = false;
        this.onStatus({ state: 'error', code: msg.code || '', message: msg.message || 'KWS 오류 · 텍스트 트리거 사용' });
        this.close();
      }
    };

    ws.onerror = () => {
      if (this.generation !== gen || this.ws !== ws) return;
      this.ready = false;
      this.onStatus({ state: 'error', reason: 'socket_error', message: 'KWS 연결 오류 · 텍스트 트리거 사용' });
    };

    ws.onclose = () => {
      if (this.generation !== gen || this.ws !== ws) return;
      const wasReady = this.ready;
      this.ready = false;
      this.ws = null;
      this.pendingParts = [];
      this.pendingBytes = 0;
      this.preRollParts = [];
      this.preRollBytes = 0;
      this.gateActive = false;
      this.silentBytes = 0;
      if (wasReady) {
        this.onStatus({ state: 'closed', message: 'KWS 연결 종료' });
      }
    };

    return true;
  }

  sendPCM(bytes, { speech = true } = {}) {
    if (!this.ready || !this.ws || !bytes?.length) return false;
    if (typeof this.ws.bufferedAmount === 'number' && this.ws.bufferedAmount > this.maxBufferedAmount) {
      this.pendingParts = [];
      this.pendingBytes = 0;
      return false;
    }

    if (this.silenceGate) {
      if (!this.gateActive) {
        if (!speech) {
          this.preRollParts.push(bytes);
          this.preRollBytes += bytes.length;
          while (this.preRollBytes > this.preRollMaxBytes && this.preRollParts.length > 1) {
            this.preRollBytes -= this.preRollParts.shift().length;
          }
          return false;
        }
        this.gateActive = true;
        this.silentBytes = 0;
        for (const part of this.preRollParts) {
          this.pendingParts.push(part);
          this.pendingBytes += part.length;
        }
        this.preRollParts = [];
        this.preRollBytes = 0;
      } else {
        if (speech) {
          this.silentBytes = 0;
        } else {
          this.silentBytes += bytes.length;
          if (this.silentBytes >= this.hangoverBytes) {
            this.pendingParts.push(bytes);
            this.pendingBytes += bytes.length;
            this._flushPending();
            this.gateActive = false;
            this.silentBytes = 0;
            this.reset();
            return true;
          }
        }
      }
    }

    this.pendingParts.push(bytes);
    this.pendingBytes += bytes.length;
    if (this.pendingBytes < this.minChunkBytes) return true;
    return this._flushPending();
  }

  _flushPending() {
    if (!this.ready || !this.ws || !this.pendingBytes) return false;
    const pcmChunk = this.pendingParts.length === 1 ? this.pendingParts[0] : mergePCM(this.pendingParts);
    this.pendingParts = [];
    this.pendingBytes = 0;
    const payload = this.codec === 'adpcm' ? encodeIMAADPCM(pcmChunk) : pcmChunk;
    try {
      this.ws.send(payload);
      return true;
    } catch {
      return false;
    }
  }

  reset() {
    this.pendingParts = [];
    this.pendingBytes = 0;
    if (this.ready && this.ws) {
      try {
        this.ws.send(JSON.stringify({ type: 'reset' }));
      } catch {}
    }
  }

  close() {
    this.generation++;
    const ws = this.ws;
    this.ws = null;
    this.ready = false;
    this.pendingParts = [];
    this.pendingBytes = 0;
    this.preRollParts = [];
    this.preRollBytes = 0;
    this.gateActive = false;
    this.silentBytes = 0;
    this.activeKeywords = [];
    if (ws) {
      try { ws.onopen = ws.onmessage = ws.onerror = ws.onclose = null; } catch {}
      try { ws.close(); } catch {}
    }
  }
}
