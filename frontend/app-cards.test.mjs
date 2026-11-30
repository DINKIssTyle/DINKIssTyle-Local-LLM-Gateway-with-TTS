import assert from 'node:assert/strict';
import test from 'node:test';

class MockClassList {
    constructor(el) {
        this._el = el;
        this._set = new Set();
    }
    _sync() {
        this._el._className = Array.from(this._set).join(' ');
    }
    setFromString(str) {
        this._set = new Set(String(str || '').split(/\s+/).filter(Boolean));
        this._sync();
    }
    add(...names) {
        names.forEach((n) => n && this._set.add(n));
        this._sync();
    }
    remove(...names) {
        names.forEach((n) => this._set.delete(n));
        this._sync();
    }
    contains(name) {
        return this._set.has(name);
    }
    toggle(name, force) {
        const shouldAdd = force === undefined ? !this._set.has(name) : !!force;
        if (shouldAdd) this._set.add(name);
        else this._set.delete(name);
        this._sync();
        return shouldAdd;
    }
}

class MockElement {
    constructor(tagName, ownerDocument) {
        this.tagName = tagName.toUpperCase();
        this.ownerDocument = ownerDocument;
        this.parentNode = null;
        this.childNodes = [];
        this.dataset = {};
        this.attributes = new Map();
        this.listeners = new Map();
        this.hidden = false;
        this._textContent = '';
        this._innerHTML = '';
        this._className = '';
        this.classList = new MockClassList(this);
    }

    get parentElement() {
        return this.parentNode;
    }

    get className() {
        return this._className;
    }

    set className(val) {
        this.classList.setFromString(val);
    }

    get textContent() {
        if (this.childNodes.length === 0) return this._textContent;
        return this.childNodes.map((c) => c.textContent).join('');
    }

    set textContent(val) {
        this.childNodes = [];
        this._innerHTML = '';
        this._textContent = String(val ?? '');
    }

    get innerHTML() {
        if (this._innerHTML) return this._innerHTML;
        return this.childNodes.map((c) => c.outerHTML).join('') || this._textContent;
    }

    set innerHTML(html) {
        this._innerHTML = String(html ?? '');
        this._textContent = '';
        this.childNodes = [];
        // Lightweight hydration for specific known button/status slots used in tests
        const matches = [...this._innerHTML.matchAll(/<(span|button|div|pre|summary)\b([^>]*)>/gi)];
        for (const m of matches) {
            const child = new MockElement(m[1], this.ownerDocument);
            const clsMatch = m[2].match(/class="([^"]+)"/i);
            if (clsMatch) child.className = clsMatch[1];
            child.parentNode = this;
            this.childNodes.push(child);
        }
    }

    get outerHTML() {
        const attrs = Array.from(this.attributes.entries())
            .map(([k, v]) => ` ${k}="${v}"`)
            .join('');
        const cls = this._className ? ` class="${this._className}"` : '';
        return `<${this.tagName.toLowerCase()}${cls}${attrs}>${this.innerHTML}</${this.tagName.toLowerCase()}>`;
    }

    setAttribute(name, value) {
        this.attributes.set(name, String(value));
    }

    getAttribute(name) {
        return this.attributes.has(name) ? this.attributes.get(name) : null;
    }

    removeAttribute(name) {
        this.attributes.delete(name);
    }

    appendChild(child) {
        if (child.parentNode) {
            const idx = child.parentNode.childNodes.indexOf(child);
            if (idx >= 0) child.parentNode.childNodes.splice(idx, 1);
        }
        child.parentNode = this;
        this.childNodes.push(child);
        return child;
    }

    insertBefore(newNode, refNode) {
        if (newNode.parentNode) {
            const prevIdx = newNode.parentNode.childNodes.indexOf(newNode);
            if (prevIdx >= 0) newNode.parentNode.childNodes.splice(prevIdx, 1);
        }
        const idx = this.childNodes.indexOf(refNode);
        newNode.parentNode = this;
        if (idx >= 0) this.childNodes.splice(idx, 0, newNode);
        else this.childNodes.push(newNode);
        return newNode;
    }

    addEventListener(type, fn) {
        if (!this.listeners.has(type)) this.listeners.set(type, []);
        this.listeners.get(type).push(fn);
    }

    async click() {
        const handlers = this.listeners.get('click') || [];
        for (const fn of handlers) {
            await fn({ target: this, currentTarget: this });
        }
    }

    matches(selector) {
        const sel = selector.trim();
        if (sel.startsWith('.')) {
            return this.classList.contains(sel.slice(1));
        }
        return this.tagName === sel.toUpperCase();
    }

    closest(selector) {
        let cur = this;
        while (cur) {
            if (cur.matches(selector)) return cur;
            cur = cur.parentNode;
        }
        return null;
    }

    querySelectorAll(selector) {
        const results = [];
        const walk = (node) => {
            for (const child of node.childNodes) {
                if (selector === 'pre > code') {
                    if (child.tagName === 'CODE' && node.tagName === 'PRE') {
                        results.push(child);
                    }
                } else if (child.matches(selector)) {
                    results.push(child);
                }
                walk(child);
            }
        };
        walk(this);
        return results;
    }

    querySelector(selector) {
        return this.querySelectorAll(selector)[0] || null;
    }
}

function createMockDocument() {
    const doc = {
        createElement(tag) {
            return new MockElement(tag, doc);
        }
    };
    return doc;
}

globalThis.window = globalThis;
globalThis.document = createMockDocument();
await import('./app-cards.js');

const {
    enhanceCodeBlocks,
    getToolIconName,
    createWelcomeHero,
    renderCitationGrid,
    createErrorRecoveryCard,
    updateTTSStatusBar
} = globalThis.DKSTCards;

test('enhanceCodeBlocks wraps code blocks with language header, wrap toggle, copy, skips Mermaid, and is idempotent', async () => {
    const doc = createMockDocument();
    const host = doc.createElement('div');

    const preJs = doc.createElement('pre');
    const codeJs = doc.createElement('code');
    codeJs.className = 'hljs language-javascript';
    codeJs.textContent = 'console.log("hi");';
    preJs.appendChild(codeJs);
    host.appendChild(preJs);

    const preMermaid = doc.createElement('pre');
    const codeMermaid = doc.createElement('code');
    codeMermaid.className = 'language-mermaid';
    codeMermaid.textContent = 'graph TD; A-->B;';
    preMermaid.appendChild(codeMermaid);
    host.appendChild(preMermaid);

    const copied = [];
    const firstCount = enhanceCodeBlocks(host, {
        onCopy: async (text) => {
            copied.push(text);
            return true;
        }
    });
    assert.equal(firstCount, 1);

    // Idempotency check
    const secondCount = enhanceCodeBlocks(host);
    assert.equal(secondCount, 0);

    const cards = host.querySelectorAll('.code-card');
    assert.equal(cards.length, 1);
    assert.equal(cards[0].dataset.codeLang, 'javascript');
    assert.equal(codeMermaid.closest('.code-card'), null);

    // Wrap toggle
    const wrapBtn = cards[0].querySelector('.code-wrap-btn');
    assert.equal(wrapBtn.getAttribute('aria-pressed'), 'false');
    await wrapBtn.click();
    assert.equal(cards[0].classList.contains('is-wrapped'), true);
    assert.equal(wrapBtn.getAttribute('aria-pressed'), 'true');
    await wrapBtn.click();
    assert.equal(cards[0].classList.contains('is-wrapped'), false);
    assert.equal(wrapBtn.getAttribute('aria-pressed'), 'false');

    // Copy button
    const copyBtn = cards[0].querySelector('.code-copy-btn');
    await copyBtn.click();
    assert.deepEqual(copied, ['console.log("hi");']);
    assert.equal(copyBtn.classList.contains('is-copied'), true);
});

test('getToolIconName maps known tool categories and falls back for unknown MCP tools', () => {
    assert.equal(getToolIconName('search_web'), 'travel_explore');
    assert.equal(getToolIconName('naver_search'), 'travel_explore');
    assert.equal(getToolIconName('read_web_page'), 'language');
    assert.equal(getToolIconName('search_memory'), 'neurology');
    assert.equal(getToolIconName('execute_command'), 'terminal');
    assert.equal(getToolIconName('computer_click'), 'desktop_windows');
    assert.equal(getToolIconName('get_current_time'), 'schedule');
    assert.equal(getToolIconName('get_current_location'), 'location_on');
    assert.equal(getToolIconName('custom_mcp_jira_lookup'), 'extension');
});

test('createWelcomeHero renders 4 starter cards, escapes model/issues, and triggers callbacks', async () => {
    const doc = createMockDocument();
    const selected = [];
    let restored = 0;

    const hero = createWelcomeHero({
        document: doc,
        modelName: '<img src=x onerror=alert(1)>',
        issues: ['<script>bad()</script>'],
        showRestoreButton: true,
        onRestore: () => { restored += 1; },
        onSelectStarter: (prompt, starter) => selected.push({ prompt, id: starter.id })
    });

    assert.equal(hero.className, 'welcome-hero');
    const starters = hero.querySelectorAll('.starter-card');
    assert.equal(starters.length, 4);

    // XSS escaping
    const badge = hero.querySelector('.welcome-badge');
    assert.ok(!badge.innerHTML.includes('<img'));
    assert.ok(badge.innerHTML.includes('&lt;img'));

    const issueItem = hero.querySelector('li');
    assert.equal(issueItem.textContent, '<script>bad()</script>');

    await starters[1].click();
    assert.equal(selected.length, 1);
    assert.equal(selected[0].id, 'code');

    const restoreBtn = hero.querySelector('.startup-action-btn');
    await restoreBtn.click();
    assert.equal(restored, 1);
});

test('renderCitationGrid validates http(s) URLs, deduplicates, escapes titles, and enforces rel=noopener noreferrer', () => {
    const doc = createMockDocument();
    const grid = renderCitationGrid([
        { title: '<b>Safe</b>', url: 'https://www.example.com/article' },
        { title: 'Duplicate', url: 'HTTPS://www.example.com/article' },
        { title: 'Evil JS', url: 'javascript:alert(1)' },
        { title: 'Evil Data', url: 'data:text/html,<script>1</script>' },
        { title: 'HTTP Link', url: 'http://docs.test/guide' }
    ], { document: doc });

    const cards = grid.querySelectorAll('.source-citation-card');
    assert.equal(cards.length, 2);
    assert.equal(cards[0].getAttribute('href'), 'https://www.example.com/article');
    assert.equal(cards[0].getAttribute('rel'), 'noopener noreferrer');
    assert.ok(cards[0].innerHTML.includes('&lt;b&gt;Safe&lt;/b&gt;'));
    assert.ok(!cards[0].innerHTML.includes('<b>Safe</b>'));
    assert.equal(cards[1].getAttribute('href'), 'http://docs.test/guide');
});

test('createErrorRecoveryCard escapes untrusted HTML, includes collapsible details, and invokes Retry/Dismiss', async () => {
    const doc = createMockDocument();
    let retries = 0;
    let dismissals = 0;

    const card = createErrorRecoveryCard({
        document: doc,
        title: '<script>x</script>',
        message: 'Network dropped',
        details: '502 <Bad Gateway>',
        onRetry: () => { retries += 1; },
        onDismiss: () => { dismissals += 1; }
    });

    assert.equal(card.getAttribute('role'), 'alert');
    assert.ok(!card.innerHTML.includes('<script>'));
    assert.ok(card.innerHTML.includes('&lt;script&gt;'));
    const detailsEl = card.querySelector('.error-recovery-details');
    assert.ok(detailsEl);
    assert.ok(detailsEl.innerHTML.includes('502 &lt;Bad Gateway&gt;'));

    const buttons = card.querySelectorAll('.error-recovery-btn');
    assert.equal(buttons.length, 2);
    await buttons[0].click();
    await buttons[1].click();
    assert.equal(retries, 1);
    assert.equal(dismissals, 1);
});

test('updateTTSStatusBar transitions loading -> playing -> idle without leaking stop listeners', async () => {
    const doc = createMockDocument();
    const bar = doc.createElement('div');
    bar.hidden = true;

    let stopCalls = 0;
    const onStop = () => { stopCalls += 1; };

    updateTTSStatusBar(bar, { state: 'loading', label: 'Supertonic · F1', detail: 'Synthesizing…', onStop });
    assert.equal(bar.hidden, false);
    assert.equal(bar.classList.contains('is-visible'), true);
    assert.equal(bar.classList.contains('is-loading'), true);
    assert.equal(bar.classList.contains('is-playing'), false);

    updateTTSStatusBar(bar, { state: 'playing', label: 'Supertonic · F1', detail: 'Hello world', onStop });
    assert.equal(bar.classList.contains('is-loading'), false);
    assert.equal(bar.classList.contains('is-playing'), true);
    assert.equal(bar.querySelector('.tts-status-label').textContent, 'Supertonic · F1');

    const stopBtn = bar.querySelector('.tts-status-stop-btn');
    await stopBtn.click();
    assert.equal(stopCalls, 1);

    updateTTSStatusBar(bar, { state: 'idle' });
    assert.equal(bar.hidden, true);
    assert.equal(bar.classList.contains('is-visible'), false);
    assert.equal(bar.getAttribute('aria-hidden'), 'true');
});
