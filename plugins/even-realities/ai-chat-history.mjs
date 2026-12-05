import { getTextWidth } from '@evenrealities/pretext';
import { wrapHUDLines } from './hud-status.mjs';

// Bounded flat chat transcript for Even Realities G2 HUD.
// SDK 0.0.16 specs: 576x288 canvas (6 visible history lines + divider + 2 input lines),
// <= 1000 chars per create/rebuild payload, <= 2000 chars per textContainerUpgrade.
export const AI_CHAT_HISTORY_DEFAULTS = Object.freeze({
  maxTurns: 10,
  maxLines: 80,
  maxChars: 4000,
  maxWireChars: 1000,
  width: 570,
  userWidth: 500,
  visibleLines: 6,
});

const KNOWN_TOOL_TITLES = {
  get_current_time: 'Get Current Time',
  get_current_location: 'Get Current Location',
  get_user_location: 'Get Current Location',
  execute_command: 'Execute Command',
  computer_observe: 'Observe Screen',
  computer_list_apps: 'List Applications',
  computer_launch_app: 'Launch Application',
  computer_switch_app: 'Switch Application',
  computer_click: 'Click',
  computer_type: 'Type Text',
  computer_key: 'Press Key',
  computer_scroll: 'Scroll',
  search_web: 'Search Web',
  search_web_multi: 'Search Web',
  web_search: 'Search Web',
  web_source: 'Web Source',
  namu_wiki: 'Namu Wiki',
  naver_search: 'Naver Search',
  read_web_page: 'Read Web Page',
  open_url: 'Read Web Page',
  read_buffered_source: 'Read Buffered Source',
  search_memory: 'Search Memory',
  memory_search: 'Search Memory',
  read_memory: 'Read Memory',
  delete_memory: 'Delete Memory',
  list_skills: 'List Skills',
  read_skill: 'Read Skill',
  create_user_skill: 'Create Skill',
};

function compactSingleLine(text, maxChars = 120) {
  const clean = String(text || '').replace(/\s+/gu, ' ').trim();
  if (!clean) return '';
  const chars = Array.from(clean);
  return chars.length <= maxChars ? clean : `${chars.slice(0, maxChars - 1).join('')}…`;
}

function clampWireText(text, maxWireChars) {
  const value = String(text || '');
  if (value.length <= maxWireChars) return value;
  return `${value.slice(0, Math.max(0, maxWireChars - 1))}…`;
}

export function rightAlignHUDLine(line, width = 570) {
  const text = String(line || '').trim();
  if (!text) return '';
  let padding = '';
  while (getTextWidth(padding + ' ' + text) <= width - 2) {
    padding += ' ';
  }
  return padding + text;
}

export function formatRightAlignedHUDText(text, width = 570, userWidth = 500) {
  const wrapped = wrapHUDLines(text, Math.min(width, userWidth));
  return wrapped.map((line) => rightAlignHUDLine(line, width));
}

export function horizontalHUDRule(width = 570) {
  let rule = '';
  while (getTextWidth(rule + '─') <= width - 2) {
    rule += '─';
  }
  return rule || '─';
}

export function formatChatToolLabel(toolName = '') {
  const cleaned = String(toolName || '').trim();
  if (!cleaned) return 'Tool';
  const normalized = cleaned.toLowerCase();
  if (KNOWN_TOOL_TITLES[normalized]) return KNOWN_TOOL_TITLES[normalized];
  return cleaned
    .replace(/^mcp__[^_]+__/i, '')
    .replace(/[_-]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .replace(/\b\w/g, (ch) => ch.toUpperCase());
}

function formatElapsedSeconds(ms) {
  const sec = Math.max(0, Math.round(Number(ms || 0) / 1000));
  return `${sec}초`;
}

export class AIChatHistory {
  constructor(options = {}) {
    Object.assign(this, AI_CHAT_HISTORY_DEFAULTS, options);
    this.now = typeof options.now === 'function' ? options.now : () => Date.now();
    this.reset();
  }

  reset() {
    this.turns = [];
    this.follow = true;
    this.offset = 0;
    this.lastTotalLines = 0;
  }

  get length() {
    return this.turns.length;
  }

  findTurn(id) {
    if (id === undefined || id === null || id === '') return this.turns[this.turns.length - 1] || null;
    for (let i = this.turns.length - 1; i >= 0; i -= 1) {
      if (this.turns[i].id === id) return this.turns[i];
    }
    return null;
  }

  startTurn(id, question) {
    const cleanQuestion = String(question || '').trim().slice(0, 800);
    if (!cleanQuestion) return null;
    const turn = {
      id: id || `turn-${this.now()}-${Math.random().toString(36).slice(2, 6)}`,
      question: cleanQuestion,
      startedAt: this.now(),
      finishedAt: 0,
      statusLabel: '생각 중...',
      statusDone: false,
      answer: '',
      error: '',
      done: false,
    };
    this.turns.push(turn);
    while (this.turns.length > this.maxTurns) {
      this.turns.shift();
    }
    this.follow = true;
    return turn;
  }

  setStatus(id, label) {
    const turn = this.findTurn(id);
    if (!turn) return false;
    const clean = compactSingleLine(label, 90);
    if (!clean) return false;
    turn.statusLabel = clean;
    turn.statusDone = false;
    return true;
  }

  // Backward-compatible alias for updating the single live status line.
  setActivity(id, _key, text) {
    return this.setStatus(id, text);
  }

  setAnswer(id, text) {
    const turn = this.findTurn(id);
    if (!turn) return false;
    const clean = String(text || '').trim().slice(0, 2000);
    turn.answer = clean;
    if (clean) turn.error = '';
    return true;
  }

  finishTurn(id, { error = '', label = '' } = {}) {
    const turn = this.findTurn(id);
    if (!turn) return false;
    turn.done = true;
    turn.statusDone = true;
    if (!turn.finishedAt) turn.finishedAt = this.now();
    if (error) {
      turn.error = compactSingleLine(error, 300);
      turn.statusLabel = `중단 · ${turn.error}`;
    } else if (label) {
      turn.statusLabel = compactSingleLine(label, 90);
    } else {
      turn.statusLabel = '작업 완료';
    }
    return true;
  }

  turnStatusLine(turn) {
    const elapsedMs = Math.max(0, (turn.finishedAt || this.now()) - turn.startedAt);
    const elapsed = formatElapsedSeconds(elapsedMs);
    if (turn.error) {
      return turn.statusLabel;
    }
    const base = turn.statusLabel || (turn.done ? '작업 완료' : '생각 중...');
    return `${base} · ${elapsed}`;
  }

  formatTurnLines(turn) {
    const lines = [];
    const userLines = formatRightAlignedHUDText(turn.question, this.width, this.userWidth);
    lines.push(...userLines);
    lines.push('');

    const statusLine = this.turnStatusLine(turn);
    if (statusLine) {
      lines.push(...wrapHUDLines(statusLine, this.width));
    }

    if (turn.answer) {
      lines.push(...wrapHUDLines(turn.answer, this.width));
    }
    return lines;
  }

  boundedLines() {
    if (!this.turns.length) return [];
    const wrapped = [];
    for (let i = 0; i < this.turns.length; i += 1) {
      if (i > 0) wrapped.push('');
      wrapped.push(...this.formatTurnLines(this.turns[i]));
    }
    let lines = wrapped.length > this.maxLines ? wrapped.slice(-this.maxLines) : wrapped;
    let chars = lines.reduce((sum, line) => sum + line.length + 1, 0);
    while (lines.length > 1 && chars > this.maxChars) {
      chars -= lines[0].length + 1;
      lines = lines.slice(1);
    }
    while (lines.length > 0 && lines[0] === '') {
      lines = lines.slice(1);
    }
    return lines;
  }

  window(visibleLines = this.visibleLines) {
    const rows = Math.max(1, Math.trunc(Number(visibleLines) || this.visibleLines));
    const lines = this.boundedLines();
    const totalLines = lines.length;
    if (totalLines === 0) {
      this.offset = 0;
      this.lastTotalLines = 0;
      return {
        lines: [],
        visibleText: '',
        fullText: '',
        totalLines: 0,
        offsetLine: 0,
        maxOffset: 0,
        page: 1,
        totalPages: 1,
        follow: this.follow,
      };
    }

    const maxOffset = Math.max(0, totalLines - rows);
    const offsetLine = this.follow
      ? maxOffset
      : Math.max(0, Math.min(maxOffset, Math.trunc(this.offset) || 0));
    this.offset = offsetLine;
    this.lastTotalLines = totalLines;

    const slice = lines.slice(offsetLine, offsetLine + rows);
    const totalPages = Math.max(1, Math.ceil(totalLines / rows));
    const page = maxOffset === 0
      ? 1
      : Math.min(totalPages, Math.floor((offsetLine / maxOffset) * (totalPages - 1)) + 1);

    return {
      lines: slice,
      visibleText: clampWireText(slice.join('\n'), this.maxWireChars),
      fullText: lines.join('\n'),
      totalLines,
      offsetLine,
      maxOffset,
      page,
      totalPages,
      follow: this.follow,
    };
  }

  scroll(delta, visibleLines = this.visibleLines) {
    const rows = Math.max(1, Math.trunc(Number(visibleLines) || this.visibleLines));
    const win = this.window(rows);
    this.offset = Math.max(0, Math.min(win.maxOffset, win.offsetLine + delta));
    this.follow = this.offset === win.maxOffset;
    return this.window(rows);
  }
}
