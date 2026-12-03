/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTChatUI(global) {
    function createChatUIController(options = {}) {
        const { refs = {}, deps = {} } = options;
        const {
            chatMessages = null,
            inputArea = null,
            reasoningControlBar = null,
            scrollToBottomBtn = null,
            ttsStatusBar = null
        } = refs;
        const {
            attachStreamingAudioButtonToMessage,
            commitChatScrollMetrics,
            getStreamingScrollMode,
            isAssistantMessageVisiblyEmpty,
            pulseMessageRender,
            refreshChatScrollMetrics,
            runAfterViewportStabilizes,
            savedLibraryIsOpen,
            triggerHaptic,
            updateReasoningControlVisibility
        } = deps;

        let shouldAutoScroll = true;
        let autoScrollHoldTimeout = null;
        let autoScrollResizeObserver = null;
        let lockScrollToLatest = false;
        let suppressNextScrollEvent = false;
        let activeStreamingMessageId = null;
        let pendingScrollToBottomFrame = 0;
        let pendingForcedScrollToBottom = false;
        let latestScrollTarget = 0;
        let chatScrollMetrics = {
            scrollTop: 0,
            scrollHeight: 0,
            clientHeight: 0,
            distanceFromBottom: 0,
            nearBottom: true,
            longScrollable: false
        };
        const TURN_FOCUS_TOP_PADDING_PX = 12;
        const TURN_FOCUS_BOTTOM_EXTRA_PX = 160;
        const TURN_FOCUS_MIN_SPACER_PX = 360;
        let turnFocusApplied = false;
        let turnFocusSpacerHeight = 0;
        let pendingTurnFocusFrame = 0;
        let cancelTurnFocusStabilization = null;

        function syncChatScrollMetrics() {
            const metrics = refreshChatScrollMetrics?.();
            if (metrics) {
                chatScrollMetrics = metrics;
                return metrics;
            }
            return chatScrollMetrics;
        }

        function getAssistantMessageParts(elementId) {
            const msgEl = global.document.getElementById(elementId);
            if (!msgEl) return {};
            return {
                msgEl,
                activityShell: msgEl.querySelector('.assistant-activity-shell'),
                reasoningHost: msgEl.querySelector('.assistant-reasoning'),
                toolsHost: msgEl.querySelector('.assistant-tools'),
                sourcesHost: msgEl.querySelector('.assistant-sources'),
                bubble: msgEl.querySelector('.assistant-response-card .message-bubble'),
                markdownBody: msgEl.querySelector('.assistant-response-card .markdown-body'),
                committedHost: msgEl.querySelector('.assistant-response-card .markdown-committed'),
                pendingHost: msgEl.querySelector('.assistant-response-card .markdown-pending')
            };
        }

        function setAssistantActionBarReady(elementId) {
            const { msgEl } = getAssistantMessageParts(elementId);
            if (!msgEl) return;
            const actionBar = msgEl.querySelector('.message-actions');
            if (!actionBar) return;
            if (isAssistantMessageVisiblyEmpty?.(msgEl)) return;
            if (actionBar.classList.contains('is-ready') && !actionBar.hidden) {
                attachStreamingAudioButtonToMessage?.(msgEl);
                return;
            }

            actionBar.classList.add('is-pending');

            const finishReadyState = () => {
                if (!actionBar.isConnected) return;
                actionBar.classList.add('is-ready');
                actionBar.classList.remove('is-pending');
                delete actionBar.dataset.readyScheduled;
                attachStreamingAudioButtonToMessage?.(msgEl);
            };

            if (actionBar.dataset.readyScheduled === 'true') {
                finishReadyState();
                return;
            }

            actionBar.dataset.readyScheduled = 'true';
            global.requestAnimationFrame(() => {
                finishReadyState();
            });
            global.setTimeout(() => {
                finishReadyState();
            }, 120);
        }

        function reconcileAssistantActionBarForMessage(msgEl) {
            if (!msgEl || !msgEl.classList?.contains('assistant') || !msgEl.id) return;
            const actionBar = msgEl.querySelector('.message-actions');
            if (!actionBar || isAssistantMessageVisiblyEmpty?.(msgEl)) return;
            setAssistantActionBarReady(msgEl.id);
        }

        function reconcileVisibleAssistantActionBars() {
            if (!chatMessages) return;
            chatMessages.querySelectorAll('.message.assistant').forEach((msgEl) => {
                reconcileAssistantActionBarForMessage(msgEl);
            });
        }

        function isChatNearBottom() {
            if (!chatMessages) return true;
            return !!syncChatScrollMetrics().nearBottom;
        }

        function hasLongScrollableChat() {
            if (!chatMessages) return false;
            return !!syncChatScrollMetrics().longScrollable;
        }

        function updateScrollToBottomButton() {
            if (!scrollToBottomBtn) return;
            syncChatScrollMetrics();
            const shouldShow = !!chatMessages
                && hasLongScrollableChat()
                && !isChatNearBottom()
                && !savedLibraryIsOpen?.();

            if (!shouldShow && global.document.activeElement === scrollToBottomBtn) {
                scrollToBottomBtn.blur();
            }

            scrollToBottomBtn.classList.toggle('is-visible', shouldShow);
            if (shouldShow) {
                scrollToBottomBtn.removeAttribute('aria-hidden');
                scrollToBottomBtn.removeAttribute('inert');
            } else {
                scrollToBottomBtn.setAttribute('inert', '');
            }
            updateReasoningControlVisibility?.();
        }

        function setTurnFocusSpacerHeight(height, options = {}) {
            if (!chatMessages) return;
            const allowShrink = !!options.allowShrink;
            const nextHeight = Math.max(0, Math.round(Number(height) || 0));
            if (!allowShrink && nextHeight < turnFocusSpacerHeight) return;
            if (nextHeight === turnFocusSpacerHeight) return;

            turnFocusSpacerHeight = nextHeight;
            if (turnFocusSpacerHeight > 0) {
                chatMessages.style.setProperty('--turn-focus-spacer-height', `${turnFocusSpacerHeight}px`);
            } else {
                chatMessages.style.removeProperty('--turn-focus-spacer-height');
            }
            syncChatScrollMetrics();
        }

        function clearTurnFocusSpacer() {
            setTurnFocusSpacerHeight(0, { allowShrink: true });
        }

        function ensureTurnFocusSpacer() {
            if (!chatMessages) return;
            const viewportHeight = chatMessages.clientHeight || global.innerHeight || 0;
            const desiredHeight = Math.max(
                TURN_FOCUS_MIN_SPACER_PX,
                Math.round(viewportHeight + TURN_FOCUS_BOTTOM_EXTRA_PX)
            );
            setTurnFocusSpacerHeight(desiredHeight);
        }

        function findTurnMessage(role, turnId) {
            if (!chatMessages || !turnId) return null;
            const selector = `.message.${role}`;
            return Array.from(chatMessages.querySelectorAll(selector))
                .find((el) => el.dataset.turnId === turnId) || null;
        }

        function getActiveTurnFocusTarget() {
            if (!chatMessages || !activeStreamingMessageId) return null;
            const activeMessage = global.document.getElementById(activeStreamingMessageId);
            if (!activeMessage) return null;
            const turnId = String(activeMessage.dataset.turnId || '').trim();
            return findTurnMessage('user', turnId)
                || activeMessage.querySelector('.message-label')
                || activeMessage;
        }

        function focusActiveTurnStart(force = false) {
            if (!chatMessages || !activeStreamingMessageId) return;
            if (turnFocusApplied && !force) return;
            const target = getActiveTurnFocusTarget();
            if (!target) return;

            ensureTurnFocusSpacer();

            const containerRect = chatMessages.getBoundingClientRect();
            const targetRect = target.getBoundingClientRect();
            const delta = targetRect.top - containerRect.top - TURN_FOCUS_TOP_PADDING_PX;
            if (Math.abs(delta) > 1) {
                suppressNextScrollEvent = true;
                chatMessages.scrollTop += delta;
            }
            turnFocusApplied = true;
            chatScrollMetrics = refreshChatScrollMetrics?.() || chatScrollMetrics;
            updateScrollToBottomButton();
        }

        function scheduleActiveTurnFocus(force = false) {
            if (pendingTurnFocusFrame) return;
            pendingTurnFocusFrame = global.requestAnimationFrame(() => {
                pendingTurnFocusFrame = 0;
                focusActiveTurnStart(force);
            });
        }

        function stabilizeActiveTurnFocus() {
            cancelTurnFocusStabilization?.();
            cancelTurnFocusStabilization = null;

            if (typeof runAfterViewportStabilizes !== 'function') return;
            cancelTurnFocusStabilization = runAfterViewportStabilizes(() => {
                focusActiveTurnStart(true);
            });
        }

        function cancelActiveTurnFocusStabilization() {
            cancelTurnFocusStabilization?.();
            cancelTurnFocusStabilization = null;
        }

        function handleChatScroll() {
            if (!chatMessages) return;
            if (suppressNextScrollEvent) {
                suppressNextScrollEvent = false;
                syncChatScrollMetrics();
                updateScrollToBottomButton();
                return;
            }

            const metrics = syncChatScrollMetrics();
            shouldAutoScroll = !!metrics.nearBottom;
            if (!shouldAutoScroll) {
                lockScrollToLatest = false;
                if (autoScrollHoldTimeout) {
                    global.clearTimeout(autoScrollHoldTimeout);
                    autoScrollHoldTimeout = null;
                }
            } else if (turnFocusSpacerHeight > 0) {
                clearTurnFocusSpacer();
                if (chatMessages.classList.contains('is-label-top-streaming')) {
                    chatMessages.classList.remove('is-label-top-streaming');
                    lockScrollToLatest = true;
                }
            }
            updateScrollToBottomButton();
        }

        function setFollowLatest(enabled, options = {}) {
            const followLatest = !!enabled;
            shouldAutoScroll = followLatest;
            lockScrollToLatest = followLatest && options.lock !== false;
            if (!followLatest && autoScrollHoldTimeout) {
                global.clearTimeout(autoScrollHoldTimeout);
                autoScrollHoldTimeout = null;
            }
        }

        function scrollActiveMessageIntoView() {
            if (!chatMessages || !activeStreamingMessageId) return;
            const activeMessage = global.document.getElementById(activeStreamingMessageId);
            if (!activeMessage) return;
            const responseCard = activeMessage.querySelector('.assistant-response-card');
            const target = responseCard || activeMessage;
            const containerRect = chatMessages.getBoundingClientRect();
            const targetRect = target.getBoundingClientRect();
            const inputRect = inputArea ? inputArea.getBoundingClientRect() : null;
            const reasoningHeight = (!reasoningControlBar || reasoningControlBar.hidden)
                ? 0
                : reasoningControlBar.getBoundingClientRect().height;
            const ttsBarHeight = (!ttsStatusBar || ttsStatusBar.hidden)
                ? 0
                : (ttsStatusBar.getBoundingClientRect?.().height || 0);
            const occlusion = inputRect ? Math.max(0, containerRect.bottom - inputRect.top) : 0;
            const extraBarHeight = Math.max(reasoningHeight, ttsBarHeight);
            const desiredBottom = containerRect.bottom - occlusion - Math.max(16, extraBarHeight > 0 ? extraBarHeight + 14 : 16);
            const delta = targetRect.bottom - desiredBottom;

            if (delta > 0) {
                suppressNextScrollEvent = true;
                chatMessages.scrollTop += delta;
                updateScrollToBottomButton();
            }
        }

        function cancelLatestScrollAnimation(stopFollowing = false) {
            if (pendingScrollToBottomFrame) {
                global.cancelAnimationFrame(pendingScrollToBottomFrame);
                pendingScrollToBottomFrame = 0;
            }
            pendingForcedScrollToBottom = false;
            suppressNextScrollEvent = false;
            if (stopFollowing) {
                shouldAutoScroll = false;
                lockScrollToLatest = false;
            }
        }

        function scheduleChatScrollToBottom(options = {}) {
            if (!chatMessages) return;
            const immediate = !!options.immediate;
            const forced = !!options.force;
            const metrics = syncChatScrollMetrics();
            latestScrollTarget = Math.max(0, metrics.scrollHeight - metrics.clientHeight);
            if (immediate) {
                if (pendingScrollToBottomFrame) {
                    global.cancelAnimationFrame(pendingScrollToBottomFrame);
                    pendingScrollToBottomFrame = 0;
                }
                pendingForcedScrollToBottom = false;
                if (Math.abs(latestScrollTarget - chatMessages.scrollTop) > 0.5) {
                    suppressNextScrollEvent = true;
                    chatMessages.scrollTop = latestScrollTarget;
                }
                chatScrollMetrics = refreshChatScrollMetrics?.() || metrics;
                commitChatScrollMetrics?.(chatScrollMetrics);
                scrollActiveMessageIntoView();
                updateScrollToBottomButton();
                return;
            }
            if (pendingScrollToBottomFrame) {
                if (forced) {
                    pendingForcedScrollToBottom = true;
                }
                return;
            }
            pendingForcedScrollToBottom = forced;

            const animate = () => {
                pendingScrollToBottomFrame = 0;
                const allowForced = pendingForcedScrollToBottom;
                if (!chatMessages || (!allowForced && !shouldAutoScroll && !lockScrollToLatest)) {
                    pendingForcedScrollToBottom = false;
                    return;
                }

                const currentMetrics = syncChatScrollMetrics();
                latestScrollTarget = Math.max(0, currentMetrics.scrollHeight - currentMetrics.clientHeight);
                const currentTop = Math.max(0, chatMessages.scrollTop);
                const remaining = latestScrollTarget - currentTop;
                const reducedMotion = global.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
                const nextScrollTop = reducedMotion || Math.abs(remaining) <= 1
                    ? latestScrollTarget
                    : currentTop + (Math.sign(remaining) * Math.max(1, Math.abs(remaining) * 0.34));

                suppressNextScrollEvent = true;
                chatMessages.scrollTop = nextScrollTop;
                chatScrollMetrics = refreshChatScrollMetrics?.() || currentMetrics;
                commitChatScrollMetrics?.(chatScrollMetrics);

                if (Math.abs(latestScrollTarget - chatMessages.scrollTop) > 1) {
                    pendingScrollToBottomFrame = global.requestAnimationFrame(animate);
                    return;
                }

                pendingForcedScrollToBottom = false;
                scrollActiveMessageIntoView();
                updateScrollToBottomButton();
            };

            pendingScrollToBottomFrame = global.requestAnimationFrame(animate);
        }

        function scrollToBottom(force = false, options = {}) {
            if (!chatMessages) return;
            const immediate = !!options.immediate;
            const isManualStreamingMode = getStreamingScrollMode?.() === 'label-top';
            if (isManualStreamingMode && !lockScrollToLatest && !force) return;
            if (!force && !shouldAutoScroll && !lockScrollToLatest) return;
            if (chatMessages.classList.contains('is-label-top-streaming') && !lockScrollToLatest && !force) return;
            clearTurnFocusSpacer();
            scheduleChatScrollToBottom({ force: !!force, immediate });
            if (!isManualStreamingMode) {
                shouldAutoScroll = true;
            } else {
                shouldAutoScroll = false;
            }
        }

        function holdAutoScrollAtBottom(durationMs = 700, force = false) {
            if (!chatMessages) return;
            if (getStreamingScrollMode?.() === 'label-top' && !lockScrollToLatest) return;
            if (!force && !shouldAutoScroll && !lockScrollToLatest) return;
            if (chatMessages.classList.contains('is-label-top-streaming') && !lockScrollToLatest) return;
            clearTurnFocusSpacer();
            if (autoScrollHoldTimeout) {
                global.clearTimeout(autoScrollHoldTimeout);
                autoScrollHoldTimeout = null;
            }
            scheduleChatScrollToBottom();
            autoScrollHoldTimeout = global.setTimeout(() => {
                if (chatMessages && (shouldAutoScroll || lockScrollToLatest)) {
                    scheduleChatScrollToBottom();
                }
                autoScrollHoldTimeout = null;
            }, durationMs);
        }

        function observeAutoScrollResizes(elements) {
            if (!chatMessages || typeof global.ResizeObserver === 'undefined') return;
            if (autoScrollResizeObserver) {
                autoScrollResizeObserver.disconnect();
                autoScrollResizeObserver = null;
            }

            const targets = (elements || []).filter(Boolean);
            if (targets.length === 0) return;
            refreshChatScrollMetrics?.();

            autoScrollResizeObserver = new global.ResizeObserver(() => {
                if (!chatMessages) return;
                const currentMetrics = refreshChatScrollMetrics?.() || chatScrollMetrics;
                const isManualStreamingMode = getStreamingScrollMode?.() === 'label-top';

                if (isManualStreamingMode && !lockScrollToLatest) {
                    ensureTurnFocusSpacer();
                    if (!turnFocusApplied) scheduleActiveTurnFocus();
                    chatScrollMetrics = refreshChatScrollMetrics?.() || currentMetrics;
                    commitChatScrollMetrics?.(chatScrollMetrics);
                    updateScrollToBottomButton();
                } else if (shouldAutoScroll || lockScrollToLatest) {
                    scheduleChatScrollToBottom();
                } else {
                    // The user left the live edge. Content normally grows below the
                    // viewport, so changing scrollTop here steals their reading
                    // position. Native scroll anchoring handles changes above it.
                    chatScrollMetrics = currentMetrics;
                    commitChatScrollMetrics?.(chatScrollMetrics);
                    updateScrollToBottomButton();
                }
            });

            targets.forEach((target) => autoScrollResizeObserver.observe(target));
        }

        function pinActiveMessageLabelToTop() {
            if (!chatMessages || !activeStreamingMessageId) return;
            const activeMessage = global.document.getElementById(activeStreamingMessageId);
            if (!activeMessage) return;
            const label = activeMessage.querySelector('.message-label');
            const target = label || activeMessage;
            const containerRect = chatMessages.getBoundingClientRect();
            const targetRect = target.getBoundingClientRect();
            const topPadding = 12;
            const delta = targetRect.top - containerRect.top - topPadding;
            if (Math.abs(delta) > 1) {
                suppressNextScrollEvent = true;
                chatMessages.scrollTop += delta;
                chatScrollMetrics = refreshChatScrollMetrics?.() || chatScrollMetrics;
                updateScrollToBottomButton();
            }
        }

        function checkAndTriggerLabelPin() {
            if (getStreamingScrollMode?.() !== 'label-top' || !activeStreamingMessageId || shouldAutoScroll || lockScrollToLatest) {
                return;
            }
            scheduleActiveTurnFocus();
        }

        function pinTurnToTop(turnId) {
            if (!chatMessages || !turnId) return;
            const el = global.document.querySelector(`.message[data-turn-id="${turnId}"]`);
            if (!el) return;
            const label = el.querySelector('.message-label');
            const target = label || el;
            const containerRect = chatMessages.getBoundingClientRect();
            const targetRect = target.getBoundingClientRect();
            const topPadding = 12;
            const delta = targetRect.top - containerRect.top - topPadding;
            if (Math.abs(delta) > 1) {
                suppressNextScrollEvent = true;
                chatMessages.scrollTop += delta;
                chatScrollMetrics = refreshChatScrollMetrics?.() || chatScrollMetrics;
                updateScrollToBottomButton();
            }
        }

        function startStreamingMessageAutoScroll(messageId) {
            activeStreamingMessageId = messageId;
            const activeMessage = global.document.getElementById(messageId);
            if (!activeMessage || !chatMessages) return;

            const responseCard = activeMessage.querySelector('.assistant-response-card');
            const markdownBody = activeMessage.querySelector('.markdown-body');
            const codeBlocks = activeMessage.querySelectorAll('pre');

            if (getStreamingScrollMode?.() === 'label-top') {
                chatMessages.classList.add('is-label-top-streaming');
                shouldAutoScroll = false;
                lockScrollToLatest = false;
                turnFocusApplied = false;
                ensureTurnFocusSpacer();
                observeAutoScrollResizes([activeMessage, responseCard, markdownBody, ...codeBlocks]);
                scheduleActiveTurnFocus(true);
                stabilizeActiveTurnFocus();
                global.requestAnimationFrame(() => {
                    shouldAutoScroll = false;
                    lockScrollToLatest = false;
                });
            } else {
                turnFocusApplied = false;
                clearTurnFocusSpacer();
                observeAutoScrollResizes([activeMessage, responseCard, markdownBody, ...codeBlocks]);
            }
        }

        function stopStreamingMessageAutoScroll() {
            cancelActiveTurnFocusStabilization();
            activeStreamingMessageId = null;
            turnFocusApplied = false;
            if (pendingTurnFocusFrame) {
                global.cancelAnimationFrame(pendingTurnFocusFrame);
                pendingTurnFocusFrame = 0;
            }
            clearTurnFocusSpacer();
            if (getStreamingScrollMode?.() === 'label-top') {
                shouldAutoScroll = false;
                lockScrollToLatest = false;
            } else {
                lockScrollToLatest = false;
            }
            if (chatMessages) {
                chatMessages.classList.remove('is-label-top-streaming');
            }
            if (autoScrollResizeObserver) {
                autoScrollResizeObserver.disconnect();
                autoScrollResizeObserver = null;
            }
            syncChatScrollMetrics();
            updateScrollToBottomButton();
        }

        function jumpToLatestMessages() {
            triggerHaptic?.('success');
            if (chatMessages) {
                chatMessages.classList.remove('is-label-top-streaming');
            }
            clearTurnFocusSpacer();
            shouldAutoScroll = true;
            lockScrollToLatest = true;
            holdAutoScrollAtBottom(900);
            scrollToBottom(true);
            updateScrollToBottomButton();
        }

        if (chatMessages) {
            chatMessages.addEventListener('scroll', handleChatScroll, { passive: true });
            chatMessages.addEventListener('wheel', () => cancelLatestScrollAnimation(true), { passive: true });
            chatMessages.addEventListener('touchstart', () => {
                cancelActiveTurnFocusStabilization();
                cancelLatestScrollAnimation(true);
            }, { passive: true });
            chatMessages.addEventListener('pointerdown', (event) => {
                if (event.pointerType === 'mouse') cancelLatestScrollAnimation(true);
            }, { passive: true });
        }

        return {
            getAssistantMessageParts,
            setAssistantActionBarReady,
            reconcileAssistantActionBarForMessage,
            reconcileVisibleAssistantActionBars,
            isChatNearBottom,
            hasLongScrollableChat,
            updateScrollToBottomButton,
            jumpToLatestMessages,
            scrollToBottom,
            holdAutoScrollAtBottom,
            scheduleChatScrollToBottom,
            observeAutoScrollResizes,
            scrollActiveMessageIntoView,
            pinActiveMessageLabelToTop,
            checkAndTriggerLabelPin,
            pinTurnToTop,
            startStreamingMessageAutoScroll,
            stopStreamingMessageAutoScroll,
            setFollowLatest
        };
    }

    global.DKSTChatUI = {
        createChatUIController
    };
})(window);
