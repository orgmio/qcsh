//go:build linux || darwin

package session

import (
	"sync"
	"time"
)

// 断线保留的终端仍占用名额，恢复时沿用原名额。
type quota struct {
	mu    sync.Mutex
	users map[string]int
	limit int
}

func (q *quota) acquire(uid string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.users[uid] >= q.limit {
		return false
	}
	q.users[uid]++
	return true
}

func (q *quota) release(uid string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.users[uid]--
	if q.users[uid] == 0 {
		delete(q.users, uid)
	}
}

// 只统计会话输入输出，QUIC 保活包不算活动。
type idleTimer struct {
	mu      sync.Mutex
	timer   *time.Timer
	timeout time.Duration
}

func watchIdle(timeout time.Duration, expire func()) *idleTimer {
	i := &idleTimer{timeout: timeout}
	i.timer = time.AfterFunc(timeout, expire)
	return i
}

func (i *idleTimer) touch() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.timer != nil && i.timer.Stop() {
		i.timer.Reset(i.timeout)
	}
}

func (i *idleTimer) stop() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.timer.Stop()
	i.timer = nil
}
