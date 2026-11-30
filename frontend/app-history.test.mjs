import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

function createMockLocalStorage() {
    const store = new Map();
    return {
        getItem: (key) => (store.has(key) ? store.get(key) : null),
        setItem: (key, val) => store.set(key, String(val)),
        removeItem: (key) => store.delete(key),
        clear: () => store.clear()
    };
}

function loadHistoryModules(extraGlobals = {}) {
    const timers = new Map();
    let nextTimerId = 1;
    const window = {
        Intl,
        localStorage: createMockLocalStorage(),
        setTimeout: (fn, delay) => {
            const id = nextTimerId++;
            timers.set(id, { fn, delay });
            return id;
        },
        clearTimeout: (id) => {
            timers.delete(id);
        },
        ...extraGlobals
    };
    const context = {
        window,
        Intl,
        URLSearchParams,
        AbortController,
        console,
        setTimeout: window.setTimeout,
        clearTimeout: window.clearTimeout
    };
    vm.runInNewContext(readFileSync(new URL('./app-history-cache.js', import.meta.url), 'utf8'), context);
    vm.runInNewContext(readFileSync(new URL('./app-history.js', import.meta.url), 'utf8'), context);
    return {
        window,
        DKSTHistory: window.DKSTHistory,
        DKSTHistoryCache: window.DKSTHistoryCache,
        flushTimers: async () => {
            const pending = Array.from(timers.entries());
            timers.clear();
            for (const [, entry] of pending) {
                await entry.fn();
            }
        }
    };
}

const jsonResponse = (data, status = 200) => ({
    ok: status >= 200 && status < 300,
    status,
    json: async () => data,
    text: async () => JSON.stringify(data)
});

test('groupSessionsByDate buckets pinned, today, yesterday, prev7, prev30, and older across timezones', () => {
    const { DKSTHistory } = loadHistoryModules();
    // 2026-11-28 00:30 KST === 2026-11-27 15:30 UTC
    const now = new Date('2026-11-27T15:30:00Z');
    const items = [
        { id: 1, title: 'Pinned old', pinned: true, last_message_at: '2026-01-01T00:00:00Z', pinned_at: '2026-11-20T00:00:00Z' },
        { id: 2, title: 'Today KST', last_message_at: '2026-11-27T15:05:00Z' }, // 00:05 KST on Nov 28
        { id: 3, title: 'Yesterday KST', last_message_at: '2026-11-27T14:55:00Z' }, // 23:55 KST on Nov 27
        { id: 4, title: 'Prev 7', last_message_at: '2026-11-22T10:00:00Z' },
        { id: 5, title: 'Prev 30', last_message_at: '2026-11-05T10:00:00Z' },
        { id: 6, title: 'Older', last_message_at: '2026-09-01T10:00:00Z' },
        { id: 7, title: 'Deleted', deleted_at: '2026-11-27T15:00:00Z', last_message_at: '2026-11-27T15:00:00Z' }
    ];

    const groups = DKSTHistory.groupSessionsByDate(items, { now, timeZone: 'Asia/Seoul' });
    assert.deepEqual(Array.from(groups, (g) => g.key), ['pinned', 'today', 'yesterday', 'prev7', 'prev30', 'older']);
    assert.deepEqual(Array.from(groups, (g) => g.items[0].id), [1, 2, 3, 4, 5, 6]);
});

test('rapid session switching ignores stale responses and aborts prior fetch', async () => {
    const { DKSTHistory } = loadHistoryModules();
    let releaseA;
    let abortedA = false;
    const selected = [];
    const user = { id: 'alice' };

    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => user,
            onSelectSession: (payload) => selected.push(payload),
            fetch: async (url, options) => {
                if (url.endsWith('/api/chat-sessions/1')) {
                    options?.signal?.addEventListener('abort', () => { abortedA = true; });
                    return new Promise((resolve) => {
                        releaseA = () => resolve(jsonResponse({
                            item: { id: 1, title: 'Thread A' },
                            snapshot: { turns: [{ turn_id: 'a1', user_content: 'from A' }] }
                        }));
                    });
                }
                if (url.endsWith('/api/chat-sessions/2')) {
                    return jsonResponse({
                        item: { id: 2, title: 'Thread B' },
                        snapshot: { turns: [{ turn_id: 'b1', user_content: 'from B' }] }
                    });
                }
                return jsonResponse({ items: [] });
            }
        }
    });

    const pA = controller.selectSession(1, { skipCache: true });
    const pB = controller.selectSession(2, { skipCache: true });
    await pB;
    releaseA();
    await pA;

    assert.equal(abortedA, true);
    assert.equal(controller.getActiveSessionId(), 2);
    assert.equal(selected.length, 1);
    assert.equal(selected[0].session.id, 2);
});

test('account switch invalidates late responses and clears prior user state', async () => {
    const { DKSTHistory } = loadHistoryModules();
    let currentUser = { id: 'alice' };
    let releaseList;

    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => currentUser,
            fetch: async () => new Promise((resolve) => {
                releaseList = () => resolve(jsonResponse({
                    items: [{ id: 99, title: 'Alice Secret', last_message_at: '2026-11-28T00:00:00Z' }]
                }));
            })
        }
    });

    const p = controller.loadSessions();
    currentUser = { id: 'bob' };
    controller.checkOwner();
    releaseList();
    await p;

    assert.equal(controller.getSidebarGroups().length, 0);
    assert.equal(controller.getActiveSessionId(), null);
});

test('soft-delete supports undo restore and rolls back on server failure', async () => {
    const { DKSTHistory } = loadHistoryModules();
    const user = { id: 'alice' };
    const broadcasts = [];
    const toasts = [];
    let failDelete = false;

    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => user,
            broadcastChatHistoryChange: (msg) => broadcasts.push(msg),
            showToast: (...args) => toasts.push(args),
            fetch: async (url, options) => {
                if (!options?.method || options.method === 'GET') {
                    return jsonResponse({
                        items: [
                            { id: 10, title: 'First', last_message_at: '2026-11-28T01:00:00Z' },
                            { id: 11, title: 'Second', last_message_at: '2026-11-28T00:00:00Z' }
                        ]
                    });
                }
                if (options.method === 'DELETE') {
                    if (failDelete) return jsonResponse({ error: 'boom' }, 500);
                    return jsonResponse({ status: 'ok' });
                }
                if (url.endsWith('/restore') && options.method === 'POST') {
                    return jsonResponse({ item: { id: 10, title: 'First', version: 2, last_message_at: '2026-11-28T01:00:00Z' } });
                }
                return jsonResponse({});
            }
        }
    });

    await controller.loadSessions();
    controller.setActiveSessionId(10);

    // 1) Failure rolls back optimistic removal
    failDelete = true;
    const failed = await controller.deleteSession(10);
    assert.equal(failed, false);
    assert.equal(controller.getState().sessions.length, 2);
    assert.equal(controller.getActiveSessionId(), 10);
    assert.equal(toasts.at(-1)[1], true);

    // 2) Success removes optimistically, does NOT auto-select another session, and allows Undo restore
    failDelete = false;
    const ok = await controller.deleteSession(10);
    assert.equal(ok, true);
    assert.equal(controller.getState().sessions.length, 1);
    assert.equal(controller.getActiveSessionId(), null);
    assert.equal(controller.getState().pendingUndo.session.id, 10);

    const restored = await controller.undoDelete(10);
    assert.equal(restored.id, 10);
    assert.equal(controller.getState().sessions.length, 2);
    assert.equal(controller.getActiveSessionId(), 10);
    assert.equal(broadcasts.at(-1).type, 'restored');
});

test('deleteSession stays in place: never auto-selects another session and keeps non-active deletion untouched', async () => {
    const { DKSTHistory } = loadHistoryModules();
    const user = { id: 'alice' };
    const selected = [];
    const deletedEvents = [];

    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => user,
            onSelectSession: (payload) => selected.push(payload),
            onSessionDeleted: (id, meta) => deletedEvents.push({ id, meta }),
            fetch: async (url, options) => {
                if (!options?.method || options.method === 'GET') {
                    return jsonResponse({
                        items: [
                            { id: 10, title: 'First', last_message_at: '2026-11-28T02:00:00Z' },
                            { id: 11, title: 'Second', last_message_at: '2026-11-28T01:00:00Z' },
                            { id: 12, title: 'Third', last_message_at: '2026-11-28T00:00:00Z' }
                        ]
                    });
                }
                if (options.method === 'DELETE') {
                    return jsonResponse({ status: 'ok' });
                }
                return jsonResponse({});
            }
        }
    });

    await controller.loadSessions();
    controller.setActiveSessionId(10);

    // Deleting a non-active session leaves activeSessionId untouched and does not trigger selection
    assert.equal(await controller.deleteSession(12), true);
    assert.equal(controller.getActiveSessionId(), 10);
    assert.equal(selected.length, 0);
    assert.equal(deletedEvents.at(-1).id, 12);
    assert.equal(deletedEvents.at(-1).meta.wasActive, false);
    assert.equal(deletedEvents.at(-1).meta.nextActiveSessionId, 10);

    // Deleting the active session clears activeSessionId to null instead of auto-selecting session 11
    assert.equal(await controller.deleteSession(10), true);
    assert.equal(controller.getActiveSessionId(), null);
    assert.equal(selected.length, 0);
    assert.equal(deletedEvents.at(-1).id, 10);
    assert.equal(deletedEvents.at(-1).meta.wasActive, true);
    assert.equal(deletedEvents.at(-1).meta.nextActiveSessionId, null);

    // Verify app.js onSessionDeleted does not auto-select or close the sidebar
    const appSource = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    const onDeletedMatch = appSource.match(/onSessionDeleted:\s*\([^)]*\)\s*=>\s*\{[\s\S]*?\n            \}/);
    assert.ok(onDeletedMatch, 'onSessionDeleted handler should exist in app.js');
    assert.doesNotMatch(onDeletedMatch[0], /selectSession\s*\(/);
    assert.doesNotMatch(onDeletedMatch[0], /closeMobileSidebar\s*\(/);
    assert.match(onDeletedMatch[0], /isNewChatDraftMode\s*=\s*true/);
    assert.match(onDeletedMatch[0], /renderEmptyWelcomeHero\s*\(\)/);
});

test('search debounces FTS5 query and renderHistoryGroups escapes HTML safely', async () => {
    const { DKSTHistory, flushTimers } = loadHistoryModules();
    const user = { id: 'alice' };
    const queries = [];

    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => user,
            now: () => new Date('2026-11-28T12:00:00Z'),
            fetch: async (url) => {
                const parsed = new URL(url, 'http://test');
                const q = parsed.searchParams.get('q');
                if (q) {
                    queries.push(q);
                    return jsonResponse({
                        items: [{
                            id: 5,
                            title: '<img src=x onerror=alert(1)> Plan',
                            snippet: '<script>evil()</script> match',
                            last_message_at: '2026-11-28T10:00:00Z'
                        }]
                    });
                }
                return jsonResponse({
                    items: [{ id: 5, title: 'Plan', last_message_at: '2026-11-28T10:00:00Z' }]
                });
            }
        }
    });

    await controller.loadSessions();
    controller.search('p');
    controller.search('plan');
    await flushTimers();

    assert.deepEqual(queries, ['plan']);
    const host = { innerHTML: '' };
    controller.renderHistoryGroups(host);
    assert.match(host.innerHTML, /&lt;img src=x onerror=alert\(1\)&gt; Plan/);
    assert.doesNotMatch(host.innerHTML, /<script>/);
    assert.match(host.innerHTML, /&lt;script&gt;evil\(\)&lt;\/script&gt; match/);
});

test('offline load falls back to cached sessions and LRU snapshot cache caps at maxSnapshots', async () => {
    const { DKSTHistory, DKSTHistoryCache } = loadHistoryModules();
    const cache = DKSTHistoryCache.createHistoryCache({ indexedDB: null, maxSnapshots: 2 });
    assert.equal(cache.isUsingFallback(), true);

    await cache.setSnapshot('alice', '1', { item: { id: 1 }, snapshot: { turns: [] } });
    await cache.setSnapshot('alice', '2', { item: { id: 2 }, snapshot: { turns: [] } });
    await cache.setSnapshot('alice', '3', { item: { id: 3 }, snapshot: { turns: [] } });
    assert.equal(await cache.getSnapshot('alice', '1'), null);
    assert.ok(await cache.getSnapshot('alice', '2'));
    assert.ok(await cache.getSnapshot('alice', '3'));

    let isOffline = false;
    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => ({ id: 'alice' }),
            cache,
            fetch: async () => {
                if (isOffline) throw new Error('network down');
                return jsonResponse({
                    items: [{ id: 2, title: 'Cached Chat', last_message_at: '2026-11-28T00:00:00Z' }]
                });
            }
        }
    });

    await controller.loadSessions();
    assert.equal(controller.isOffline(), false);

    isOffline = true;
    await controller.loadSessions();
    assert.equal(controller.isOffline(), true);
    assert.equal(controller.getState().sessions.length, 1);
    assert.equal(controller.getState().sessions[0].title, 'Cached Chat');
});

test('exportSession falls back to markdown/json from cache and importSessions posts validated JSON', async () => {
    const { DKSTHistory, DKSTHistoryCache } = loadHistoryModules();
    const cache = DKSTHistoryCache.createHistoryCache({ indexedDB: null });
    await cache.setSnapshot('alice', '42', {
        item: { id: 42, title: 'Demo Chat' },
        snapshot: { turns: [{ turn_id: 't1', user_content: 'Hi', assistant_content: 'Hello!' }] }
    });

    let importedBody = null;
    const controller = DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => ({ id: 'alice' }),
            cache,
            fetch: async (url, options) => {
                if (url.includes('/export')) return jsonResponse({}, 500);
                if (url.endsWith('/api/chat-sessions/import') && options?.method === 'POST') {
                    importedBody = JSON.parse(options.body);
                    return jsonResponse({ imported: 1 });
                }
                return jsonResponse({ items: [{ id: 42, title: 'Demo Chat', last_message_at: '2026-11-28T00:00:00Z' }] });
            }
        }
    });

    const md = await controller.exportSession(42, 'md');
    assert.equal(md.filename, 'chat-42.md');
    assert.match(md.content, /# Demo Chat/);
    assert.match(md.content, /## User\n\nHi/);
    assert.match(md.content, /## Assistant\n\nHello!/);

    const exportedJson = await controller.exportSession(42, 'json');
    assert.equal(exportedJson.filename, 'chat-42.json');
    const parsedExport = JSON.parse(exportedJson.content);
    assert.equal(parsedExport.export_version, 1);
    assert.equal(typeof parsedExport.exported_at, 'string');
    assert.equal(parsedExport.session.id, 42);
    assert.equal(parsedExport.turns.length, 1);
    assert.equal(parsedExport.turns[0].user_content, 'Hi');

    const imported = await controller.importSessions(exportedJson.content);
    assert.equal(imported.imported, 1);
    assert.equal(importedBody.turns[0].assistant_content, 'Hello!');
});

test('localOnly createNewChat enters draft mode and loadSessions clears stale running dot on idle sessions', async () => {
    const env = loadHistoryModules();
    let serverStatus = 'running';

    const controller = env.DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => ({ id: 'u1' }),
            fetch: async () => jsonResponse({
                items: [{ id: 10, title: 'Old Thread', status: serverStatus, last_message_at: '2026-11-28T00:00:00Z' }]
            })
        }
    });

    await controller.loadSessions();
    assert.deepEqual(Array.from(controller.getRunningSessionIds()), ['10']);

    // Server transitions session 10 to idle -> running dot must clear
    serverStatus = 'idle';
    await controller.loadSessions();
    assert.deepEqual(Array.from(controller.getRunningSessionIds()), []);

    // Select old thread, then enter New Chat draft mode
    controller.setActiveSessionId(10);
    assert.equal(controller.getActiveSessionId(), 10);

    await controller.createNewChat({ localOnly: true });
    assert.equal(controller.getActiveSessionId(), null);

    // Verify production app.js guards sync/SSE/snapshot while in New Chat draft mode
    const appSource = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    assert.match(appSource, /function isInNewChatDraftMode\(\)/);
    assert.match(appSource, /async function syncCurrentChatSessionFromServerInternal\(\)[\s\S]{0,160}if \(isInNewChatDraftMode\(\)\) return;/);
    assert.match(appSource, /function startChatSessionEventStream\(\)[\s\S]{0,160}isInNewChatDraftMode\(\)/);
    assert.match(appSource, /function applyCurrentChatSessionSnapshot\(session\)[\s\S]{0,120}if \(isInNewChatDraftMode\(\)\) return;/);
});

test('clearDraft(null) cancels pending debounced saveDraft and clears __new__ draft', async () => {
    const env = loadHistoryModules();
    const controller = env.DKSTHistory.createHistoryController({
        deps: {
            getCurrentUser: () => ({ id: 'u1' }),
            fetch: async () => jsonResponse({ items: [] })
        }
    });

    // Simulate typing in New Chat (debounced saveDraft) then sending (clearDraft)
    controller.saveDraft(null, 'Already sent prompt');
    await controller.clearDraft(null);

    // Flush any remaining timers — debounced saveDraft must have been cancelled
    for (const [, entry] of env.timers || []) {
        entry.fn?.();
    }
    const afterClear = await controller.getDraft(null);
    assert.equal(afterClear, '');

    // Verify app.js sendMessage clears persisted drafts on send
    const appSource = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
    assert.match(appSource, /messageInput\.value = '';[\s\S]{0,220}historyController\.clearDraft\?\.\(draftSessionId\)/);
});
