import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

function createSessionHarness({ user = { id: 'alice' }, withBroadcastChannel = true } = {}) {
    const channelsByName = new Map();
    const storageListeners = [];
    const storage = new Map();
    const fetchCalls = [];
    const eventSources = [];

    class MockBroadcastChannel {
        constructor(name) {
            this.name = name;
            this.onmessage = null;
            this.listeners = [];
            if (!channelsByName.has(name)) channelsByName.set(name, new Set());
            channelsByName.get(name).add(this);
        }
        addEventListener(type, fn) {
            if (type === 'message') this.listeners.push(fn);
        }
        postMessage(data) {
            for (const peer of channelsByName.get(this.name) || []) {
                if (peer === this) continue;
                peer.onmessage?.({ data });
                for (const fn of peer.listeners) fn({ data });
            }
        }
    }

    class MockEventSource {
        constructor(url, options) {
            this.url = url;
            this.options = options;
            this.listeners = {};
            this.closed = false;
            eventSources.push(this);
        }
        addEventListener(type, fn) {
            this.listeners[type] = fn;
        }
        close() {
            this.closed = true;
        }
    }

    const window = {
        BroadcastChannel: withBroadcastChannel ? MockBroadcastChannel : undefined,
        EventSource: MockEventSource,
        localStorage: {
            getItem: (k) => storage.get(k) ?? null,
            setItem: (k, v) => storage.set(k, String(v)),
            removeItem: (k) => storage.delete(k)
        },
        addEventListener: (type, fn) => {
            if (type === 'storage') storageListeners.push(fn);
        },
        fetch: async (url, options) => {
            fetchCalls.push({ url, options });
            return {
                ok: true,
                json: async () => ({ has_session: true, item: { id: 7 }, session: { id: 7 }, items: [], total_count: 0 })
            };
        }
    };

    vm.runInNewContext(readFileSync(new URL('./app-session.js', import.meta.url), 'utf8'), {
        window,
        URLSearchParams,
        console
    });

    return {
        window,
        DKSTSession: window.DKSTSession,
        channelsByName,
        storageListeners,
        storage,
        fetchCalls,
        eventSources,
        triggerStorage: (key, newValue) => {
            for (const fn of storageListeners) fn({ key, newValue });
        },
        user
    };
}

test('dkst-chat-history-sync propagates across tabs and enforces userId isolation', () => {
    const harness = createSessionHarness({ withBroadcastChannel: true });
    const receivedAlice = [];
    const receivedBob = [];

    const tabA = harness.DKSTSession.createSessionController({
        deps: {
            getCurrentUser: () => ({ id: 'alice' }),
            onChatHistoryExternalSync: (payload) => receivedAlice.push(payload)
        }
    });
    const tabB = harness.DKSTSession.createSessionController({
        deps: {
            getCurrentUser: () => ({ id: 'alice' }),
            onChatHistoryExternalSync: (payload) => receivedAlice.push(payload)
        }
    });
    const tabBob = harness.DKSTSession.createSessionController({
        deps: {
            getCurrentUser: () => ({ id: 'bob' }),
            onChatHistoryExternalSync: (payload) => receivedBob.push(payload)
        }
    });

    tabA.setupSyncListeners();
    tabB.setupSyncListeners();
    tabBob.setupSyncListeners();

    tabA.broadcastChatHistoryChange({ type: 'updated', sessionId: 42, version: 3 });

    // Only peer tabB for alice receives it; tabA (same sourceId) and tabBob (different userId) do not.
    assert.equal(receivedAlice.length, 1);
    assert.equal(receivedAlice[0].sessionId, 42);
    assert.equal(receivedAlice[0].version, 3);
    assert.equal(receivedBob.length, 0);
});

test('storage event fallback delivers dkst-chat-history-sync and isolates by userId', () => {
    const harness = createSessionHarness({ withBroadcastChannel: false });
    const received = [];

    const tab = harness.DKSTSession.createSessionController({
        deps: {
            getCurrentUser: () => ({ id: 'alice' }),
            onChatHistoryExternalSync: (payload) => received.push(payload)
        }
    });
    tab.setupSyncListeners();

    harness.triggerStorage('dkst-chat-history-sync', JSON.stringify({
        channel: 'dkst-chat-history-sync',
        type: 'deleted',
        sessionId: 12,
        userId: 'bob',
        sourceId: 'other-tab'
    }));
    assert.equal(received.length, 0);

    harness.triggerStorage('dkst-chat-history-sync', JSON.stringify({
        channel: 'dkst-chat-history-sync',
        type: 'deleted',
        sessionId: 12,
        userId: 'alice',
        sourceId: 'other-tab'
    }));
    assert.equal(received.length, 1);
    assert.equal(received[0].type, 'deleted');
    assert.equal(received[0].sessionId, 12);
});

test('fetchCurrentChatSession, fetchCurrentChatSessionEvents, and EventSource parameterize session_id and after_seq cleanly', async () => {
    const harness = createSessionHarness();
    const controller = harness.DKSTSession.createSessionController({
        deps: {
            buildSessionFetchOptions: () => ({ credentials: 'include' }),
            getCurrentUser: () => ({ id: 'alice' })
        }
    });

    await controller.fetchCurrentChatSession();
    await controller.fetchCurrentChatSession(99);
    await controller.fetchCurrentChatSessionEvents(0, 200);
    await controller.fetchCurrentChatSessionEvents(15, 100, 99);

    assert.equal(harness.fetchCalls[0].url, '/api/chat-session/current');
    assert.equal(harness.fetchCalls[1].url, '/api/chat-session/current?session_id=99');
    assert.equal(harness.fetchCalls[2].url, '/api/chat-session/events?after_seq=0&limit=200');
    assert.equal(harness.fetchCalls[3].url, '/api/chat-session/events?after_seq=15&limit=100&session_id=99');

    controller.openCurrentChatSessionEventStream({});
    controller.openCurrentChatSessionEventStream({ afterSeq: 25, sessionId: 99 });

    assert.equal(harness.eventSources[0].url, '/api/chat-session/events/stream');
    assert.equal(harness.eventSources[1].url, '/api/chat-session/events/stream?session_id=99&after_seq=25');
});
