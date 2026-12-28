//go:build linux || darwin

package session

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/apernet/quic-go"
	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/config"
)

// Server 使用同一份认证策略处理多个连接。
type Server struct {
	Policy      *auth.Policy
	sessions    registry
	quota       quota
	log         *slog.Logger
	compression bool
}

func NewServer(ctx context.Context, policy *auth.Policy, cfg config.Config, log *slog.Logger) *Server {
	return &Server{
		Policy: policy, log: log, compression: cfg.Transport.Compression,
		quota: quota{users: make(map[string]int), limit: cfg.Session.MaxSessions},
		sessions: registry{
			ctx: ctx, entries: make(map[token]*terminal),
			grace:  time.Duration(cfg.Session.Grace),
			idle:   time.Duration(cfg.Session.Idle),
			buffer: int(cfg.Session.Buffer),
		},
	}
}

func (s *Server) Serve(stream *quic.Stream, peer net.Addr, state tls.ConnectionState) error {
	stream.SetReadDeadline(time.Now().Add(15 * time.Second))
	kind, password, err := receive(stream)
	if err != nil {
		return err
	}
	defer clear(password)
	if kind == resume {
		return s.resume(stream, peer, state, password)
	}
	if kind != keyFrame && kind != passwordFrame {
		return errors.New("invalid authentication frame")
	}
	byKey := kind == keyFrame
	kind, data, err := receive(stream)
	if err != nil {
		return err
	}
	stream.SetReadDeadline(time.Time{})
	f := &frames{out: stream}
	var r request
	var a auth.Account
	if kind == start && json.Unmarshal(data, &r) == nil {
		host, _, _ := net.SplitHostPort(peer.String())
		a, err = s.Policy.Authenticate(r.User, host, byKey, password, state, len(r.Command) == 0)
		clear(password)
	}
	if err != nil || a.User == nil {
		s.log.Warn("Authentication failed", "peer", peer, "user", r.User)
		if err := f.send(stderr, []byte("Authentication failed\n")); err != nil {
			return err
		}
		return f.send(exit, []byte{126})
	}
	login := a.Login
	defer func() {
		if login != nil {
			login.Close()
		}
	}()
	if !s.quota.acquire(a.Uid) {
		s.log.Warn("Session limit reached", "user", a.Username)
		if err := f.send(stderr, []byte("Session limit reached\n")); err != nil {
			return err
		}
		return f.send(exit, []byte{125})
	}
	log := s.log.With("user", a.Username, "peer", peer)
	log.Info("Session opened", "public_key", byKey)
	release := func() { s.quota.release(a.Uid); log.Info("Session closed") }
	r.Brotli = r.Brotli && s.compression
	if r.Brotli {
		if err := f.send(brotliReady, nil); err != nil {
			release()
			return err
		}
		f.brotli = true
	}
	if len(r.Command) == 0 {
		login = nil
		return s.interactive(a, stream, r, state, release)
	}
	defer release()
	code, err := runSession(a, stream, f, r, s.sessions.idle)
	if err != nil {
		log.Error("Command failed", "error", err)
		if e := f.send(stderr, []byte(err.Error()+"\n")); e != nil {
			return e
		}
		code = 125
	}
	return f.send(exit, []byte{code})
}
