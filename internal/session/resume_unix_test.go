//go:build linux || darwin

package session

import (
	"context"
	"testing"
	"time"
)

func TestDetachedTerminalExpires(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	id := token{1}
	term := &terminal{cancel: cancel}
	reg := registry{entries: map[token]*terminal{id: term}, grace: time.Millisecond}
	reg.detach(id, term)
	select {
	case <-ctx.Done():
		reg.mu.Lock()
		defer reg.mu.Unlock()
		if reg.entries[id] != nil {
			t.Fatal("expired terminal retained")
		}
	case <-time.After(time.Second):
		t.Fatal("detached terminal still running")
	}
}

func TestUserQuota(t *testing.T) {
	q := quota{limit: 1, users: make(map[string]int)}
	if !q.acquire("1") || q.acquire("1") || !q.acquire("2") {
		t.Fatal("incorrect user limit")
	}
	q.release("1")
	if !q.acquire("1") {
		t.Fatal("quota not released")
	}
}
