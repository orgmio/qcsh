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
