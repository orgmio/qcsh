//go:build linux || darwin

package auth

import (
	"bufio"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

// 从根目录逐级打开并检查文件描述符，避免高权限服务跟随用户提供的链接。
func verifyUserKey(home string, uid uint32, key ed25519.PublicKey) error {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || home == "/" || len(key) != ed25519.PublicKeySize {
		return denied
	}
	if runtime.GOOS == "darwin" && strings.HasPrefix(home, "/var/") {
		home = "/private" + home
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY, 0)
	if err != nil {
		return denied
	}
	parts := append(strings.Split(home[1:], "/"), ".qcsh", "authorized_keys")
	for i, part := range parts {
		last := i == len(parts)-1
		flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		if !last {
			flags |= unix.O_DIRECTORY
		}
		next, err := unix.Openat(fd, part, flags, 0)
		unix.Close(fd)
		if err != nil {
			return denied
		}
		fd = next
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || (st.Uid != 0 && st.Uid != uid) || st.Mode&0022 != 0 || (last && (st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size > 1<<20)) {
			unix.Close(fd)
			return denied
		}
	}
	f := os.NewFile(uintptr(fd), "authorized_keys")
	defer f.Close()
	expected := publicLine(key)
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) >= 2 && fields[0]+" "+fields[1] == expected {
			return nil
		}
	}
	return denied
}
