/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

(function attachDKSTHistoryCache(global) {
    const DB_NAME = 'dkst-history-cache-v1';
    const DB_VERSION = 1;
    const STORE_SESSIONS = 'sessions';
    const STORE_SNAPSHOTS = 'snapshots';
    const STORE_DRAFTS = 'drafts';
    const DEFAULT_MAX_SNAPSHOTS = 20;

    function createMemoryBackend(maxSnapshots) {
        const sessionsByUser = new Map();
        const snapshotsByKey = new Map();
        const draftsByKey = new Map();

        function snapshotKey(userId, sessionId) {
            return `${userId}:${String(sessionId)}`;
        }

        function draftKey(userId, sessionId) {
            return `${userId}:${sessionId ? String(sessionId) : '__new__'}`;
        }

        function enforceSnapshotLRU(userId) {
            const entries = [];
            for (const [key, value] of snapshotsByKey.entries()) {
                if (value.userId === userId) {
                    entries.push({ key, accessedAt: Number(value.accessedAt || 0) });
                }
            }
            if (entries.length <= maxSnapshots) return;
            entries.sort((a, b) => a.accessedAt - b.accessedAt);
            const excess = entries.length - maxSnapshots;
            for (let i = 0; i < excess; i += 1) {
                snapshotsByKey.delete(entries[i].key);
            }
        }

        return {
            async getSessions(userId) {
                const entry = sessionsByUser.get(userId);
                return entry ? entry.items.map((item) => ({ ...item })) : null;
            },
            async setSessions(userId, items) {
                sessionsByUser.set(userId, {
                    userId,
                    items: Array.isArray(items) ? items.map((item) => ({ ...item })) : [],
                    updatedAt: Date.now()
                });
            },
            async getSnapshot(userId, sessionId) {
                const key = snapshotKey(userId, sessionId);
                const entry = snapshotsByKey.get(key);
                if (!entry) return null;
                entry.accessedAt = Date.now();
                return {
                    item: entry.item ? { ...entry.item } : null,
                    snapshot: entry.snapshot || null,
                    accessedAt: entry.accessedAt
                };
            },
            async setSnapshot(userId, sessionId, payload) {
                const key = snapshotKey(userId, sessionId);
                snapshotsByKey.set(key, {
                    key,
                    userId,
                    sessionId: String(sessionId),
                    item: payload?.item ? { ...payload.item } : null,
                    snapshot: payload?.snapshot || null,
                    accessedAt: Date.now()
                });
                enforceSnapshotLRU(userId);
            },
            async deleteSnapshot(userId, sessionId) {
                snapshotsByKey.delete(snapshotKey(userId, sessionId));
            },
            async getDraft(userId, sessionId) {
                const entry = draftsByKey.get(draftKey(userId, sessionId));
                return entry ? String(entry.text || '') : '';
            },
            async setDraft(userId, sessionId, text) {
                const key = draftKey(userId, sessionId);
                const normalized = String(text ?? '');
                if (!normalized) {
                    draftsByKey.delete(key);
                    return;
                }
                draftsByKey.set(key, {
                    key,
                    userId,
                    sessionId: sessionId ? String(sessionId) : '__new__',
                    text: normalized,
                    updatedAt: Date.now()
                });
            },
            async clearDraft(userId, sessionId) {
                draftsByKey.delete(draftKey(userId, sessionId));
            },
            async clearUser(userId) {
                sessionsByUser.delete(userId);
                for (const [key, value] of snapshotsByKey.entries()) {
                    if (value.userId === userId) snapshotsByKey.delete(key);
                }
                for (const [key, value] of draftsByKey.entries()) {
                    if (value.userId === userId) draftsByKey.delete(key);
                }
            }
        };
    }

    function createHistoryCache(options = {}) {
        const maxSnapshots = Math.max(1, Number(options.maxSnapshots || DEFAULT_MAX_SNAPSHOTS));
        const idbFactory = options.indexedDB !== undefined ? options.indexedDB : global.indexedDB;
        const memory = createMemoryBackend(maxSnapshots);

        let dbPromise = null;
        let usingFallback = !idbFactory || typeof idbFactory.open !== 'function';

        function snapshotKey(userId, sessionId) {
            return `${userId}:${String(sessionId)}`;
        }

        function draftKey(userId, sessionId) {
            return `${userId}:${sessionId ? String(sessionId) : '__new__'}`;
        }

        function openDB() {
            if (usingFallback) return Promise.resolve(null);
            if (dbPromise) return dbPromise;

            dbPromise = new Promise((resolve) => {
                try {
                    const request = idbFactory.open(DB_NAME, DB_VERSION);
                    request.onupgradeneeded = (event) => {
                        const db = event.target.result;
                        if (!db.objectStoreNames.contains(STORE_SESSIONS)) {
                            db.createObjectStore(STORE_SESSIONS, { keyPath: 'userId' });
                        }
                        if (!db.objectStoreNames.contains(STORE_SNAPSHOTS)) {
                            const store = db.createObjectStore(STORE_SNAPSHOTS, { keyPath: 'key' });
                            if (typeof store.createIndex === 'function') {
                                store.createIndex('userId', 'userId', { unique: false });
                            }
                        }
                        if (!db.objectStoreNames.contains(STORE_DRAFTS)) {
                            const store = db.createObjectStore(STORE_DRAFTS, { keyPath: 'key' });
                            if (typeof store.createIndex === 'function') {
                                store.createIndex('userId', 'userId', { unique: false });
                            }
                        }
                    };
                    request.onsuccess = () => {
                        resolve(request.result);
                    };
                    request.onerror = () => {
                        usingFallback = true;
                        resolve(null);
                    };
                    request.onblocked = () => {
                        usingFallback = true;
                        resolve(null);
                    };
                } catch (_) {
                    usingFallback = true;
                    resolve(null);
                }
            });

            return dbPromise;
        }

        function runRequest(request) {
            return new Promise((resolve, reject) => {
                request.onsuccess = () => resolve(request.result);
                request.onerror = () => reject(request.error || new Error('IndexedDB request failed'));
            });
        }

        async function withStore(storeName, mode, executor) {
            const db = await openDB();
            if (!db) return { fallback: true };
            try {
                const tx = db.transaction(storeName, mode);
                const store = tx.objectStore(storeName);
                const result = await executor(store, tx);
                return { fallback: false, result };
            } catch (_) {
                usingFallback = true;
                return { fallback: true };
            }
        }

        async function enforceIDBSnapshotLRU(userId) {
            await withStore(STORE_SNAPSHOTS, 'readwrite', async (store) => {
                const all = typeof store.getAll === 'function' ? await runRequest(store.getAll()) : [];
                const userEntries = (Array.isArray(all) ? all : [])
                    .filter((entry) => entry && entry.userId === userId)
                    .sort((a, b) => Number(a.accessedAt || 0) - Number(b.accessedAt || 0));
                if (userEntries.length <= maxSnapshots) return;
                const excess = userEntries.length - maxSnapshots;
                for (let i = 0; i < excess; i += 1) {
                    await runRequest(store.delete(userEntries[i].key));
                }
            });
        }

        function normalizeUserId(userId) {
            return String(userId || '').trim();
        }

        async function getSessions(userId) {
            const uid = normalizeUserId(userId);
            if (!uid) return null;
            const res = await withStore(STORE_SESSIONS, 'readonly', async (store) => {
                const record = await runRequest(store.get(uid));
                return record && Array.isArray(record.items) ? record.items : null;
            });
            if (res.fallback) return memory.getSessions(uid);
            return res.result;
        }

        async function setSessions(userId, items) {
            const uid = normalizeUserId(userId);
            if (!uid) return;
            const list = Array.isArray(items) ? items : [];
            await memory.setSessions(uid, list);
            await withStore(STORE_SESSIONS, 'readwrite', async (store) => {
                await runRequest(store.put({
                    userId: uid,
                    items: list,
                    updatedAt: Date.now()
                }));
            });
        }

        async function getSnapshot(userId, sessionId) {
            const uid = normalizeUserId(userId);
            const sid = String(sessionId ?? '').trim();
            if (!uid || !sid) return null;
            const key = snapshotKey(uid, sid);
            const res = await withStore(STORE_SNAPSHOTS, 'readwrite', async (store) => {
                const record = await runRequest(store.get(key));
                if (!record) return null;
                record.accessedAt = Date.now();
                await runRequest(store.put(record));
                return {
                    item: record.item || null,
                    snapshot: record.snapshot || null,
                    accessedAt: record.accessedAt
                };
            });
            if (res.fallback) return memory.getSnapshot(uid, sid);
            return res.result;
        }

        async function setSnapshot(userId, sessionId, payload) {
            const uid = normalizeUserId(userId);
            const sid = String(sessionId ?? '').trim();
            if (!uid || !sid) return;
            await memory.setSnapshot(uid, sid, payload);
            const key = snapshotKey(uid, sid);
            const res = await withStore(STORE_SNAPSHOTS, 'readwrite', async (store) => {
                await runRequest(store.put({
                    key,
                    userId: uid,
                    sessionId: sid,
                    item: payload?.item || null,
                    snapshot: payload?.snapshot || null,
                    accessedAt: Date.now()
                }));
            });
            if (!res.fallback) {
                await enforceIDBSnapshotLRU(uid);
            }
        }

        async function deleteSnapshot(userId, sessionId) {
            const uid = normalizeUserId(userId);
            const sid = String(sessionId ?? '').trim();
            if (!uid || !sid) return;
            await memory.deleteSnapshot(uid, sid);
            await withStore(STORE_SNAPSHOTS, 'readwrite', async (store) => {
                await runRequest(store.delete(snapshotKey(uid, sid)));
            });
        }

        async function getDraft(userId, sessionId) {
            const uid = normalizeUserId(userId);
            if (!uid) return '';
            const key = draftKey(uid, sessionId);
            const res = await withStore(STORE_DRAFTS, 'readonly', async (store) => {
                const record = await runRequest(store.get(key));
                return record ? String(record.text || '') : '';
            });
            if (res.fallback) return memory.getDraft(uid, sessionId);
            return res.result || '';
        }

        async function setDraft(userId, sessionId, text) {
            const uid = normalizeUserId(userId);
            if (!uid) return;
            const normalized = String(text ?? '');
            await memory.setDraft(uid, sessionId, normalized);
            const key = draftKey(uid, sessionId);
            await withStore(STORE_DRAFTS, 'readwrite', async (store) => {
                if (!normalized) {
                    await runRequest(store.delete(key));
                    return;
                }
                await runRequest(store.put({
                    key,
                    userId: uid,
                    sessionId: sessionId ? String(sessionId) : '__new__',
                    text: normalized,
                    updatedAt: Date.now()
                }));
            });
        }

        async function clearDraft(userId, sessionId) {
            return setDraft(userId, sessionId, '');
        }

        async function clearUser(userId) {
            const uid = normalizeUserId(userId);
            if (!uid) return;
            await memory.clearUser(uid);
            await withStore(STORE_SESSIONS, 'readwrite', async (store) => {
                await runRequest(store.delete(uid));
            });
            for (const storeName of [STORE_SNAPSHOTS, STORE_DRAFTS]) {
                await withStore(storeName, 'readwrite', async (store) => {
                    const all = typeof store.getAll === 'function' ? await runRequest(store.getAll()) : [];
                    for (const entry of Array.isArray(all) ? all : []) {
                        if (entry && entry.userId === uid) {
                            await runRequest(store.delete(entry.key));
                        }
                    }
                });
            }
        }

        return {
            clearDraft,
            clearUser,
            deleteSnapshot,
            getDraft,
            getSessions,
            getSnapshot,
            isUsingFallback: () => usingFallback,
            setDraft,
            setSessions,
            setSnapshot
        };
    }

    global.DKSTHistoryCache = {
        DB_NAME,
        DB_VERSION,
        createHistoryCache
    };
})(window);
