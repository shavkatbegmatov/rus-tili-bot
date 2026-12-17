package bot

import (
	"testing"
	"time"
)

func TestTTLMapExpiresEntries(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	m := newTTLMap[int64, string](time.Hour, 10)
	m.now = func() time.Time { return now }

	m.Set(1, "привет")
	if v, ok := m.Get(1); !ok || v != "привет" {
		t.Fatalf("fresh entry: got %q, %v", v, ok)
	}
	now = now.Add(time.Hour)
	if _, ok := m.Get(1); ok {
		t.Fatal("entry must expire after ttl")
	}
	if m.Len() != 0 {
		t.Fatalf("expired entry must be dropped on read, len=%d", m.Len())
	}
}

func TestTTLMapStaysBounded(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	m := newTTLMap[int64, int](time.Hour, 3)
	m.now = func() time.Time { return now }

	for id := int64(1); id <= 3; id++ {
		m.Set(id, int(id))
		now = now.Add(time.Minute)
	}
	m.Set(2, 22) // updating an existing key never evicts
	if m.Len() != 3 {
		t.Fatalf("len=%d, want 3", m.Len())
	}

	m.Set(4, 4) // full: the entry closest to expiry (1) goes
	if m.Len() != 3 {
		t.Fatalf("len=%d, want 3", m.Len())
	}
	if _, ok := m.Get(1); ok {
		t.Fatal("oldest entry should have been evicted")
	}
	for id, want := range map[int64]int{2: 22, 3: 3, 4: 4} {
		if v, ok := m.Get(id); !ok || v != want {
			t.Fatalf("key %d: got %d, %v", id, v, ok)
		}
	}

	// Once everything has expired, a new entry clears them all out.
	now = now.Add(2 * time.Hour)
	m.Set(5, 5)
	if m.Len() != 1 {
		t.Fatalf("expired entries should be swept when full, len=%d", m.Len())
	}
}
