// Package transport 负责 QUIC 连接，每个连接使用一条双向流。
package transport

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"net"
	"time"

	"github.com/apernet/quic-go"
	"github.com/orgmio/qcsh/internal/bbr"
)

const protocol = "qcsh/7"

func Listen(address string, cert tls.Certificate) (*quic.Listener, error) {
	config := &tls.Config{
		ClientAuth: tls.RequestClientCert,

		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{protocol},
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

func Serve(ctx context.Context, listener *quic.Listener, handle func(*quic.Stream, net.Addr, tls.ConnectionState) error) error {
	defer listener.Close()
	for {
		conn, err := listener.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		conn.SetCongestionControl(bbr.NewSender(conn.InitialPacketSize()))
		go serveConn(ctx, conn, handle)
	}
}

func serveConn(ctx context.Context, conn *quic.Conn, handle func(*quic.Stream, net.Addr, tls.ConnectionState) error) {
	defer conn.CloseWithError(0, "")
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
	}
}
