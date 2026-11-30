/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTSession(global) {
    function createSessionController(options = {}) {
        const { deps = {} } = options;
        const {
            buildSessionFetchOptions,
            getCurrentUser,
            onChatHistoryExternalSync,
            onExternalConfigSync,
            onLLMActivitySyncState,
            onSavedTurnsExternalSync
        } = deps;

        const savedTurnsSyncChannel = typeof global.BroadcastChannel !== 'undefined'
            ? new global.BroadcastChannel('dkst-saved-turns-sync')
            : null;
        const configSyncChannel = typeof global.BroadcastChannel !== 'undefined'
            ? new global.BroadcastChannel('dkst-config-sync')
            : null;
        const llmActivitySyncChannel = typeof global.BroadcastChannel !== 'undefined'
            ? new global.BroadcastChannel('dkst-llm-activity-sync')
            : null;
        const chatHistorySyncChannel = typeof global.BroadcastChannel !== 'undefined'
            ? new global.BroadcastChannel('dkst-chat-history-sync')
            : null;
        const localLLMActivitySourceId = `chat-${Math.random().toString(36).slice(2, 10)}`;
        const localHistorySyncSourceId = `history-${Math.random().toString(36).slice(2, 10)}`;

        let syncListenersAttached = false;
        let llmActivityListenerAttached = false;

        function broadcastConfigSync() {
            const payload = {
                type: 'config-updated',
                timestamp: Date.now()
            };
            try {
                configSyncChannel?.postMessage(payload);
            } catch (err) {
                console.warn('Failed to broadcast config sync channel event:', err);
            }
            try {
                global.localStorage.setItem('dkst-config-sync', JSON.stringify(payload));
            } catch (err) {
                console.warn('Failed to broadcast config via storage:', err);
            }
        }

        async function handleExternalConfigSync() {
            try {
                await onExternalConfigSync?.();
            } catch (err) {
                console.warn('Failed to sync config from external event:', err);
            }
        }

        function handleSavedTurnsExternalSync() {
            if (!getCurrentUser?.()) return;
            onSavedTurnsExternalSync?.();
        }

        function broadcastSavedTurnsChange(reason = 'updated') {
            const payload = {
                type: 'saved-turns-sync',
                reason,
                userId: getCurrentUser?.()?.id || '',
                timestamp: Date.now()
            };
            try {
                savedTurnsSyncChannel?.postMessage(payload);
            } catch (err) {
                console.warn('Failed to broadcast saved turns via channel:', err);
            }
            try {
                global.localStorage.setItem('savedTurnsSyncEvent', JSON.stringify(payload));
            } catch (err) {
                console.warn('Failed to broadcast saved turns via storage:', err);
            }
        }

        function handleChatHistoryExternalSync(payload) {
            if (!getCurrentUser?.() || !payload || typeof payload !== 'object') return;
            if (payload.sourceId && payload.sourceId === localHistorySyncSourceId) return;
            const currentUserId = getCurrentUser?.()?.id || '';
            if (payload.userId && currentUserId && payload.userId !== currentUserId) return;
            onChatHistoryExternalSync?.(payload);
        }

        function broadcastChatHistoryChange(change = {}) {
            const normalized = typeof change === 'string' ? { type: change } : (change || {});
            const payload = {
                ...normalized,
                channel: 'dkst-chat-history-sync',
                type: String(normalized.type || 'updated').trim() || 'updated',
                sourceId: localHistorySyncSourceId,
                userId: getCurrentUser?.()?.id || '',
                timestamp: Date.now()
            };
            try {
                chatHistorySyncChannel?.postMessage(payload);
            } catch (err) {
                console.warn('Failed to broadcast chat history via channel:', err);
            }
            try {
                global.localStorage?.setItem('dkst-chat-history-sync', JSON.stringify(payload));
            } catch (err) {
                console.warn('Failed to broadcast chat history via storage:', err);
            }
        }

        function setupSyncListeners() {
            if (syncListenersAttached) return;
            syncListenersAttached = true;

            if (savedTurnsSyncChannel) {
                savedTurnsSyncChannel.onmessage = (event) => {
                    const payload = event?.data;
                    if (!payload || payload.type !== 'saved-turns-sync') return;
                    const currentUserId = getCurrentUser?.()?.id || '';
                    if (payload.userId && currentUserId && payload.userId !== currentUserId) return;
                    handleSavedTurnsExternalSync();
                };
            }

            if (configSyncChannel) {
                configSyncChannel.onmessage = (event) => {
                    const payload = event?.data;
                    if (!payload || payload.type !== 'config-updated') return;
                    handleExternalConfigSync();
                };
            }

            if (chatHistorySyncChannel) {
                chatHistorySyncChannel.onmessage = (event) => {
                    const payload = event?.data;
                    if (!payload || payload.channel !== 'dkst-chat-history-sync') return;
                    handleChatHistoryExternalSync(payload);
                };
            }

            global.addEventListener('storage', (event) => {
                if (event.key !== 'savedTurnsSyncEvent' || !event.newValue) return;
                try {
                    const payload = JSON.parse(event.newValue);
                    if (!payload || payload.type !== 'saved-turns-sync') return;
                    const currentUserId = getCurrentUser?.()?.id || '';
                    if (payload.userId && currentUserId && payload.userId !== currentUserId) return;
                    handleSavedTurnsExternalSync();
                } catch (err) {
                    console.warn('Failed to parse saved turn sync payload:', err);
                }
            });

            global.addEventListener('storage', (event) => {
                if (event.key !== 'dkst-config-sync' || !event.newValue) return;
                try {
                    const payload = JSON.parse(event.newValue);
                    if (!payload || payload.type !== 'config-updated') return;
                    handleExternalConfigSync();
                } catch (err) {
                    console.warn('Failed to parse config sync payload:', err);
                }
            });

            global.addEventListener('storage', (event) => {
                if (event.key !== 'dkst-chat-history-sync' || !event.newValue) return;
                try {
                    const payload = JSON.parse(event.newValue);
                    if (!payload || payload.channel !== 'dkst-chat-history-sync') return;
                    handleChatHistoryExternalSync(payload);
                } catch (err) {
                    console.warn('Failed to parse chat history sync payload:', err);
                }
            });
        }

        function broadcastLLMActivityState(busy, phase = 'answering') {
            if (!llmActivitySyncChannel) return;
            try {
                llmActivitySyncChannel.postMessage({
                    sourceId: localLLMActivitySourceId,
                    busy: !!busy,
                    phase: String(phase || '').trim().toLowerCase() || 'answering',
                    at: Date.now()
                });
            } catch (error) {
                console.warn('[LLMActivitySync] broadcast failed:', error);
            }
        }

        function setupLLMActivitySyncListener() {
            if (llmActivityListenerAttached || !llmActivitySyncChannel) return;
            llmActivityListenerAttached = true;

            llmActivitySyncChannel.addEventListener('message', (event) => {
                const state = event?.data || {};
                if (state?.sourceId === localLLMActivitySourceId) {
                    return;
                }
                onLLMActivitySyncState?.(state);
            });
        }

        async function fetchLastSession() {
            try {
                const response = await global.fetch('/api/last-session', buildSessionFetchOptions());
                if (!response.ok) {
                    return null;
                }
                const data = await response.json();
                if (!data.has_session) {
                    return null;
                }
                return data;
            } catch (e) {
                console.warn('Failed to fetch last session:', e);
                return null;
            }
        }

        async function fetchCurrentChatSession(sessionId = null) {
            try {
                const params = new URLSearchParams();
                if (sessionId !== null && sessionId !== undefined && String(sessionId).trim() !== '') {
                    params.set('session_id', String(sessionId).trim());
                }
                const url = `/api/chat-session/current${params.toString() ? `?${params.toString()}` : ''}`;
                const response = await global.fetch(url, buildSessionFetchOptions());
                if (!response.ok) return null;
                const data = await response.json();
                return data?.has_session ? data.item : null;
            } catch (e) {
                console.warn('Failed to fetch current chat session:', e);
                return null;
            }
        }

        async function fetchCurrentChatSessionEvents(afterSeq = 0, limit = 400, sessionId = null) {
            try {
                const params = new URLSearchParams({
                    after_seq: String(afterSeq),
                    limit: String(limit)
                });
                if (sessionId !== null && sessionId !== undefined && String(sessionId).trim() !== '') {
                    params.set('session_id', String(sessionId).trim());
                }
                const response = await global.fetch(`/api/chat-session/events?${params.toString()}`, buildSessionFetchOptions());
                if (!response.ok) return { session: null, items: [], totalCount: 0 };
                const data = await response.json();
                return {
                    session: data?.has_session ? data.session : null,
                    items: Array.isArray(data?.items) ? data.items : [],
                    totalCount: Number(data?.total_count || 0)
                };
            } catch (e) {
                console.warn('Failed to fetch current chat session events:', e);
                return { session: null, items: [], totalCount: 0 };
            }
        }

        function openCurrentChatSessionEventStream(options = {}) {
            if (typeof global.EventSource !== 'function') {
                return null;
            }

            const {
                afterSeq = 0,
                sessionId = null,
                onOpen = null,
                onSession = null,
                onEvent = null,
                onHeartbeat = null,
                onError = null
            } = options;

            const params = new URLSearchParams();
            if (sessionId !== null && sessionId !== undefined && String(sessionId).trim() !== '') {
                params.set('session_id', String(sessionId).trim());
            }
            if (Number.isFinite(Number(afterSeq)) && Number(afterSeq) > 0) {
                params.set('after_seq', String(Math.max(0, Number(afterSeq))));
            }

            const url = `/api/chat-session/events/stream${params.toString() ? `?${params.toString()}` : ''}`;
            const source = new global.EventSource(url, { withCredentials: true });

            const parsePayload = (event) => {
                const raw = String(event?.data || '').trim();
                if (!raw) return null;
                try {
                    return JSON.parse(raw);
                } catch (err) {
                    console.warn('Failed to parse SSE payload:', err, raw);
                    return null;
                }
            };

            source.addEventListener('open', (event) => {
                onOpen?.(event);
            });

            source.addEventListener('session', (event) => {
                const payload = parsePayload(event);
                if (payload) {
                    onSession?.(payload);
                }
            });

            source.addEventListener('chat_event', (event) => {
                const payload = parsePayload(event);
                if (payload) {
                    onEvent?.(payload);
                }
            });

            source.addEventListener('heartbeat', (event) => {
                onHeartbeat?.(event);
            });

            source.addEventListener('error', (event) => {
                const payload = parsePayload(event);
                onError?.(event, payload);
            });

            return source;
        }

        function closeCurrentChatSessionEventStream(source) {
            try {
                source?.close?.();
            } catch (err) {
                console.warn('Failed to close chat session event stream:', err);
            }
        }

        return {
            broadcastChatHistoryChange,
            broadcastConfigSync,
            broadcastLLMActivityState,
            broadcastSavedTurnsChange,
            closeCurrentChatSessionEventStream,
            fetchCurrentChatSession,
            fetchCurrentChatSessionEvents,
            fetchLastSession,
            openCurrentChatSessionEventStream,
            setupLLMActivitySyncListener,
            setupSyncListeners
        };
    }

    global.DKSTSession = {
        createSessionController
    };
})(window);
