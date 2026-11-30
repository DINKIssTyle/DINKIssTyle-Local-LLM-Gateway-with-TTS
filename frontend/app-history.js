/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTHistory(global) {
    const GROUP_ORDER = ['pinned', 'today', 'yesterday', 'prev7', 'prev30', 'older'];
    const DEFAULT_SEARCH_DEBOUNCE_MS = 180;
    const DEFAULT_UNDO_TIMEOUT_MS = 10000;
    const DEFAULT_DRAFT_DEBOUNCE_MS = 250;

    function defaultEscapeHtml(text) {
        return String(text ?? '')
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;');
    }

    function defaultEscapeAttr(value) {
        return String(value ?? '')
            .replace(/&/g, '&amp;')
            .replace(/"/g, '&quot;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;');
    }

    function parseNullableDate(raw) {
        if (!raw) return '';
        if (typeof raw === 'string') return raw.trim();
        if (typeof raw === 'object') {
            if (raw.Valid === false) return '';
            if (raw.Valid === true && raw.Time) return String(raw.Time).trim();
            if (raw.time) return String(raw.time).trim();
        }
        return '';
    }

    function toTimestampMs(value) {
        if (!value) return 0;
        if (value instanceof Date) {
            const ms = value.getTime();
            return Number.isFinite(ms) ? ms : 0;
        }
        const ms = Date.parse(String(value));
        return Number.isFinite(ms) ? ms : 0;
    }

    function normalizeSessionSummary(raw = {}) {
        const idRaw = raw.id ?? raw.ID ?? '';
        const id = typeof idRaw === 'number' ? idRaw : (String(idRaw).trim() && /^\d+$/.test(String(idRaw).trim()) ? Number(idRaw) : String(idRaw || '').trim());
        const status = String(raw.status ?? raw.Status ?? 'idle').trim().toLowerCase() || 'idle';
        const createdAt = parseNullableDate(raw.created_at ?? raw.createdAt ?? raw.CreatedAt);
        const updatedAt = parseNullableDate(raw.updated_at ?? raw.updatedAt ?? raw.UpdatedAt) || createdAt;
        const lastMessageAt = parseNullableDate(raw.last_message_at ?? raw.lastMessageAt ?? raw.LastMessageAt) || updatedAt;
        const pinnedAt = parseNullableDate(raw.pinned_at ?? raw.pinnedAt ?? raw.PinnedAt);
        const deletedAt = parseNullableDate(raw.deleted_at ?? raw.deletedAt ?? raw.DeletedAt);

        return {
            id,
            sessionKey: String(raw.session_key ?? raw.sessionKey ?? raw.SessionKey ?? '').trim(),
            title: String(raw.title ?? raw.Title ?? '').trim(),
            titleSource: String(raw.title_source ?? raw.titleSource ?? raw.TitleSource ?? 'auto_pending').trim() || 'auto_pending',
            pinned: Boolean(raw.pinned ?? raw.Pinned ?? false),
            pinnedAt,
            archived: Boolean(raw.archived ?? raw.Archived ?? false),
            deletedAt,
            modelId: String(raw.model_id ?? raw.modelId ?? raw.ModelID ?? '').trim(),
            llmMode: String(raw.llm_mode ?? raw.llmMode ?? raw.LLMMode ?? 'standard').trim() || 'standard',
            status,
            isRunning: Boolean(raw.isRunning) || status === 'running',
            preview: String(raw.last_message_preview ?? raw.preview ?? raw.LastMessagePreview ?? '').trim(),
            snippet: String(raw.snippet ?? raw.Snippet ?? '').trim(),
            messageCount: Number(raw.message_count ?? raw.messageCount ?? raw.MessageCount ?? 0) || 0,
            createdAt,
            updatedAt,
            lastMessageAt,
            version: Number(raw.version ?? raw.Version ?? 1) || 1
        };
    }

    function getCalendarDayNumber(dateInput, timeZone) {
        const ms = toTimestampMs(dateInput);
        if (!ms) return null;
        const date = new Date(ms);
        try {
            const formatter = new Intl.DateTimeFormat('en-CA', {
                timeZone: timeZone || undefined,
                year: 'numeric',
                month: '2-digit',
                day: '2-digit'
            });
            const parts = formatter.formatToParts(date);
            const year = Number(parts.find((p) => p.type === 'year')?.value);
            const month = Number(parts.find((p) => p.type === 'month')?.value);
            const day = Number(parts.find((p) => p.type === 'day')?.value);
            if (Number.isFinite(year) && Number.isFinite(month) && Number.isFinite(day)) {
                return Math.floor(Date.UTC(year, month - 1, day) / 86400000);
            }
        } catch (_) {
            // Fallback to local Date components if Intl timeZone is unsupported.
        }
        return Math.floor(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86400000);
    }

    function groupSessionsByDate(items = [], options = {}) {
        const timeZone = options.timeZone
            || global.Intl?.DateTimeFormat?.().resolvedOptions?.().timeZone
            || 'UTC';
        const nowInput = options.now instanceof Date ? options.now : new Date(options.now || Date.now());
        const todayDay = getCalendarDayNumber(nowInput, timeZone);

        const buckets = Object.fromEntries(GROUP_ORDER.map((key) => [key, []]));
        const normalized = (Array.isArray(items) ? items : [])
            .map((entry) => normalizeSessionSummary(entry))
            .filter((entry) => !entry.deletedAt);

        for (const item of normalized) {
            if (item.pinned) {
                buckets.pinned.push(item);
                continue;
            }
            const refDate = item.lastMessageAt || item.updatedAt || item.createdAt;
            const itemDay = getCalendarDayNumber(refDate, timeZone);
            if (itemDay === null || todayDay === null) {
                buckets.older.push(item);
                continue;
            }
            const diffDays = todayDay - itemDay;
            if (diffDays <= 0) {
                buckets.today.push(item);
            } else if (diffDays === 1) {
                buckets.yesterday.push(item);
            } else if (diffDays <= 7) {
                buckets.prev7.push(item);
            } else if (diffDays <= 30) {
                buckets.prev30.push(item);
            } else {
                buckets.older.push(item);
            }
        }

        const sortDesc = (a, b, preferPinnedAt = false) => {
            const aTime = toTimestampMs(preferPinnedAt ? (a.pinnedAt || a.lastMessageAt || a.updatedAt) : (a.lastMessageAt || a.updatedAt || a.createdAt));
            const bTime = toTimestampMs(preferPinnedAt ? (b.pinnedAt || b.lastMessageAt || b.updatedAt) : (b.lastMessageAt || b.updatedAt || b.createdAt));
            if (bTime !== aTime) return bTime - aTime;
            return String(b.id).localeCompare(String(a.id));
        };

        buckets.pinned.sort((a, b) => sortDesc(a, b, true));
        for (const key of GROUP_ORDER) {
            if (key !== 'pinned') {
                buckets[key].sort((a, b) => sortDesc(a, b, false));
            }
        }

        return GROUP_ORDER
            .filter((key) => buckets[key].length > 0)
            .map((key) => ({ key, items: buckets[key] }));
    }

    function formatSessionAsMarkdown(item, snapshot) {
        const title = item?.title || 'Chat Export';
        const lines = [`# ${title}`, ''];
        const turns = Array.isArray(snapshot?.turns) ? snapshot.turns : [];
        for (const turn of turns) {
            if (turn?.user_content) {
                lines.push('## User', '', String(turn.user_content), '');
            }
            if (turn?.assistant_content) {
                lines.push('## Assistant', '', String(turn.assistant_content), '');
            }
        }
        return lines.join('\n').trim() + '\n';
    }

    function createHistoryController(options = {}) {
        const deps = options.deps || options || {};
        const {
            buildSessionFetchOptions = (extra = {}) => ({ credentials: 'include', cache: 'no-store', ...extra }),
            getCurrentUser = () => null,
            broadcastChatHistoryChange = null,
            onSelectSession = null,
            onCreateNewChat = null,
            onSessionDeleted = null,
            onSessionUpdated = null,
            onUndoAvailable = null,
            showToast = null,
            t = (key) => key,
            escapeHtml = global.DKSTAppUtils?.escapeHtml || defaultEscapeHtml,
            escapeAttr = global.DKSTAppUtils?.escapeAttr || defaultEscapeAttr,
            now = () => new Date(),
            timeZone = '',
            searchDebounceMs = DEFAULT_SEARCH_DEBOUNCE_MS,
            undoTimeoutMs = DEFAULT_UNDO_TIMEOUT_MS,
            draftDebounceMs = DEFAULT_DRAFT_DEBOUNCE_MS
        } = deps;

        const fetchImpl = deps.fetch || global.fetch?.bind(global);
        const cache = deps.cache || (global.DKSTHistoryCache?.createHistoryCache ? global.DKSTHistoryCache.createHistoryCache() : null);

        let ownerUserId = '';
        let sessions = [];
        let searchResults = null;
        let activeSessionId = null;
        let query = '';
        let showArchived = false;
        let loading = false;
        let offline = false;
        let pendingUndo = null;
        let undoTimer = null;

        let listVersion = 0;
        let searchVersion = 0;
        let switchToken = 0;
        let listAbortController = null;
        let searchAbortController = null;
        let selectAbortController = null;
        let searchTimer = null;

        const runningSessionIds = new Set();
        const draftTimers = new Map();
        const listeners = new Set();

        function currentUserId() {
            return String(getCurrentUser?.()?.id || '').trim();
        }

        function activeStorageKey(userId) {
            return `dkst-active-session:${userId}`;
        }

        function persistActiveSessionId(userId, sessionId) {
            if (!userId) return;
            try {
                if (sessionId === null || sessionId === undefined || sessionId === '') {
                    global.localStorage?.removeItem(activeStorageKey(userId));
                } else {
                    global.localStorage?.setItem(activeStorageKey(userId), String(sessionId));
                }
            } catch (_) {
                // Ignore storage quota/private mode errors.
            }
        }

        function readStoredActiveSessionId(userId) {
            if (!userId) return null;
            try {
                const raw = global.localStorage?.getItem(activeStorageKey(userId));
                if (!raw) return null;
                return /^\d+$/.test(raw) ? Number(raw) : raw;
            } catch (_) {
                return null;
            }
        }

        function clearUndoTimer() {
            if (undoTimer) {
                global.clearTimeout(undoTimer);
                undoTimer = null;
            }
        }

        function clearSearchTimer() {
            if (searchTimer) {
                global.clearTimeout(searchTimer);
                searchTimer = null;
            }
        }

        function clearAllDraftTimers() {
            for (const timer of draftTimers.values()) {
                global.clearTimeout(timer);
            }
            draftTimers.clear();
        }

        function checkOwner() {
            const uid = currentUserId();
            if (ownerUserId === uid) return uid;
            ownerUserId = uid;
            listVersion += 1;
            searchVersion += 1;
            switchToken += 1;
            listAbortController?.abort();
            searchAbortController?.abort();
            selectAbortController?.abort();
            listAbortController = null;
            searchAbortController = null;
            selectAbortController = null;
            clearSearchTimer();
            clearUndoTimer();
            clearAllDraftTimers();
            sessions = [];
            searchResults = null;
            activeSessionId = readStoredActiveSessionId(uid);
            query = '';
            showArchived = false;
            loading = false;
            offline = false;
            pendingUndo = null;
            runningSessionIds.clear();
            emit();
            return uid;
        }

        function applyRunningOverlay(list) {
            return list.map((item) => {
                const running = runningSessionIds.has(String(item.id)) || item.status === 'running';
                return running === item.isRunning ? item : { ...item, isRunning: running };
            });
        }

        function getVisibleSessions() {
            const needle = String(query || '').trim().toLowerCase();
            if (needle) {
                if (Array.isArray(searchResults)) {
                    return applyRunningOverlay(searchResults);
                }
                return applyRunningOverlay(sessions.filter((item) => {
                    if (Boolean(item.archived) !== Boolean(showArchived)) return false;
                    const haystack = `${item.title}\n${item.preview}\n${item.snippet}`.toLowerCase();
                    return haystack.includes(needle);
                }));
            }
            return applyRunningOverlay(sessions.filter((item) => Boolean(item.archived) === Boolean(showArchived)));
        }

        function getSidebarGroups() {
            return groupSessionsByDate(getVisibleSessions(), {
                now: now(),
                timeZone: timeZone || undefined
            });
        }

        function getState() {
            return {
                groups: getSidebarGroups(),
                sessions: getVisibleSessions(),
                activeSessionId,
                query,
                showArchived,
                loading,
                offline,
                runningSessionIds: Array.from(runningSessionIds),
                pendingUndo: pendingUndo ? { ...pendingUndo } : null
            };
        }

        function emit() {
            const snapshot = getState();
            for (const listener of listeners) {
                try {
                    listener(snapshot);
                } catch (err) {
                    console.warn('[History] subscriber error:', err);
                }
            }
        }

        function subscribe(listener) {
            if (typeof listener !== 'function') return () => {};
            listeners.add(listener);
            listener(getState());
            return () => listeners.delete(listener);
        }

        function upsertLocalSession(rawItem, { prepend = false } = {}) {
            const normalized = normalizeSessionSummary(rawItem);
            if (normalized.isRunning) {
                runningSessionIds.add(String(normalized.id));
            } else if (normalized.status && normalized.status !== 'running') {
                runningSessionIds.delete(String(normalized.id));
            }
            const existingIndex = sessions.findIndex((item) => String(item.id) === String(normalized.id));
            if (existingIndex >= 0) {
                sessions = sessions.map((item, idx) => (idx === existingIndex ? normalized : item));
            } else if (prepend) {
                sessions = [normalized, ...sessions];
            } else {
                sessions = [...sessions, normalized];
            }
            return normalized;
        }

        async function loadSessions(opts = {}) {
            const uid = checkOwner();
            if (!uid) return [];
            if (typeof opts.archived === 'boolean') {
                showArchived = opts.archived;
            }
            const token = ++listVersion;
            const account = uid;
            listAbortController?.abort();
            listAbortController = typeof AbortController === 'function' ? new AbortController() : null;
            loading = true;
            emit();

            const params = new URLSearchParams();
            if (showArchived) params.set('archived', '1');
            if (opts.limit) params.set('limit', String(opts.limit));
            if (opts.cursor) params.set('cursor', String(opts.cursor));
            const qs = params.toString();
            const url = `/api/chat-sessions${qs ? `?${qs}` : ''}`;

            try {
                const response = await fetchImpl(url, buildSessionFetchOptions({
                    signal: listAbortController?.signal
                }));
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = await response.json();
                if (token !== listVersion || account !== currentUserId()) return sessions;

                const incoming = (Array.isArray(data?.items) ? data.items : []).map(normalizeSessionSummary);
                sessions = incoming;
                offline = false;
                for (const item of incoming) {
                    if (item.status === 'running') {
                        runningSessionIds.add(String(item.id));
                    } else {
                        runningSessionIds.delete(String(item.id));
                    }
                }
                if (!showArchived && cache) {
                    cache.setSessions(account, incoming).catch(() => {});
                }
                return incoming;
            } catch (err) {
                if (err?.name === 'AbortError' || token !== listVersion || account !== currentUserId()) {
                    return sessions;
                }
                offline = true;
                if (cache) {
                    const cached = await cache.getSessions(account).catch(() => null);
                    if (token === listVersion && account === currentUserId() && Array.isArray(cached)) {
                        sessions = cached.map(normalizeSessionSummary);
                    }
                }
                return sessions;
            } finally {
                if (token === listVersion && account === currentUserId()) {
                    loading = false;
                    emit();
                }
            }
        }

        async function selectSession(id, opts = {}) {
            const uid = checkOwner();
            if (!uid) return null;
            const targetId = id === null || id === undefined ? '' : String(id).trim();
            if (!targetId) return null;

            const token = ++switchToken;
            const account = uid;
            selectAbortController?.abort();
            selectAbortController = typeof AbortController === 'function' ? new AbortController() : null;

            activeSessionId = /^\d+$/.test(targetId) ? Number(targetId) : targetId;
            persistActiveSessionId(account, activeSessionId);
            emit();

            if (cache && !opts.skipCache) {
                const cached = await cache.getSnapshot(account, targetId).catch(() => null);
                if (token !== switchToken || account !== currentUserId()) return null;
                if (cached) {
                    onSelectSession?.({
                        session: cached.item ? normalizeSessionSummary(cached.item) : null,
                        snapshot: cached.snapshot || null,
                        fromCache: true,
                        switchToken: token
                    });
                }
            }

            if (token !== switchToken || account !== currentUserId()) return null;

            try {
                const response = await fetchImpl(`/api/chat-sessions/${encodeURIComponent(targetId)}`, buildSessionFetchOptions({
                    signal: selectAbortController?.signal
                }));
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = await response.json();
                if (token !== switchToken || account !== currentUserId()) return null;

                const normalized = data?.item ? upsertLocalSession(data.item) : null;
                const snapshot = data?.snapshot || null;
                offline = false;
                if (cache && normalized) {
                    cache.setSnapshot(account, targetId, { item: normalized, snapshot }).catch(() => {});
                }
                emit();
                const result = { session: normalized, snapshot, fromCache: false, switchToken: token };
                await onSelectSession?.(result);
                return result;
            } catch (err) {
                if (err?.name === 'AbortError' || token !== switchToken || account !== currentUserId()) {
                    return null;
                }
                offline = true;
                emit();
                return null;
            }
        }

        function search(value) {
            const uid = checkOwner();
            query = String(value ?? '');
            clearSearchTimer();
            searchVersion += 1;
            searchAbortController?.abort();
            searchAbortController = null;

            const trimmed = query.trim();
            if (!trimmed) {
                searchResults = null;
                emit();
                return;
            }

            // Instant local filter while debounced FTS5 query runs.
            searchResults = null;
            emit();

            if (!uid) return;
            const token = searchVersion;
            const account = uid;

            searchTimer = global.setTimeout(async () => {
                searchTimer = null;
                if (token !== searchVersion || account !== currentUserId()) return;
                searchAbortController = typeof AbortController === 'function' ? new AbortController() : null;
                const params = new URLSearchParams({ q: trimmed });
                if (showArchived) params.set('archived', '1');
                try {
                    const response = await fetchImpl(`/api/chat-sessions?${params.toString()}`, buildSessionFetchOptions({
                        signal: searchAbortController?.signal
                    }));
                    if (!response.ok) throw new Error(`HTTP ${response.status}`);
                    const data = await response.json();
                    if (token !== searchVersion || account !== currentUserId()) return;
                    searchResults = (Array.isArray(data?.items) ? data.items : []).map(normalizeSessionSummary);
                    offline = false;
                    emit();
                } catch (err) {
                    if (err?.name === 'AbortError' || token !== searchVersion || account !== currentUserId()) return;
                    // Keep local fallback filter active on offline/error.
                    offline = true;
                    emit();
                }
            }, Math.max(0, Number(searchDebounceMs) || DEFAULT_SEARCH_DEBOUNCE_MS));
        }

        async function createNewChat(opts = {}) {
            const uid = checkOwner();
            if (!uid) return null;
            switchToken += 1;
            selectAbortController?.abort();

            if (opts.localOnly) {
                activeSessionId = null;
                persistActiveSessionId(uid, null);
                emit();
                await onCreateNewChat?.(null);
                return null;
            }

            try {
                const body = {};
                if (opts.title) body.title = String(opts.title).trim();
                if (opts.modelId) body.model_id = String(opts.modelId).trim();
                if (opts.llmMode) body.llm_mode = String(opts.llmMode).trim();

                const response = await fetchImpl('/api/chat-sessions', buildSessionFetchOptions({
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify(body)
                }));
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = await response.json();
                if (uid !== currentUserId()) return null;
                const item = data?.item ? upsertLocalSession(data.item, { prepend: true }) : null;
                if (item) {
                    activeSessionId = item.id;
                    persistActiveSessionId(uid, item.id);
                    if (cache) cache.setSessions(uid, sessions).catch(() => {});
                    broadcastChatHistoryChange?.({
                        type: 'created',
                        sessionId: item.id,
                        version: item.version
                    });
                }
                offline = false;
                emit();
                await onCreateNewChat?.(item);
                return item;
            } catch (err) {
                console.warn('[History] createNewChat failed:', err);
                showToast?.(t('history.createFailed'), true);
                return null;
            }
        }

        async function patchSessionOptimistic(id, optimisticPatch, requestBody, errorKey) {
            const uid = checkOwner();
            if (!uid) return null;
            const targetIndex = sessions.findIndex((item) => String(item.id) === String(id));
            if (targetIndex < 0) return null;

            const previous = sessions[targetIndex];
            const optimistic = { ...previous, ...optimisticPatch };
            sessions = sessions.map((item, idx) => (idx === targetIndex ? optimistic : item));
            emit();

            try {
                const payload = {
                    ...requestBody,
                    expected_version: previous.version
                };
                const response = await fetchImpl(`/api/chat-sessions/${encodeURIComponent(String(id))}`, buildSessionFetchOptions({
                    method: 'PATCH',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify(payload)
                }));
                if (response.status === 409) {
                    const conflictData = await response.json().catch(() => null);
                    if (conflictData?.item && uid === currentUserId()) {
                        const reconciled = upsertLocalSession(conflictData.item);
                        emit();
                        return reconciled;
                    }
                    throw new Error('HTTP 409');
                }
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = await response.json();
                if (uid !== currentUserId()) return null;
                const updated = data?.item ? upsertLocalSession(data.item) : optimistic;
                if (cache) cache.setSessions(uid, sessions).catch(() => {});
                broadcastChatHistoryChange?.({
                    type: 'updated',
                    sessionId: updated.id,
                    version: updated.version
                });
                onSessionUpdated?.(updated);
                emit();
                return updated;
            } catch (err) {
                if (uid === currentUserId()) {
                    sessions = sessions.map((item) => (String(item.id) === String(id) ? previous : item));
                    emit();
                    showToast?.(t(errorKey), true);
                }
                return null;
            }
        }

        async function renameSession(id, nextTitle) {
            const trimmed = String(nextTitle || '').trim();
            if (!trimmed) {
                showToast?.(t('history.renameFailed'), true);
                return null;
            }
            return patchSessionOptimistic(
                id,
                { title: trimmed, titleSource: 'manual' },
                { title: trimmed },
                'history.renameFailed'
            );
        }

        async function togglePin(id) {
            const target = sessions.find((item) => String(item.id) === String(id));
            if (!target) return null;
            const nextPinned = !target.pinned;
            return patchSessionOptimistic(
                id,
                { pinned: nextPinned, pinnedAt: nextPinned ? now().toISOString() : '' },
                { pinned: nextPinned },
                'history.pinFailed'
            );
        }

        async function toggleArchive(id) {
            const target = sessions.find((item) => String(item.id) === String(id));
            if (!target) return null;
            const nextArchived = !target.archived;
            return patchSessionOptimistic(
                id,
                { archived: nextArchived },
                { archived: nextArchived },
                'history.archiveFailed'
            );
        }

        async function deleteSession(id) {
            const uid = checkOwner();
            if (!uid) return false;
            const index = sessions.findIndex((item) => String(item.id) === String(id));
            if (index < 0) return false;

            const target = sessions[index];
            const wasActive = String(activeSessionId) === String(target.id);
            const previousSessions = [...sessions];

            sessions = sessions.filter((item) => String(item.id) !== String(target.id));
            runningSessionIds.delete(String(target.id));

            clearUndoTimer();
            pendingUndo = {
                session: target,
                index,
                wasActive,
                expiresAt: Date.now() + undoTimeoutMs
            };

            if (wasActive) {
                activeSessionId = null;
                persistActiveSessionId(uid, null);
            }

            emit();
            onUndoAvailable?.({ ...pendingUndo });

            undoTimer = global.setTimeout(() => {
                undoTimer = null;
                if (pendingUndo && String(pendingUndo.session.id) === String(target.id)) {
                    pendingUndo = null;
                    emit();
                }
            }, undoTimeoutMs);

            try {
                const response = await fetchImpl(`/api/chat-sessions/${encodeURIComponent(String(target.id))}`, buildSessionFetchOptions({
                    method: 'DELETE'
                }));
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                if (uid !== currentUserId()) return false;
                if (cache) {
                    cache.deleteSnapshot(uid, target.id).catch(() => {});
                    cache.setSessions(uid, sessions).catch(() => {});
                }
                broadcastChatHistoryChange?.({
                    type: 'deleted',
                    sessionId: target.id
                });
                onSessionDeleted?.(target.id, { wasActive, nextActiveSessionId: activeSessionId });
                return true;
            } catch (err) {
                if (uid === currentUserId()) {
                    clearUndoTimer();
                    pendingUndo = null;
                    sessions = previousSessions;
                    if (wasActive) {
                        activeSessionId = target.id;
                        persistActiveSessionId(uid, activeSessionId);
                    }
                    emit();
                    showToast?.(t('history.deleteFailed'), true);
                }
                return false;
            }
        }

        async function undoDelete(id) {
            const uid = checkOwner();
            if (!uid || !pendingUndo) return null;
            const targetId = id !== undefined && id !== null ? String(id) : String(pendingUndo.session.id);
            if (String(pendingUndo.session.id) !== targetId) return null;

            const savedUndo = pendingUndo;
            clearUndoTimer();
            pendingUndo = null;

            const restoredList = [...sessions];
            const insertAt = Math.min(savedUndo.index, restoredList.length);
            restoredList.splice(insertAt, 0, savedUndo.session);
            sessions = restoredList;
            if (savedUndo.wasActive) {
                activeSessionId = savedUndo.session.id;
                persistActiveSessionId(uid, activeSessionId);
            }
            emit();

            try {
                const response = await fetchImpl(`/api/chat-sessions/${encodeURIComponent(targetId)}/restore`, buildSessionFetchOptions({
                    method: 'POST'
                }));
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = await response.json();
                if (uid !== currentUserId()) return null;
                const item = data?.item ? upsertLocalSession(data.item) : savedUndo.session;
                if (cache) cache.setSessions(uid, sessions).catch(() => {});
                broadcastChatHistoryChange?.({
                    type: 'restored',
                    sessionId: item.id,
                    version: item.version
                });
                emit();
                return item;
            } catch (err) {
                if (uid === currentUserId()) {
                    sessions = sessions.filter((item) => String(item.id) !== targetId);
                    emit();
                    showToast?.(t('history.restoreFailed'), true);
                }
                return null;
            }
        }

        async function refreshTitle(id) {
            const uid = checkOwner();
            if (!uid || !id) return null;
            try {
                const response = await fetchImpl(`/api/chat-sessions/${encodeURIComponent(String(id))}/title-refresh`, buildSessionFetchOptions({
                    method: 'POST'
                }));
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = await response.json();
                if (uid !== currentUserId()) return null;
                if (data?.item) {
                    const updated = upsertLocalSession(data.item);
                    if (cache) cache.setSessions(uid, sessions).catch(() => {});
                    broadcastChatHistoryChange?.({
                        type: 'updated',
                        sessionId: updated.id,
                        version: updated.version
                    });
                    onSessionUpdated?.(updated);
                    emit();
                    return updated;
                }
                return null;
            } catch (err) {
                console.warn('[History] refreshTitle failed:', err);
                return null;
            }
        }

        async function exportSession(id, format = 'json') {
            const uid = checkOwner();
            if (!uid || !id) return null;
            const normalizedFormat = format === 'md' || format === 'markdown' ? 'md' : 'json';
            const mimeType = normalizedFormat === 'md' ? 'text/markdown;charset=utf-8' : 'application/json;charset=utf-8';
            const ext = normalizedFormat === 'md' ? 'md' : 'json';
            const filename = `chat-${id}.${ext}`;

            try {
                const response = await fetchImpl(`/api/chat-sessions/${encodeURIComponent(String(id))}/export?format=${normalizedFormat}`, buildSessionFetchOptions());
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const content = await response.text();
                return { filename, content, mimeType };
            } catch (_) {
                const cached = cache ? await cache.getSnapshot(uid, id).catch(() => null) : null;
                const item = cached?.item || sessions.find((entry) => String(entry.id) === String(id)) || null;
                if (!item) return null;
                const content = normalizedFormat === 'md'
                    ? formatSessionAsMarkdown(item, cached?.snapshot)
                    : JSON.stringify({
                        export_version: 1,
                        exported_at: now().toISOString(),
                        session: item,
                        turns: Array.isArray(cached?.snapshot?.turns) ? cached.snapshot.turns : []
                    }, null, 2);
                return { filename, content, mimeType };
            }
        }

        async function importSessions(fileOrPayload) {
            const uid = checkOwner();
            if (!uid || !fileOrPayload) return null;

            let rawText = '';
            if (typeof fileOrPayload === 'string') {
                rawText = fileOrPayload;
            } else if (typeof fileOrPayload.text === 'function') {
                rawText = await fileOrPayload.text();
            } else if (typeof fileOrPayload === 'object') {
                rawText = JSON.stringify(fileOrPayload);
            }

            let parsed;
            try {
                parsed = JSON.parse(rawText);
            } catch (_) {
                showToast?.(t('history.importInvalid'), true);
                return null;
            }

            const response = await fetchImpl('/api/chat-sessions/import', buildSessionFetchOptions({
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(parsed)
            }));
            if (!response.ok) {
                showToast?.(t('history.importFailed'), true);
                throw new Error(`HTTP ${response.status}`);
            }
            const data = await response.json();
            if (uid !== currentUserId()) return null;
            await loadSessions();
            broadcastChatHistoryChange?.({ type: 'created', reason: 'import' });
            return data;
        }

        function saveDraft(sessionId, text) {
            const uid = checkOwner();
            if (!uid || !cache) return;
            const key = `${uid}:${sessionId ? String(sessionId) : '__new__'}`;
            if (draftTimers.has(key)) {
                global.clearTimeout(draftTimers.get(key));
            }
            const timer = global.setTimeout(() => {
                draftTimers.delete(key);
                if (uid !== currentUserId()) return;
                cache.setDraft(uid, sessionId, text).catch(() => {});
            }, Math.max(0, Number(draftDebounceMs) || DEFAULT_DRAFT_DEBOUNCE_MS));
            draftTimers.set(key, timer);
        }

        async function flushDraft(sessionId, text) {
            const uid = checkOwner();
            if (!uid || !cache) return;
            const key = `${uid}:${sessionId ? String(sessionId) : '__new__'}`;
            if (draftTimers.has(key)) {
                global.clearTimeout(draftTimers.get(key));
                draftTimers.delete(key);
            }
            await cache.setDraft(uid, sessionId, text);
        }

        async function getDraft(sessionId) {
            const uid = checkOwner();
            if (!uid || !cache) return '';
            return cache.getDraft(uid, sessionId);
        }

        async function clearDraft(sessionId) {
            return flushDraft(sessionId, '');
        }

        function setSessionRunning(sessionId, running) {
            const key = String(sessionId ?? '').trim();
            if (!key) return;
            if (running) {
                runningSessionIds.add(key);
            } else {
                runningSessionIds.delete(key);
            }
            sessions = sessions.map((item) => (
                String(item.id) === key
                    ? { ...item, isRunning: !!running, status: running ? 'running' : (item.status === 'running' ? 'idle' : item.status) }
                    : item
            ));
            emit();
        }

        function setShowArchived(value) {
            const next = Boolean(value);
            if (next === showArchived) return;
            showArchived = next;
            searchResults = null;
            loadSessions({ archived: next });
        }

        function setActiveSessionId(id) {
            const uid = checkOwner();
            activeSessionId = id === null || id === undefined || id === '' ? null : (/^\d+$/.test(String(id)) ? Number(id) : String(id));
            if (uid) persistActiveSessionId(uid, activeSessionId);
            emit();
        }

        function handleExternalSync(payload) {
            const uid = checkOwner();
            if (!uid || !payload || typeof payload !== 'object') return;
            if (payload.userId && payload.userId !== uid) return;

            if (payload.type === 'stream-state' && payload.sessionId !== undefined) {
                setSessionRunning(payload.sessionId, Boolean(payload.running));
                return;
            }
            if (payload.type === 'deleted' && payload.sessionId !== undefined) {
                const deletedId = String(payload.sessionId);
                sessions = sessions.filter((item) => String(item.id) !== deletedId);
                runningSessionIds.delete(deletedId);
                if (String(activeSessionId) === deletedId) {
                    activeSessionId = null;
                    persistActiveSessionId(uid, null);
                    onSessionDeleted?.(deletedId, { wasActive: true, nextActiveSessionId: null, external: true });
                }
                emit();
                return;
            }
            if (['created', 'updated', 'restored'].includes(payload.type)) {
                loadSessions();
            }
        }

        function renderHistoryGroups(containerEl, renderOptions = {}) {
            if (!containerEl) return;
            const translate = renderOptions.t || t;
            const groups = getSidebarGroups();
            if (groups.length === 0) {
                const emptyKey = query.trim() ? 'history.emptySearch' : (showArchived ? 'history.emptyArchived' : 'history.empty');
                containerEl.innerHTML = `<div class="history-empty" role="status">${escapeHtml(translate(emptyKey))}</div>`;
                return;
            }

            containerEl.innerHTML = groups.map((group) => `
                <section class="history-group" data-history-group="${escapeAttr(group.key)}">
                    <h3 class="history-group-label">${escapeHtml(translate(`history.group.${group.key}`))}</h3>
                    <div class="history-group-items">
                        ${group.items.map((item) => {
                            const isActive = String(item.id) === String(activeSessionId);
                            const title = item.title || translate('history.untitled');
                            const classes = [
                                'history-item',
                                isActive ? 'is-active' : '',
                                item.isRunning ? 'is-running' : '',
                                item.pinned ? 'is-pinned' : ''
                            ].filter(Boolean).join(' ');
                            const snippetHtml = query.trim() && (item.snippet || item.preview)
                                ? `<div class="history-item-snippet" data-snippet>${escapeHtml(item.snippet || item.preview)}</div>`
                                : '';
                            return `
                                <div class="${classes}" data-session-id="${escapeAttr(item.id)}" role="listitem">
                                    <button type="button" class="history-item-main" data-action="select" data-session-id="${escapeAttr(item.id)}" aria-current="${isActive ? 'page' : 'false'}">
                                        ${item.isRunning ? '<span class="history-running-dot" aria-hidden="true"></span>' : ''}
                                        <span class="history-item-title">${escapeHtml(title)}</span>
                                        ${snippetHtml}
                                    </button>
                                    <div class="history-item-actions">
                                        <button type="button" class="history-action-btn" data-action="pin" data-session-id="${escapeAttr(item.id)}" title="${escapeAttr(translate(item.pinned ? 'history.unpin' : 'history.pin'))}" aria-label="${escapeAttr(translate(item.pinned ? 'history.unpin' : 'history.pin'))}"><span class="material-icons-round">${item.pinned ? 'keep_off' : 'push_pin'}</span></button>
                                        <button type="button" class="history-action-btn" data-action="rename" data-session-id="${escapeAttr(item.id)}" title="${escapeAttr(translate('history.rename'))}" aria-label="${escapeAttr(translate('history.rename'))}"><span class="material-icons-round">edit</span></button>
                                        <button type="button" class="history-action-btn" data-action="delete" data-session-id="${escapeAttr(item.id)}" title="${escapeAttr(translate('history.delete'))}" aria-label="${escapeAttr(translate('history.delete'))}"><span class="material-icons-round">delete</span></button>
                                    </div>
                                </div>`;
                        }).join('')}
                    </div>
                </section>`).join('');
        }

        return {
            checkOwner,
            clearDraft,
            createNewChat,
            deleteSession,
            exportSession,
            flushDraft,
            getActiveSessionId: () => activeSessionId,
            getDraft,
            getRunningSessionIds: () => Array.from(runningSessionIds),
            getSearchQuery: () => query,
            getSidebarGroups,
            getState,
            handleExternalSync,
            importSessions,
            isLoading: () => loading,
            isOffline: () => offline,
            loadSessions,
            refreshTitle,
            renameSession,
            renderHistoryGroups,
            saveDraft,
            search,
            selectSession,
            setActiveSessionId,
            setSessionRunning,
            setShowArchived,
            subscribe,
            toggleArchive,
            togglePin,
            undoDelete,
            upsertLocalSession
        };
    }

    global.DKSTHistory = {
        GROUP_ORDER,
        createHistoryController,
        formatSessionAsMarkdown,
        groupSessionsByDate,
        normalizeSessionSummary
    };
})(window);
