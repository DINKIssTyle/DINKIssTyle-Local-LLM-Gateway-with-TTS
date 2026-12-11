/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTChatStreaming(global) {
    const TRAILING_SOURCES_EMOJI_LINE_RE = /^(?:[\u{1F300}-\u{1FAFF}\u2600-\u27BF\uFE0F\s])+$/u;
    const TRAILING_SOURCES_HEADING_RE = /^(?:#{1,6}\s*|\*{1,2}\s*)?(?:[\u{1F300}-\u{1FAFF}\u2600-\u27BF\uFE0F]\s*)*(?:검색\s*출처|참고\s*출처|참고\s*자료|참고|출처|sources?|references?)(?:\s*[\u{1F300}-\u{1FAFF}\u2600-\u27BF\uFE0F])*(?:\s*\*{1,2})?\s*:?\s*$/iu;
    const TRAILING_SOURCE_MD_LINK_RE = /^\s*(?:[-*•+]|\d+[.)])\s*\[((?:\\.|[^\]])+)\]\(\s*(https?:\/\/[^)\s]+)\s*\)(?:\s*[-–—:]\s*(.*))?$/i;
    const TRAILING_SOURCE_BARE_URL_RE = /^\s*(?:[-*•+]|\d+[.)])\s*(?:(.*?)\s*(?:[:\-–—]\s*)?)?(https?:\/\/\S+)\s*$/i;

    function unescapeMarkdownSourceTitle(title) {
        return String(title || '')
            .replace(/\\([\\\[\]])/g, '$1')
            .replace(/\s+/g, ' ')
            .trim();
    }

    function parseTrailingSourceItem(line) {
        const trimmed = String(line || '').trim();
        if (!trimmed) return null;
        const mdMatch = trimmed.match(TRAILING_SOURCE_MD_LINK_RE);
        if (mdMatch) {
            const title = unescapeMarkdownSourceTitle(mdMatch[1]);
            const url = String(mdMatch[2] || '').trim();
            if (url) return { title: title || url, url };
        }
        const bareMatch = trimmed.match(TRAILING_SOURCE_BARE_URL_RE);
        if (bareMatch) {
            const url = String(bareMatch[2] || '').replace(/[).,;!?]+$/, '').trim();
            const rawTitle = String(bareMatch[1] || '').replace(/[\s:\-–—]+$/, '').trim();
            const title = unescapeMarkdownSourceTitle(rawTitle) || url;
            if (url) return { title, url };
        }
        return null;
    }

    function splitAssistantSources(text) {
        const source = String(text || '');
        if (!source.trim()) {
            return { bodyText: source, sources: [] };
        }
        const lines = source.split('\n');
        let end = lines.length - 1;
        while (end >= 0 && !lines[end].trim()) end -= 1;
        if (end < 0) {
            return { bodyText: source, sources: [] };
        }
        const isTrimmableHeadingPrefix = (rawLine) => {
            const t = String(rawLine || '').trim();
            return !t || /^[-*_]{3,}$/.test(t) || TRAILING_SOURCES_EMOJI_LINE_RE.test(t);
        };
        if (TRAILING_SOURCES_HEADING_RE.test(lines[end].trim())) {
            let cut = end;
            while (cut > 0 && isTrimmableHeadingPrefix(lines[cut - 1])) cut -= 1;
            return { bodyText: lines.slice(0, cut).join('\n').trimEnd(), sources: [] };
        }

        let i = end;
        const parsedReversed = [];
        while (i >= 0) {
            const line = lines[i].trim();
            if (!line) {
                i -= 1;
                continue;
            }
            const parsed = parseTrailingSourceItem(line);
            if (parsed) {
                parsedReversed.push(parsed);
                i -= 1;
                continue;
            }
            if (parsedReversed.length > 0 && TRAILING_SOURCES_HEADING_RE.test(line)) {
                let cut = i;
                while (cut > 0 && isTrimmableHeadingPrefix(lines[cut - 1])) cut -= 1;
                const seen = new Set();
                const sources = [];
                for (let k = parsedReversed.length - 1; k >= 0; k -= 1) {
                    const item = parsedReversed[k];
                    const key = item.url.toLowerCase();
                    if (seen.has(key)) continue;
                    seen.add(key);
                    sources.push(item);
                }
                return {
                    bodyText: lines.slice(0, cut).join('\n').trimEnd(),
                    sources
                };
            }
            break;
        }
        return { bodyText: source, sources: [] };
    }

    function createChatStreamingController(options = {}) {
        const { deps = {} } = options;
        const {
            attachStreamingAudioButtonToMessage,
            checkAndTriggerLabelPin,
            ensureAssistantMessageElement,
            ensureStreamingMarkdownHosts,
            getMarkdownRenderMode,
            getPassiveSyncWaitingText,
            getStreamingScrollMode,
            holdAutoScrollAtBottom,
            isChatNearBottom,
            observeAutoScrollResizes,
            pulseMessageRender,
            reconcileAssistantActionBarForMessage,
            renderAssistantSourcesCard,
            renderMarkdownIntoHost,
            renderStreamingPreviewIntoHost,
            sanitizeAssistantRenderText,
            scrollToBottom,
            syncAssistantMessageShellState
        } = deps;

        let pendingStreamRenderFrame = 0;
        const pendingStreamRenderUpdates = new Map();

        function appendStreamDelta(existingText, nextChunk) {
            // Deltas may legitimately repeat text. Replay deduplication belongs
            // at the event sequence boundary; snapshots use full_content.
            return String(existingText || '') + String(nextChunk || '');
        }

        function deduplicateTrailingParagraph(text) {
            const source = String(text || '');
            if (!source) return source;

            const blocks = source.split(/\n{2,}/);
            if (blocks.length >= 2) {
                const last = blocks[blocks.length - 1].trim();
                const prev = blocks[blocks.length - 2].trim();
                if (last && prev && last === prev) {
                    return blocks.slice(0, -1).join('\n\n');
                }
            }

            const lines = source.split('\n');
            if (lines.length >= 2) {
                const lastLine = lines[lines.length - 1].trim();
                const prevLine = lines[lines.length - 2].trim();
                if (lastLine && prevLine && lastLine === prevLine) {
                    return lines.slice(0, -1).join('\n');
                }
            }

            return source;
        }

        function normalizeComparableTail(text) {
            return String(text || '')
                .replace(/\s+/g, ' ')
                .trim();
        }

        function deduplicateCommittedPending(committedText, pendingText) {
            const committed = String(committedText || '');
            const pending = String(pendingText || '');
            if (!pending) {
                return { committedText: committed, pendingText: '' };
            }

            const normalizedCommitted = normalizeComparableTail(committed);
            const normalizedPending = normalizeComparableTail(pending);
            if (!normalizedPending) {
                return { committedText: committed, pendingText: '' };
            }

            if (normalizedCommitted.endsWith(normalizedPending)) {
                return { committedText: committed, pendingText: '' };
            }

            const committedBlocks = committed.split(/\n{2,}/).map(normalizeComparableTail).filter(Boolean);
            const pendingBlocks = pending.split(/\n{2,}/).map(normalizeComparableTail).filter(Boolean);
            const lastCommittedBlock = committedBlocks[committedBlocks.length - 1] || '';
            const firstPendingBlock = pendingBlocks[0] || '';
            if (lastCommittedBlock && firstPendingBlock && lastCommittedBlock === firstPendingBlock) {
                return { committedText: committed, pendingText: '' };
            }

            return { committedText: committed, pendingText: pending };
        }

        function schedulePendingMarkdownRender(el, pendingHost, pendingText) {
            if (!el || !pendingHost) return;
            if (!el._pendingRenderState) {
                el._pendingRenderState = { scheduled: false, text: '', timerId: null };
            }

            el._pendingRenderState.text = pendingText;
            const renderMode = getMarkdownRenderMode();
            const throttleMs = renderMode === 'balanced' ? 96 : 0;

            if (el._pendingRenderState.scheduled) return;

            const runRender = () => {
                if (!el._pendingRenderState) return;
                el._pendingRenderState.scheduled = false;
                el._pendingRenderState.timerId = null;
                renderStreamingPreviewIntoHost(pendingHost, el._pendingRenderState.text || '');
            };

            el._pendingRenderState.scheduled = true;
            if (throttleMs > 0) {
                el._pendingRenderState.timerId = global.setTimeout(() => {
                    global.requestAnimationFrame(runRender);
                }, throttleMs);
                return;
            }

            global.requestAnimationFrame(runRender);
        }

        function updateMessageContent(id, text) {
            const el = ensureAssistantMessageElement(id);
            if (!el) return;
            const wasNearBottom = isChatNearBottom();

            const bubble = el.querySelector('.message-bubble');
            const { markdownBody: mdBody, committedHost, pendingHost } = ensureStreamingMarkdownHosts(bubble);

            const sanitizedText = sanitizeAssistantRenderText(text);
            const { bodyText: cleanText, sources } = splitAssistantSources(sanitizedText);
            renderAssistantSourcesCard?.(el, sources);
            const previousCommittedText = String(el._streamRenderState?.committedText || '');
            const renderMode = getMarkdownRenderMode();
            if (renderMode === 'final') {
                el._streamRenderState = {
                    committedText: cleanText,
                    pendingText: ''
                };
                const responseCard = el.querySelector('.assistant-response-card');
                const actionBar = el.querySelector('.message-actions');
                if (responseCard) responseCard.hidden = !cleanText.trim();
                if (actionBar) {
                    if (el.id && !actionBar.classList.contains('is-ready')) {
                        actionBar.hidden = true;
                    } else {
                        actionBar.hidden = !cleanText.trim();
                    }
                }
                renderStreamingPreviewIntoHost(committedHost, cleanText);
                renderStreamingPreviewIntoHost(pendingHost, '');
                syncAssistantMessageShellState(el);
                if (getStreamingScrollMode() !== 'label-top') {
                    scrollToBottom(wasNearBottom);
                }
                if (cleanText.trim()) checkAndTriggerLabelPin();
                return;
            }
            let committedText = '';
            let pendingText = '';

            if (renderMode === 'fast') {
                committedText = cleanText;
                if (committedText !== previousCommittedText) {
                    // Keep live output responsive. Expensive, layout-changing work
                    // (syntax highlighting, math and Mermaid) is applied once when
                    // the message is finalized.
                    renderMarkdownIntoHost(committedHost, committedText, {
                        allowLooseFallback: false,
                        deferEnhancements: true
                    });
                }
                renderStreamingPreviewIntoHost(pendingHost, '');
            } else {
                pendingText = cleanText;
                renderStreamingPreviewIntoHost(committedHost, '');
                schedulePendingMarkdownRender(el, pendingHost, pendingText);
            }
            el._streamRenderState = { committedText, pendingText };

            const responseCard = el.querySelector('.assistant-response-card');
            const actionBar = el.querySelector('.message-actions');
            const hasVisibleContent = !!(committedText.trim() || pendingText.trim());
            if (responseCard) responseCard.hidden = !hasVisibleContent;
            if (actionBar) {
                if (el.id && !actionBar.classList.contains('is-ready')) {
                    actionBar.hidden = true;
                } else {
                    actionBar.hidden = !hasVisibleContent;
                }
            }
            syncAssistantMessageShellState(el);

            if (!previousCommittedText.trim() && hasVisibleContent) {
                pulseMessageRender(el.querySelector('.assistant-response-card'));
            }

            if (getStreamingScrollMode() !== 'label-top') {
                scrollToBottom(wasNearBottom);
            }
            if (hasVisibleContent) checkAndTriggerLabelPin();
            const codeBlocks = mdBody.querySelectorAll('pre code');
            if (wasNearBottom && codeBlocks.length > 0 && getStreamingScrollMode() !== 'label-top') {
                holdAutoScrollAtBottom(900);
                observeAutoScrollResizes([el, bubble, mdBody, ...mdBody.querySelectorAll('pre')]);
            }
        }

        function flushStreamMessageRender(id) {
            const key = String(id || '');
            if (!key) return;
            const pendingText = pendingStreamRenderUpdates.get(key);
            if (typeof pendingText !== 'string') return;
            pendingStreamRenderUpdates.delete(key);
            updateMessageContent(key, pendingText);
        }

        function scheduleStreamMessageRender(id, text) {
            const key = String(id || '');
            if (!key) return;
            pendingStreamRenderUpdates.set(key, String(text || ''));
            if (pendingStreamRenderFrame) return;

            pendingStreamRenderFrame = global.requestAnimationFrame(() => {
                pendingStreamRenderFrame = 0;
                const updates = Array.from(pendingStreamRenderUpdates.entries());
                pendingStreamRenderUpdates.clear();
                updates.forEach(([messageId, latestText]) => {
                    updateMessageContent(messageId, latestText);
                });
            });
        }

        function finalizeMessageContent(id, text) {
            flushStreamMessageRender(id);
            const el = ensureAssistantMessageElement(id);
            if (!el) return;
            const bubble = el.querySelector('.message-bubble');
            const { committedHost, pendingHost } = ensureStreamingMarkdownHosts(bubble);
            if (!committedHost || !pendingHost) return;

            if (el._pendingRenderState?.timerId) {
                global.clearTimeout(el._pendingRenderState.timerId);
            }
            el._pendingRenderState = null;

            const sanitizedText = sanitizeAssistantRenderText(text);
            const { bodyText: cleanText, sources } = splitAssistantSources(sanitizedText);
            renderAssistantSourcesCard?.(el, sources);

            renderMarkdownIntoHost(committedHost, cleanText);
            global.DKSTCards?.enhanceCodeBlocks?.(committedHost);
            pendingHost.innerHTML = '';
            pendingHost.textContent = '';
            pendingHost.dataset.markdownSource = '';
            pendingHost.classList.remove('is-stream-preview');
            el._streamRenderState = {
                committedText: cleanText,
                pendingText: ''
            };

            const responseCard = el.querySelector('.assistant-response-card');
            const actionBar = el.querySelector('.message-actions');
            const hasVisibleContent = !!cleanText.trim();
            if (responseCard) responseCard.hidden = !hasVisibleContent;

            if (actionBar) {
                actionBar.hidden = !hasVisibleContent;
                const copyBtn = actionBar.querySelector('.copy-btn');
                const speakBtn = actionBar.querySelector('.speak-btn');
                if (copyBtn) copyBtn.hidden = !hasVisibleContent;
                if (speakBtn) speakBtn.hidden = !hasVisibleContent;
                if (hasVisibleContent) {
                    actionBar.classList.add('is-ready');
                    actionBar.classList.remove('is-pending');
                    attachStreamingAudioButtonToMessage(el);
                }
            }
            syncAssistantMessageShellState(el);
            if (hasVisibleContent) checkAndTriggerLabelPin();
        }

        function updateSyncedMessageContent(id, text, options = {}) {
            const el = ensureAssistantMessageElement(id);
            if (!el) return;
            const animate = options.animate !== false;
            const wasNearBottom = isChatNearBottom();
            const bubble = el.querySelector('.message-bubble');
            const { markdownBody: mdBody, committedHost, pendingHost } = ensureStreamingMarkdownHosts(bubble);
            if (!committedHost || !pendingHost) return;

            const previousCommittedText = String(el._streamRenderState?.committedText || '');
            const sanitizedText = sanitizeAssistantRenderText(text);
            const { bodyText: cleanText, sources } = splitAssistantSources(sanitizedText);
            renderAssistantSourcesCard?.(el, sources);
            const renderMode = getMarkdownRenderMode();
            if (renderMode === 'final') {
                renderStreamingPreviewIntoHost(committedHost, cleanText);
                renderStreamingPreviewIntoHost(pendingHost, '');

                if (cleanText !== getPassiveSyncWaitingText()) {
                    el._streamRenderState = {
                        committedText: cleanText,
                        pendingText: ''
                    };
                }

                const responseCard = el.querySelector('.assistant-response-card');
                const hasVisibleContent = !!cleanText.trim();
                if (responseCard) responseCard.hidden = !hasVisibleContent;
                syncAssistantMessageShellState(el);
                if (getStreamingScrollMode() !== 'label-top') {
                    scrollToBottom(wasNearBottom);
                }
                if (cleanText.trim()) checkAndTriggerLabelPin();
                return;
            }

            let committedText = '';
            let pendingText = '';

            if (renderMode === 'fast') {
                committedText = cleanText;
                if (committedText !== previousCommittedText) {
                    renderMarkdownIntoHost(committedHost, committedText, {
                        deferEnhancements: true
                    });
                }
                renderStreamingPreviewIntoHost(pendingHost, '');
            } else {
                pendingText = cleanText;
                renderStreamingPreviewIntoHost(committedHost, '');
                schedulePendingMarkdownRender(el, pendingHost, pendingText);
            }
            el._streamRenderState = { committedText, pendingText };

            const responseCard = el.querySelector('.assistant-response-card');
            const actionBar = el.querySelector('.message-actions');
            const hasVisibleContent = !!(committedText.trim() || pendingText.trim());
            if (responseCard) responseCard.hidden = !hasVisibleContent;
            if (actionBar && actionBar.classList.contains('is-ready')) {
                actionBar.hidden = !hasVisibleContent;
            }
            syncAssistantMessageShellState(el);
            if (hasVisibleContent) {
                reconcileAssistantActionBarForMessage(el);
            }

            const shouldPulse = animate && !previousCommittedText.trim() && hasVisibleContent;
            if (shouldPulse) {
                pulseMessageRender(el.querySelector('.assistant-response-card'));
            }

            if (getStreamingScrollMode() !== 'label-top') {
                scrollToBottom(wasNearBottom);
            }
            if (hasVisibleContent) {
                checkAndTriggerLabelPin();
            }
            const codeBlocks = mdBody.querySelectorAll('pre code');
            if (wasNearBottom && codeBlocks.length > 0 && getStreamingScrollMode() !== 'label-top') {
                holdAutoScrollAtBottom(900);
                observeAutoScrollResizes([el, bubble, mdBody, ...mdBody.querySelectorAll('pre')]);
            }
        }

        function getSpeakableTextFromMarkdownHost(host) {
            if (!host) return '';
            const clone = host.cloneNode(true);
            clone.querySelectorAll('pre, code').forEach((node) => node.remove());
            clone.querySelectorAll('br').forEach((br) => br.replaceWith('\n'));
            clone.querySelectorAll('li, h1, h2, h3, h4, h5, h6, p, blockquote, tr, dt, dd').forEach((el) => {
                const text = (el.textContent || '').trim();
                if (!text) return;
                if (!/[.!?。！？,;:…]$/.test(text)) {
                    el.append('.');
                }
                el.append('\n');
            });
            return clone.innerText || clone.textContent || '';
        }

        return {
            appendStreamDelta,
            deduplicateCommittedPending,
            deduplicateTrailingParagraph,
            finalizeMessageContent,
            flushStreamMessageRender,
            getSpeakableTextFromMarkdownHost,
            normalizeComparableTail,
            schedulePendingMarkdownRender,
            scheduleStreamMessageRender,
            splitAssistantSources,
            updateMessageContent,
            updateSyncedMessageContent
        };
    }

    global.DKSTChatStreaming = {
        createChatStreamingController,
        splitAssistantSources
    };
})(window);
