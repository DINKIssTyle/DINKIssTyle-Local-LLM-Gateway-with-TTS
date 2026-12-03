import { mergePCM } from './audio-segments.mjs';
import { encodeIMAADPCM } from './adpcm.mjs';

export function normalizeKWSModel(model) {
  const m = String(model || 'en').trim().toLowerCase();
  if (m === 'ko' || m === 'korean' || m === 'sherpa-onnx-kws-ko') return 'ko';
  if (m === 'zh-en' || m === 'zh' || m === 'sherpa-onnx-kws-zh-en') return 'zh-en';
  return 'en';
}

export function filterKWSKeywords(labels = [], model = 'en') {
  const mode = normalizeKWSModel(model);
  const seen = new Set();
  const out = [];
  for (const raw of labels) {
    const label = String(raw || '').replace(/[/\r\n:@#]+/g, ' ').trim();
    if (!label) continue;
    let cleaned = '';
    if (mode === 'ko') {
      cleaned = label.replace(/[^가-힣A-Za-z0-9\s]+/g, ' ').replace(/\s+/g, ' ').trim();
      if (!/[가-힣]/.test(cleaned)) continue;
    } else if (mode === 'zh-en') {
      cleaned = label.replace(/[^\u4e00-\u9fffA-Za-z'\s]+/g, ' ').replace(/\s+/g, ' ').trim();
    } else {
      cleaned = label.replace(/[^A-Za-z'\s]+/g, ' ').replace(/\s+/g, ' ').trim().toUpperCase();
    }
    if (!cleaned) continue;
    const key = cleaned.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(label);
  }
  return out;
}

export function englishKWSKeywords(labels = []) {
  return filterKWSKeywords(labels, 'en');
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
    hangoverBytes = 28800,
    pingIntervalMs = 30000,
    reconnectBaseMs = 1500,
    maxReconnects = 5,
    setTimer = (fn, ms) => setTimeout(fn, ms),
    clearTimer = (id) => clearTimeout(id),
    setKeepalive = (fn, ms) => setInterval(fn, ms),
    clearKeepalive = (id) => clearInterval(id),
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
    this.pingIntervalMs = pingIntervalMs;
    this.reconnectBaseMs = reconnectBaseMs;
    this.maxReconnects = maxReconnects;
    this.setTimer = setTimer;
    this.clearTimer = clearTimer;
    this.setKeepalive = setKeepalive;
    this.clearKeepalive = clearKeepalive;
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
    this.model = 'en';
    this.lastWakeAt = 0;
    this.activeKeywords = [];
    this.pingTimer = null;
    this.reconnectTimer = null;
    this.reconnectAttempts = 0;
    this.lastConnectOpts = null;
  }

  connect(opts = {}) {
    this.close();
    const {
      serverUrl,
      token = '',
      keywords = [],
      score = 1.5,
      threshold = 0.25,
      codec = 'pcm',
      model = 'en',
      silenceGate = false,
    } = opts;
    const normalizedModel = normalizeKWSModel(model);
    const filtered = filterKWSKeywords(keywords, normalizedModel);
    if (!filtered.length) {
      const hint = normalizedModel === 'ko'
        ? 'KWS(한국어)는 한글 호출어(예: 이디스)가 필요합니다 · 텍스트 트리거 사용'
        : normalizedModel === 'zh-en'
          ? 'KWS(영·중)는 중국어 또는 영문 호출어가 필요합니다 · 텍스트 트리거 사용'
          : 'KWS(영어)는 영문 호출어(예: Hey Jarvis)가 필요합니다 · 텍스트 트리거 사용';
      this.onStatus({ state: 'idle', reason: 'no_matching_keyword', message: hint });
      return false;
    }
    const url = kwsWebSocketUrl(serverUrl);
    if (!url) {
      this.onStatus({ state: 'error', reason: 'invalid_url', message: 'KWS 서버 주소가 올바르지 않습니다' });
      return false;
    }

    this.lastConnectOpts = {
      serverUrl,
      token,
      keywords: filtered,
      score,
      threshold,
      codec: codec === 'adpcm' ? 'adpcm' : 'pcm',
      model: normalizedModel,
      silenceGate: Boolean(silenceGate),
    };
    this.reconnectAttempts = 0;
    return this._openSocket(url, this.lastConnectOpts);
  }

  _openSocket(url, opts) {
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
    this.ws = ws;
    this.ready = false;
    this.codec = opts.codec;
    this.model = opts.model;
    this.silenceGate = opts.silenceGate;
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
          token: String(opts.token || ''),
          keywords: opts.keywords,
          score: opts.score,
          threshold: opts.threshold,
          codec: opts.codec,
          model: opts.model,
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
        this.reconnectAttempts = 0;
        this.codec = msg.codec === 'adpcm' ? 'adpcm' : 'pcm';
        this.model = normalizeKWSModel(msg.model || opts.model);
        this.activeKeywords = Array.isArray(msg.keywords) ? msg.keywords : opts.keywords;
        this._startKeepalive(gen, ws);
        const langTag = this.model === 'ko' ? '한국어' : this.model === 'zh-en' ? '영·중' : '영어';
        const codecTag = this.codec === 'adpcm' ? ' · ADPCM 1/4' : '';
        const gateTag = this.silenceGate ? ' · 무음 절약' : '';
        this.onStatus({
          state: 'ready',
          keywords: this.activeKeywords,
          codec: this.codec,
          model: this.model,
          message: `KWS 활성 [${langTag}] (${this.activeKeywords.join(', ')}${codecTag}${gateTag})`,
        });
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
        this._stopKeepalive();
        const fatal = msg.code === 'unauthorized' || msg.code === 'unavailable' || msg.code === 'bad_request';
        this.onStatus({ state: 'error', code: msg.code || '', message: msg.message || 'KWS 오류 · 텍스트 트리거 사용' });
        if (fatal) this.lastConnectOpts = null;
        this.close();
      }
    };

    ws.onerror = () => {
      if (this.generation !== gen || this.ws !== ws) return;
      this.ready = false;
      this._stopKeepalive();
      this.onStatus({ state: 'error', reason: 'socket_error', message: 'KWS 연결 오류 · 재연결 시도 중' });
    };

    ws.onclose = () => {
      if (this.generation !== gen || this.ws !== ws) return;
      const wasReady = this.ready;
      this.ready = false;
      this.ws = null;
      this._stopKeepalive();
      this.pendingParts = [];
      this.pendingBytes = 0;
      this.preRollParts = [];
      this.preRollBytes = 0;
      this.gateActive = false;
      this.silentBytes = 0;
      if (this.lastConnectOpts && this.reconnectAttempts < this.maxReconnects) {
        const delay = Math.min(10000, this.reconnectBaseMs * (2 ** this.reconnectAttempts));
        this.reconnectAttempts++;
        this.onStatus({ state: 'reconnecting', message: `KWS 재연결 중 (${this.reconnectAttempts}/${this.maxReconnects})...` });
        const reconnectGen = this.generation;
        this.reconnectTimer = this.setTimer(() => {
          this.reconnectTimer = null;
          if (this.generation !== reconnectGen || !this.lastConnectOpts) return;
          const nextUrl = kwsWebSocketUrl(this.lastConnectOpts.serverUrl);
          if (nextUrl) this._openSocket(nextUrl, this.lastConnectOpts);
        }, delay);
      } else if (wasReady) {
        this.onStatus({ state: 'closed', message: 'KWS 연결 종료' });
      }
    };

    return true;
  }

  _startKeepalive(gen, ws) {
    this._stopKeepalive();
    if (!this.pingIntervalMs || this.pingIntervalMs <= 0) return;
    this.pingTimer = this.setKeepalive(() => {
      if (this.generation !== gen || this.ws !== ws || !this.ready) {
        this._stopKeepalive();
        return;
      }
      try {
        ws.send(JSON.stringify({ type: 'ping' }));
      } catch {}
    }, this.pingIntervalMs);
  }

  _stopKeepalive() {
    if (this.pingTimer !== null) {
      this.clearKeepalive(this.pingTimer);
      this.pingTimer = null;
    }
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
    this.lastConnectOpts = null;
    this._stopKeepalive();
    if (this.reconnectTimer !== null) {
      this.clearTimer(this.reconnectTimer);
      this.reconnectTimer = null;
    }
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
