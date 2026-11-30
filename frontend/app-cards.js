/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 *
 * DKSTCards: Pure, XSS-safe card builders & DOM enhancers for the modern web chat UI.
 */

(function attachDKSTCards(global) {
    const MERMAID_LANG_RE = /(?:^|\s)(?:language-)?(?:mermaid|mmd)(?:\s|$)/i;
    const CODE_LANG_RE = /(?:^|\s)language-([a-z0-9_+#.-]+)/i;

    function escapeHtml(value) {
        return String(value ?? '')
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
    }

    function escapeAttr(value) {
        return escapeHtml(value).replace(/`/g, '&#96;');
    }

    function translate(t, key, fallback) {
        if (typeof t === 'function') {
            const resolved = t(key);
            if (resolved && resolved !== key) return resolved;
        }
        return fallback;
    }

    function isSafeHttpUrl(rawUrl) {
        const trimmed = String(rawUrl || '').trim();
        if (!trimmed) return false;
        try {
            const parsed = new URL(trimmed);
            return parsed.protocol === 'http:' || parsed.protocol === 'https:';
        } catch (_) {
            return false;
        }
    }

    function formatHostname(rawUrl) {
        try {
            return new URL(rawUrl).hostname.replace(/^www\./i, '');
        } catch (_) {
            return '';
        }
    }

    function isMermaidBlock(codeEl) {
        if (!codeEl) return false;
        const className = `${codeEl.className || ''} ${codeEl.parentElement?.className || ''}`;
        return MERMAID_LANG_RE.test(className);
    }

    function detectCodeLanguage(codeEl) {
        const className = `${codeEl?.className || ''} ${codeEl?.parentElement?.className || ''}`;
        const match = className.match(CODE_LANG_RE);
        if (match && match[1]) {
            return match[1].toLowerCase();
        }
        return 'text';
    }

    /**
     * Enhances `<pre><code>` blocks inside `host` with a modern `.code-card` header
     * (language label, Wrap toggle, Copy button). Skips Mermaid blocks and is idempotent.
     */
    function enhanceCodeBlocks(host, options = {}) {
        const doc = host?.ownerDocument || global.document;
        if (!host || !doc) return 0;

        const { t, onCopy } = options;
        const copyLabel = translate(t, 'code.copy', 'Copy');
        const copiedLabel = translate(t, 'code.copied', 'Copied');
        const wrapLabel = translate(t, 'code.wrap', 'Wrap');

        const codeElements = Array.from(host.querySelectorAll('pre > code'));
        let enhancedCount = 0;

        codeElements.forEach((codeEl) => {
            const preEl = codeEl.parentElement;
            if (!preEl || preEl.tagName?.toUpperCase() !== 'PRE') return;
            if (isMermaidBlock(codeEl)) return;
            if (preEl.closest?.('.code-card') || preEl.parentElement?.classList?.contains('code-card')) {
                return;
            }

            const lang = detectCodeLanguage(codeEl);
            const card = doc.createElement('div');
            card.className = 'code-card';
            card.dataset.codeLang = lang;

            const header = doc.createElement('div');
            header.className = 'code-card-header';

            const langEl = doc.createElement('span');
            langEl.className = 'code-card-lang';
            langEl.textContent = lang;

            const actions = doc.createElement('div');
            actions.className = 'code-card-actions';

            const wrapBtn = doc.createElement('button');
            wrapBtn.type = 'button';
            wrapBtn.className = 'code-card-btn code-wrap-btn';
            wrapBtn.setAttribute('aria-pressed', 'false');
            wrapBtn.setAttribute('title', wrapLabel);
            wrapBtn.innerHTML = `<span class="material-icons-round" aria-hidden="true">wrap_text</span><span>${escapeHtml(wrapLabel)}</span>`;
            wrapBtn.addEventListener('click', () => {
                const nextWrapped = !card.classList.contains('is-wrapped');
                card.classList.toggle('is-wrapped', nextWrapped);
                wrapBtn.setAttribute('aria-pressed', nextWrapped ? 'true' : 'false');
            });

            const copyBtn = doc.createElement('button');
            copyBtn.type = 'button';
            copyBtn.className = 'code-card-btn code-copy-btn';
            copyBtn.setAttribute('title', copyLabel);
            copyBtn.innerHTML = `<span class="material-icons-round" aria-hidden="true">content_copy</span><span>${escapeHtml(copyLabel)}</span>`;

            let copyResetTimer = null;
            copyBtn.addEventListener('click', async () => {
                const rawCode = codeEl.textContent || '';
                let ok = false;
                try {
                    if (typeof onCopy === 'function') {
                        const result = await onCopy(rawCode, codeEl);
                        ok = result !== false;
                    } else if (global.navigator?.clipboard?.writeText) {
                        await global.navigator.clipboard.writeText(rawCode);
                        ok = true;
                    }
                } catch (_) {
                    ok = false;
                }
                if (!ok) return;

                copyBtn.classList.add('is-copied');
                copyBtn.innerHTML = `<span class="material-icons-round" aria-hidden="true">check</span><span>${escapeHtml(copiedLabel)}</span>`;
                if (copyResetTimer) global.clearTimeout(copyResetTimer);
                copyResetTimer = global.setTimeout(() => {
                    copyBtn.classList.remove('is-copied');
                    copyBtn.innerHTML = `<span class="material-icons-round" aria-hidden="true">content_copy</span><span>${escapeHtml(copyLabel)}</span>`;
                    copyResetTimer = null;
                }, 1800);
            });

            actions.appendChild(wrapBtn);
            actions.appendChild(copyBtn);
            header.appendChild(langEl);
            header.appendChild(actions);

            const parent = preEl.parentNode;
            if (parent) {
                parent.insertBefore(card, preEl);
                card.appendChild(header);
                card.appendChild(preEl);
                enhancedCount += 1;
            }
        });

        return enhancedCount;
    }

    /**
     * Maps tool names (built-in and MCP) to Material Symbols Rounded icon names.
     */
    function getToolIconName(toolName = '') {
        const normalized = String(toolName || '').trim().toLowerCase();
        if (!normalized) return 'build';
        if (/(search_web|naver_search|namu_wiki|web_search|search)/.test(normalized) && !normalized.includes('memory')) {
            return 'travel_explore';
        }
        if (/(read_web_page|web_source|buffered_source|fetch|url|http)/.test(normalized)) {
            return 'language';
        }
        if (/(memory|fact)/.test(normalized)) {
            return 'neurology';
        }
        if (/(execute_command|shell|bash|terminal|exec)/.test(normalized)) {
            return 'terminal';
        }
        if (normalized.startsWith('computer_') || /(screen|click|type|scroll|app)/.test(normalized)) {
            return 'desktop_windows';
        }
        if (normalized.includes('time') || normalized.includes('date')) {
            return 'schedule';
        }
        if (normalized.includes('location') || normalized.includes('geo')) {
            return 'location_on';
        }
        if (normalized.includes('skill')) {
            return 'extension';
        }
        return 'extension';
    }

    /**
     * Builds the Empty-State / Welcome Hero element with 4 interactive prompt starter cards.
     */
    function createWelcomeHero(options = {}) {
        const doc = options.document || global.document;
        if (!doc) return null;

        const {
            t,
            modelName = '',
            issues = [],
            showRestoreButton = false,
            restoreLabel = '',
            onRestore,
            onSelectStarter
        } = options;

        const starters = [
            {
                id: 'explain',
                icon: 'auto_awesome',
                title: translate(t, 'welcome.starter.explain.title', 'Explain a concept'),
                desc: translate(t, 'welcome.starter.explain.desc', 'Break down a complex topic into clear, structured steps.'),
                prompt: translate(t, 'welcome.starter.explain.prompt', 'Explain how this works step by step with a simple example: ')
            },
            {
                id: 'code',
                icon: 'code',
                title: translate(t, 'welcome.starter.code.title', 'Write or debug code'),
                desc: translate(t, 'welcome.starter.code.desc', 'Generate clean snippets, refactor functions, or find bugs.'),
                prompt: translate(t, 'welcome.starter.code.prompt', 'Help me review and improve the following code:\n\n')
            },
            {
                id: 'summarize',
                icon: 'summarize',
                title: translate(t, 'welcome.starter.summarize.title', 'Summarize & extract'),
                desc: translate(t, 'welcome.starter.summarize.desc', 'Turn notes or long articles into concise key takeaways.'),
                prompt: translate(t, 'welcome.starter.summarize.prompt', 'Summarize the key points and action items from this text:\n\n')
            },
            {
                id: 'brainstorm',
                icon: 'lightbulb',
                title: translate(t, 'welcome.starter.brainstorm.title', 'Brainstorm & plan'),
                desc: translate(t, 'welcome.starter.brainstorm.desc', 'Outline ideas, compare trade-offs, or draft a plan.'),
                prompt: translate(t, 'welcome.starter.brainstorm.prompt', 'Help me brainstorm options and a practical plan for: ')
            }
        ];

        const section = doc.createElement('section');
        section.className = 'welcome-hero';
        section.setAttribute('aria-label', translate(t, 'welcome.ariaLabel', 'Welcome'));

        if (modelName) {
            const badge = doc.createElement('div');
            badge.className = 'welcome-badge';
            badge.innerHTML = `<span class="material-icons-round" aria-hidden="true">auto_awesome</span><span>${escapeHtml(modelName)}</span>`;
            section.appendChild(badge);
        }

        const heading = doc.createElement('h1');
        heading.className = 'welcome-title';
        heading.textContent = translate(t, 'welcome.title', 'How can I help you today?');
        section.appendChild(heading);

        const subtitle = doc.createElement('p');
        subtitle.className = 'welcome-subtitle';
        subtitle.textContent = translate(t, 'welcome.subtitle', 'Ask anything, attach an image, or use voice input to start.');
        section.appendChild(subtitle);

        const grid = doc.createElement('div');
        grid.className = 'starter-grid';

        starters.forEach((starter) => {
            const btn = doc.createElement('button');
            btn.type = 'button';
            btn.className = 'starter-card';
            btn.dataset.starterId = starter.id;
            btn.innerHTML = `
                <span class="starter-card-icon" aria-hidden="true"><span class="material-icons-round">${escapeHtml(starter.icon)}</span></span>
                <span class="starter-card-title">${escapeHtml(starter.title)}</span>
                <span class="starter-card-desc">${escapeHtml(starter.desc)}</span>`;
            btn.addEventListener('click', () => {
                onSelectStarter?.(starter.prompt, starter);
            });
            grid.appendChild(btn);
        });
        section.appendChild(grid);

        const safeIssues = Array.isArray(issues) ? issues.filter((item) => String(item || '').trim()) : [];
        if (safeIssues.length > 0) {
            const list = doc.createElement('ul');
            list.className = 'welcome-issues';
            safeIssues.forEach((issue) => {
                const li = doc.createElement('li');
                li.textContent = String(issue);
                list.appendChild(li);
            });
            section.appendChild(list);
        }

        if (showRestoreButton) {
            const actions = doc.createElement('div');
            actions.className = 'welcome-actions';
            const restoreBtn = doc.createElement('button');
            restoreBtn.type = 'button';
            restoreBtn.className = 'startup-action-btn';
            restoreBtn.textContent = restoreLabel || translate(t, 'chat.startup.restore', 'Load last conversation');
            restoreBtn.addEventListener('click', () => onRestore?.());
            actions.appendChild(restoreBtn);
            section.appendChild(actions);
        }

        return section;
    }

    /**
     * Renders validated `http:`/`https:` citation cards as a `.sources-card-grid` element.
     */
    function renderCitationGrid(sources, options = {}) {
        const doc = options.document || global.document;
        if (!doc) return null;

        const list = Array.isArray(sources) ? sources : [];
        const seen = new Set();
        const safeSources = [];

        list.forEach((item) => {
            const url = String(item?.url || '').trim();
            if (!isSafeHttpUrl(url)) return;
            const key = url.toLowerCase();
            if (seen.has(key)) return;
            seen.add(key);
            const host = formatHostname(url);
            const title = String(item?.title || '').trim() || host || url;
            safeSources.push({ title, url, host });
        });

        const grid = doc.createElement('div');
        grid.className = 'sources-card-grid';

        safeSources.forEach((src) => {
            const link = doc.createElement('a');
            link.className = 'source-citation-card';
            link.setAttribute('href', src.url);
            link.setAttribute('target', '_blank');
            link.setAttribute('rel', 'noopener noreferrer');

            const monogramChar = (src.host || src.title || '?').charAt(0).toUpperCase();
            link.innerHTML = `
                <div class="source-citation-top">
                    <span class="source-citation-monogram" aria-hidden="true">${escapeHtml(monogramChar)}</span>
                    <span class="source-citation-domain">${escapeHtml(src.host || src.url)}</span>
                    <span class="material-icons-round source-citation-ext" aria-hidden="true">open_in_new</span>
                </div>
                <div class="source-citation-title">${escapeHtml(src.title)}</div>`;
            grid.appendChild(link);
        });

        return grid;
    }

    /**
     * Builds an inline Error / Retry recovery card with escaped copy and optional technical details.
     */
    function createErrorRecoveryCard(options = {}) {
        const doc = options.document || global.document;
        if (!doc) return null;

        const {
            title = '',
            message = '',
            details = '',
            t,
            onRetry,
            onDismiss
        } = options;

        const card = doc.createElement('section');
        card.className = 'error-recovery-card';
        card.setAttribute('role', 'alert');

        const resolvedTitle = title || translate(t, 'error.card.title', 'Something went wrong');
        const resolvedMessage = message || translate(t, 'error.card.message', 'The response could not be completed. You can retry the request.');
        const retryLabel = translate(t, 'error.card.retry', 'Retry');
        const dismissLabel = translate(t, 'error.card.dismiss', 'Dismiss');
        const detailsLabel = translate(t, 'error.card.details', 'Technical details');

        const header = doc.createElement('div');
        header.className = 'error-recovery-header';
        header.innerHTML = `
            <span class="material-icons-round error-recovery-icon" aria-hidden="true">error_outline</span>
            <div class="error-recovery-copy">
                <div class="error-recovery-title">${escapeHtml(resolvedTitle)}</div>
                <div class="error-recovery-message">${escapeHtml(resolvedMessage)}</div>
            </div>`;
        card.appendChild(header);

        const trimmedDetails = String(details || '').trim();
        if (trimmedDetails) {
            const detailsEl = doc.createElement('details');
            detailsEl.className = 'error-recovery-details';
            detailsEl.innerHTML = `<summary>${escapeHtml(detailsLabel)}</summary><pre>${escapeHtml(trimmedDetails)}</pre>`;
            card.appendChild(detailsEl);
        }

        const actions = doc.createElement('div');
        actions.className = 'error-recovery-actions';

        if (typeof onRetry === 'function') {
            const retryBtn = doc.createElement('button');
            retryBtn.type = 'button';
            retryBtn.className = 'error-recovery-btn is-primary';
            retryBtn.innerHTML = `<span class="material-icons-round" aria-hidden="true">refresh</span><span>${escapeHtml(retryLabel)}</span>`;
            retryBtn.addEventListener('click', () => onRetry(card));
            actions.appendChild(retryBtn);
        }

        if (typeof onDismiss === 'function') {
            const dismissBtn = doc.createElement('button');
            dismissBtn.type = 'button';
            dismissBtn.className = 'error-recovery-btn';
            dismissBtn.textContent = dismissLabel;
            dismissBtn.addEventListener('click', () => onDismiss(card));
            actions.appendChild(dismissBtn);
        }

        if (actions.childNodes.length > 0) {
            card.appendChild(actions);
        }

        return card;
    }

    /**
     * Updates the floating TTS playback status bar (`#tts-status-bar`) across
     * `'idle' | 'loading' | 'playing'` states without duplicating click listeners.
     */
    function updateTTSStatusBar(barEl, options = {}) {
        if (!barEl) return;
        const doc = barEl.ownerDocument || global.document;
        const {
            state = 'idle',
            label = '',
            detail = '',
            t,
            onStop
        } = options;

        const normalizedState = state === 'loading' || state === 'playing' ? state : 'idle';
        if (normalizedState === 'idle') {
            barEl.classList.remove('is-visible', 'is-loading', 'is-playing');
            barEl.hidden = true;
            barEl.setAttribute('aria-hidden', 'true');
            barEl._onStopHandler = null;
            return;
        }

        if (!barEl.dataset.initialized && doc) {
            barEl.dataset.initialized = 'true';
            barEl.setAttribute('role', 'status');
            barEl.setAttribute('aria-live', 'polite');
            barEl.innerHTML = `
                <span class="tts-eq" aria-hidden="true"><span></span><span></span><span></span></span>
                <div class="tts-status-copy">
                    <span class="tts-status-label"></span>
                    <span class="tts-status-detail"></span>
                </div>
                <button type="button" class="tts-status-stop-btn">
                    <span class="material-icons-round" aria-hidden="true">stop</span>
                    <span class="tts-status-stop-label"></span>
                </button>`;
            const stopBtn = barEl.querySelector('.tts-status-stop-btn');
            stopBtn?.addEventListener('click', () => {
                if (typeof barEl._onStopHandler === 'function') {
                    barEl._onStopHandler();
                }
            });
        }

        barEl._onStopHandler = typeof onStop === 'function' ? onStop : null;

        const defaultLabel = normalizedState === 'loading'
            ? translate(t, 'tts.status.loading', 'Synthesizing speech…')
            : translate(t, 'tts.status.playing', 'Speaking…');
        const stopText = translate(t, 'action.stop', 'Stop');

        const labelEl = barEl.querySelector('.tts-status-label');
        const detailEl = barEl.querySelector('.tts-status-detail');
        const stopLabelEl = barEl.querySelector('.tts-status-stop-label');

        if (labelEl) labelEl.textContent = label || defaultLabel;
        if (detailEl) {
            detailEl.textContent = detail || '';
            detailEl.hidden = !detail;
        }
        if (stopLabelEl) stopLabelEl.textContent = stopText;

        barEl.hidden = false;
        barEl.removeAttribute('aria-hidden');
        barEl.classList.toggle('is-loading', normalizedState === 'loading');
        barEl.classList.toggle('is-playing', normalizedState === 'playing');
        barEl.classList.add('is-visible');
    }

    global.DKSTCards = {
        escapeHtml,
        escapeAttr,
        isSafeHttpUrl,
        enhanceCodeBlocks,
        getToolIconName,
        createWelcomeHero,
        renderCitationGrid,
        createErrorRecoveryCard,
        updateTTSStatusBar
    };
})(window);
