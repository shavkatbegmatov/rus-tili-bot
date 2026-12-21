package bot

import (
	"sync"
	"time"
)

// ttlMap is a small concurrency-safe map for short-lived per-user state. Entries expire after
// ttl and the map never holds more than max entries, so state is not kept forever for every
// user who ever touched a feature.
type ttlMap[K comparable, V any] struct {
	mu    sync.Mutex
	ttl   time.Duration
	max   int
	items map[K]ttlEntry[V]
	now   func() time.Time
}

type ttlEntry[V any] struct {
	value   V
	expires time.Time
}

func newTTLMap[K comparable, V any](ttl time.Duration, max int) *ttlMap[K, V] {
	if max < 1 {
		max = 1
	}
	return &ttlMap[K, V]{ttl: ttl, max: max, items: make(map[K]ttlEntry[V]), now: time.Now}
}

// Get returns the value for k if it is present and not expired.
func (m *ttlMap[K, V]) Get(k K) (V, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[k]
	if !ok || !m.now().Before(e.expires) {
		delete(m.items, k)
		var zero V
		return zero, false
	}
	return e.value, true
}

// Set stores v for k for the next ttl. When the map is full it first drops expired entries
// and then, if still full, the entry closest to expiry.
func (m *ttlMap[K, V]) Set(k K, v V) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if _, exists := m.items[k]; !exists && len(m.items) >= m.max {
		m.evictLocked(now)
	}
	m.items[k] = ttlEntry[V]{value: v, expires: now.Add(m.ttl)}
}

// Delete removes k from the map if present.
func (m *ttlMap[K, V]) Delete(k K) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, k)
}

// Len reports the number of stored entries, expired ones included.
func (m *ttlMap[K, V]) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items)
}

func (m *ttlMap[K, V]) evictLocked(now time.Time) {
	var oldestKey K
	var oldest time.Time
	found := false
	for k, e := range m.items {
		if !now.Before(e.expires) {
			delete(m.items, k)
			continue
		}
		if !found || e.expires.Before(oldest) {
			oldestKey, oldest, found = k, e.expires, true
		}
	}
	if len(m.items) >= m.max && found {
		delete(m.items, oldestKey)
	}
}
