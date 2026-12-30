// Package transport 负责 QUIC 连接，每个连接使用一条双向流。
package transport

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/apernet/quic-go"
	"github.com/orgmio/qcsh/internal/bbr"
)

// ServerShutdown 表示服务端主动停机，原会话无法恢复。
const ServerShutdown quic.ApplicationErrorCode = 2

func Listen(address string, getCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)) (*quic.Listener, error) {
	config := &tls.Config{
		ClientAuth: tls.RequestClientCert,

		GetCertificate: getCertificate,
		NextProtos:     []string{alpn},
	}
	var ticketKey [32]byte
	rand.Read(ticketKey[:])
	config.SetSessionTicketKeys([][32]byte{ticketKey})
	return quic.ListenAddr(address, config, &quic.Config{
		MaxIncomingStreams:    1,
		MaxIncomingUniStreams: -1,
		MaxIdleTimeout:        30 * time.Second,
	})
}

func Serve(ctx context.Context, listener *quic.Listener, limit int, log *slog.Logger, handle func(*quic.Stream, net.Addr, tls.ConnectionState) error) error {
	defer listener.Close()
	var active sync.Map
	slots := make(chan struct{}, limit)
	for {
		conn, err := listener.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				// 监听套接字关闭后就无法发送 QUIC 关闭通知。
				active.Range(func(key, _ any) bool {
					key.(*quic.Conn).CloseWithError(ServerShutdown, "server shutting down")
					return true
				})
				return ctx.Err()
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			log.Warn("Connection limit reached", "peer", conn.RemoteAddr())
			conn.CloseWithError(1, "connection limit reached")
			continue
		}
		conn.SetCongestionControl(bbr.NewSender(conn.InitialPacketSize()))
		active.Store(conn, struct{}{})
		go func() {
			defer active.Delete(conn)
			defer func() { <-slots }()
			peer := conn.RemoteAddr().String()
			log.Info("Connection accepted", "peer", peer)
			defer log.Info("Connection closed", "peer", peer)
			serveConn(ctx, conn, handle)
		}()
	}
}

func serveConn(ctx context.Context, conn *quic.Conn, handle func(*quic.Stream, net.Addr, tls.ConnectionState) error) {
	defer func() {
		if ctx.Err() != nil {
			conn.CloseWithError(ServerShutdown, "server shutting down")
		} else {
			conn.CloseWithError(0, "")
		}
	}()
	wait, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	stream, err := conn.AcceptStream(wait)
	if err != nil {
		return
	}
	if err := handle(stream, conn.RemoteAddr(), conn.ConnectionState().TLS); err != nil {
		conn.CloseWithError(1, "stream failed")
		return
	}
	// 立即关闭连接可能丢失还没送达的响应，等客户端读完后主动断开。
	stream.Close()
	select {
	case <-conn.Context().Done():
	case <-ctx.Done():
	case <-time.After(15 * time.Second):
	}
}
