//go:build linux || darwin

package session

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/apernet/quic-go"

	"github.com/orgmio/qcsh/internal/auth"
)

// Server 使用同一份认证策略处理多个连接。
type Server struct {
	Policy   *auth.Policy
	sessions registry
}

func NewServer(ctx context.Context, policy *auth.Policy) *Server {
	return &Server{Policy: policy, sessions: registry{ctx: ctx, entries: make(map[token]*terminal), grace: gracePeriod}}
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
		a, err = s.Policy.Authenticate(r.User, host, byKey, password, state)
		clear(password)
	}
	if err != nil || a.User == nil {
		if err := f.send(stderr, []byte("Authentication failed\n")); err != nil {
			return err
		}
		return f.send(exit, []byte{126})
	}
	if r.Brotli {
		if err := f.send(brotliReady, nil); err != nil {
			return err
		}
		f.brotli = true
	}
	if len(r.Command) == 0 {
		return s.interactive(a, stream, r, state)
	}
	code, err := runSession(a, stream, f, r)
	if err != nil {
		if e := f.send(stderr, []byte(err.Error()+"\n")); e != nil {
			return e
		}
		code = 125
	}
	return f.send(exit, []byte{code})
}
