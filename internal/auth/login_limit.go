package auth

import (
	"sync"
	"time"
)

// 每个来源同时只验证一次，连续失败后短暂限制重试；限制并发 PAM 调用。
type loginGuard struct {
	mu     sync.Mutex
	hosts  map[string]attempt
	active int
	limit  int
}
type attempt struct {
	busy     bool
	failures int
	until    time.Time
}

func (g *loginGuard) begin(host string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if host == "" || g.active >= 8 {
		return false
	}
	if g.hosts == nil {
		g.hosts = make(map[string]attempt)
	}
	if len(g.hosts) >= 4096 {
		for h, a := range g.hosts {
			if !a.busy && !now.Before(a.until) {
				delete(g.hosts, h)
			}
		}
		if len(g.hosts) >= 4096 {
			return false
		}
	}
	a := g.hosts[host]
	if a.busy {
		return false
	}
	if !now.Before(a.until) {
		a = attempt{}
	}
	if a.failures >= g.limit {
		return false
	}
	a.busy = true
	g.hosts[host] = a
	g.active++
	return true
}

func (g *loginGuard) finish(host string, success bool, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active--
	if success {
		delete(g.hosts, host)
		return
	}
	a := g.hosts[host]
	a.busy = false
	a.failures++
	a.until = now.Add(time.Minute)
	g.hosts[host] = a
}
