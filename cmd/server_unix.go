//go:build linux || darwin

package cmd

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"strconv"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

func runServer(ctx context.Context, cfg ServerConfig) error {
	policy, err := auth.NewPolicy()
	if err != nil {
		return err
	}
	cert, err := auth.LoadServerCertificate(cfg.Directory)
	if err != nil {
		return fmt.Errorf("load server certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(cfg.Listen, strconv.Itoa(cfg.Port))
	listener, err := transport.Listen(addr, cert)
	if err != nil {
		return err
	}
	fmt.Printf("Listening on %s (UDP, BBR)\nServer key: %s\n", listener.Addr(), transport.Fingerprint(leaf))
	return transport.Serve(ctx, listener, session.NewServer(ctx, policy).Serve)
}
