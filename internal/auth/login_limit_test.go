package auth

import (
	"testing"
	"time"
)

func TestLoginGuard(t *testing.T) {
	g := loginGuard{limit: 2}
	now := time.Now()
	for range 2 {
		if !g.begin("a", now) || g.begin("a", now) {
			t.Fatal("incorrect concurrency limit")
		}
		g.finish("a", false, now)
	}
	if g.begin("a", now) || !g.begin("b", now) || !g.begin("a", now.Add(time.Minute)) {
		t.Fatal("incorrect cooldown")
	}
}
