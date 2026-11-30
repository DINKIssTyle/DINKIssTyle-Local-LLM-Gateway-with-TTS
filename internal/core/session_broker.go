package core

import (
	"strings"
	"sync"
)

type sessionBrokerKey struct {
	UserID    string
	SessionID int64
}

type SessionBrokerEvent struct {
	UserID    string
	SessionID int64
	Kind      string
}

// SessionBroker provides in-process pub/sub notifications per (userID, sessionID)
// so SSE subscribers wake immediately on session updates or appended chat events
// instead of polling SQLite on a tight interval.
type SessionBroker struct {
	mu          sync.RWMutex
	subscribers map[sessionBrokerKey]map[chan SessionBrokerEvent]struct{}
}

func NewSessionBroker() *SessionBroker {
	return &SessionBroker{
		subscribers: make(map[sessionBrokerKey]map[chan SessionBrokerEvent]struct{}),
	}
}

func (b *SessionBroker) Subscribe(userID string, sessionID int64) (<-chan SessionBrokerEvent, func()) {
	ch := make(chan SessionBrokerEvent, 16)
	if b == nil {
		close(ch)
		return ch, func() {}
	}
	key := sessionBrokerKey{
		UserID:    strings.TrimSpace(userID),
		SessionID: sessionID,
	}
	b.mu.Lock()
	if b.subscribers[key] == nil {
		b.subscribers[key] = make(map[chan SessionBrokerEvent]struct{})
	}
	b.subscribers[key][ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if subs := b.subscribers[key]; subs != nil {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(b.subscribers, key)
				}
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (b *SessionBroker) Publish(userID string, sessionID int64, kind string) {
	if b == nil {
		return
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return
	}
	event := SessionBrokerEvent{
		UserID:    uid,
		SessionID: sessionID,
		Kind:      strings.TrimSpace(kind),
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	notify := func(key sessionBrokerKey) {
		for ch := range b.subscribers[key] {
			select {
			case ch <- event:
			default:
				// Channel already has pending wakeups; SSE loop reads latest DB state.
			}
		}
	}

	if sessionID > 0 {
		notify(sessionBrokerKey{UserID: uid, SessionID: sessionID})
	}
	// Also notify user-level wildcard subscribers (sessionID == 0).
	notify(sessionBrokerKey{UserID: uid, SessionID: 0})
}

var globalSessionBroker = NewSessionBroker()
