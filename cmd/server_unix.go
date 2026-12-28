//go:build linux || darwin

package cmd

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"strconv"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/config"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

func runServer(ctx context.Context, cfg config.Config) error {
	log, closeLog, err := openLog(cfg.Log)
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
	listener, err := transport.Listen(addr, cert)
	if err != nil {
		return err
	}
	fmt.Printf("Listening on %s (UDP, BBR)\nServer key: %s\n", listener.Addr(), transport.Fingerprint(leaf))
	log.Info("Listening", "address", listener.Addr().String())
	server := session.NewServer(ctx, policy, cfg, log)
	err = transport.Serve(ctx, listener, cfg.Session.MaxConnections, log, server.Serve)
	if err != nil && ctx.Err() == nil {
		log.Error("Listener stopped", "error", err)
	}
	return err
}
