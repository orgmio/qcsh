package session

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/apernet/quic-go"
	"github.com/orgmio/qcsh/internal/transport"
)

func serverShutdown(err error) bool {
	var app *quic.ApplicationError
	return errors.As(err, &app) && app.Remote && app.ErrorCode == transport.ServerShutdown
}

func (c Client) restore(parent context.Context, secret []byte, offset uint64, status *reconnectStatus) (*quic.Conn, *quic.Stream, uint64, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	payload := binary.BigEndian.AppendUint64(secret, offset)
	defer clear(payload[len(secret):])
	var lastError string
	delay := 250 * time.Millisecond
	for {
		// 换网期间旧路径可能一直丢包，限制单次拨号耗时以便重新选路。
		attempt, stop := context.WithTimeout(ctx, 3*time.Second)
		conn, err := c.Reconnect(attempt)
		stop()
		if err == nil {
			stream, start, e := requestResume(ctx, conn, payload, offset)
			if e == nil {
				if start > offset {
					status.lost = true
				}
				return conn, stream, start, nil
			}
			conn.CloseWithError(0, "")
			err = e
		}
		if serverShutdown(err) || errors.Is(err, ErrResumeDenied) {
			return nil, nil, 0, err
		}
		if ctx.Err() == nil && err.Error() != lastError {
			lastError = err.Error()
			status.show("Reconnect failed: " + lastError + ". Retrying...")
		}
		select {
		case <-ctx.Done():
			return nil, nil, 0, fmt.Errorf("cannot resume session: %w", err)
		case <-time.After(delay):
			delay = min(time.Second, delay*2)
		}
	}
}

var ErrResumeDenied = errors.New("session expired or denied")

func requestResume(ctx context.Context, conn *quic.Conn, payload []byte, offset uint64) (*quic.Stream, uint64, error) {
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, 0, err
	}
	// 取消重连时立即唤醒正在等待恢复响应的读写。
	stop := context.AfterFunc(ctx, func() {
		stream.CancelRead(0)
		stream.CancelWrite(0)
	})
	defer stop()
	deadline, _ := ctx.Deadline()
	if d := time.Now().Add(5 * time.Second); d.Before(deadline) {
		deadline = d
	}
	stream.SetDeadline(deadline)
	f := frames{out: stream}
	if err = f.send(resume, payload); err != nil {
		return nil, 0, err
	}
	kind, data, err := receive(stream)
	if err != nil {
		return nil, 0, err
	}
	if kind == retry {
		return nil, 0, errors.New("previous connection still active")
	}
	if kind != resumed || len(data) != 8 || binary.BigEndian.Uint64(data) < offset {
		return nil, 0, ErrResumeDenied
	}
	stream.SetDeadline(time.Time{})
	return stream, binary.BigEndian.Uint64(data), nil
}
