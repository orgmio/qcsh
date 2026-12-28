//go:build linux || darwin

package session

import (
	"context"
	"encoding/binary"
	"os"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func watchSize(ctx context.Context, f *frames, tty *os.File, echo *predictor) {
	changes := make(chan os.Signal, 1)
	signal.Notify(changes, syscall.SIGWINCH)
	defer signal.Stop(changes)
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			if size, err := pty.GetsizeFull(tty); err == nil {
				if echo != nil {
					echo.reset(int(size.Cols))
				}
				var b [4]byte
				binary.BigEndian.PutUint16(b[:], size.Rows)
				binary.BigEndian.PutUint16(b[2:], size.Cols)
				if f.send(resize, b[:]) != nil && ctx.Err() != nil {
					return
				}
			}
		}
	}
}

// Control 在调整窗口期间保持文件描述符有效，避免与终端关闭竞争。
func resizeTerminal(master *os.File, data []byte) error {
	raw, err := master.SyscallConn()
	if err != nil {
		return err
	}
	size := unix.Winsize{Row: binary.BigEndian.Uint16(data), Col: binary.BigEndian.Uint16(data[2:])}
	var resizeErr error
	if err := raw.Control(func(fd uintptr) {
		resizeErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &size)
	}); err != nil {
		return err
	}
	return resizeErr
}
