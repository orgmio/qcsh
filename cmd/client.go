package cmd

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/apernet/quic-go"
	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
	"golang.org/x/term"
)

func runClient(ctx context.Context, user, host string, port uint16, command []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	address := net.JoinHostPort(host, strconv.Itoa(int(port)))
	var prompt *bufio.Reader
	if term.IsTerminal(int(os.Stdin.Fd())) {
		prompt = bufio.NewReader(os.Stdin)
	}
	identity, err := auth.SelectIdentity(home, identityPath, passwordOnly)
	if err != nil {
		return err
	}
	connect := transport.DialIdentity
	if len(command) == 0 {
		connect = transport.DialInteractive
	}
	dial := func(ctx context.Context, trust func(string) error) (*quic.Conn, error) {
		return connect(ctx, address, trust, identity)
	}
	var pin string
	conn, err := dial(ctx, func(key string) error {
		pin = key
		return auth.VerifyHost(filepath.Join(home, ".qcsh", "known_hosts"), address, key, prompt)
	})
	if err != nil {
		return err
	}
	client := session.Client{Compress: compress, Predict: predict, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	client.Reconnect = func(ctx context.Context) (*quic.Conn, error) {
		return dial(ctx, func(key string) error {
			if key != pin {
				return fmt.Errorf("server fingerprint changed: %w", session.ErrResumeDenied)
			}
			return nil
		})
	}
	for attempt := 1; ; attempt++ {
		err = runLogin(ctx, conn, client, user, command, identity == nil)
		if err != session.ErrPasswordRejected {
			return err
		}
		if attempt >= 3 {
			return session.ExitStatus(126)
		}
		conn, err = client.Reconnect(ctx)
		if err != nil {
			return err
		}
	}
}

func runLogin(ctx context.Context, conn *quic.Conn, client session.Client, user string, command []string, byPassword bool) error {
	defer conn.CloseWithError(0, "")
	var password []byte
	var err error
	if byPassword {
		password, err = auth.ReadPassword()
		if err != nil {
			return err
		}
		defer clear(password)
	}
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return err
	}
	return client.RunContext(ctx, stream, user, command, password)
}

func serverAddress(host string) string {
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}
