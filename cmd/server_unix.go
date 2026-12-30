//go:build linux || darwin

package cmd

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/config"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

func runServer(ctx context.Context, cfg config.Config) error {
	log, closeLog, err := openLog(cfg.Log, os.Stderr)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer closeLog()
	policy, err := auth.NewPolicy(cfg.Auth)
	if err != nil {
		return err
	}
	cert, err := auth.LoadServerCertificate(cfg.Server.WorkDir)
	if err != nil {
		return fmt.Errorf("load server certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(cfg.Server.Listen, strconv.Itoa(cfg.Server.Port))
	listener, err := transport.Listen(addr, auth.ServerCertificateGetter(cfg.Server.WorkDir, cert))
	if err != nil {
		return err
	}
	log.Info("Listening", "address", listener.Addr().String(), "transport", "UDP", "congestion", "BBR", "server_key", transport.Fingerprint(leaf))
	// 先通知客户端，再清理终端，避免终端退出抢先关闭连接。
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	sessions, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	server := session.NewServer(sessions, policy, cfg, log)
	err = transport.Serve(ctx, listener, cfg.Session.MaxConnections, log, server.Serve)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		log.Error("Listener stopped", "error", err)
	}
	return err
}
