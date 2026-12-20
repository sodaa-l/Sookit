//go:build !windows

package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// currentSessionID is Windows-specific; other platforms scope the channel by
// the per-user temp directory and 0600 socket permissions.
func currentSessionID() uint32 { return 0 }

// socketPath keeps the legacy channel name (sanitized) under the temp dir.
func socketPath(name string) string {
	var builder strings.Builder
	changed := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			builder.WriteRune(r)
		default:
			builder.WriteRune('_')
			changed = true
		}
	}
	if changed {
		sum := sha256.Sum256([]byte(name))
		builder.WriteString("-")
		builder.WriteString(hex.EncodeToString(sum[:4]))
	}
	return filepath.Join(os.TempDir(), "sookit-browser-"+builder.String()+".sock")
}

type unixListener struct {
	listener net.Listener
	path     string
}

func listenChannel(name string) (channelListener, error) {
	path := socketPath(name)
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("本机通道路径被占用：%s", path)
		}
		if conn, dialErr := net.DialTimeout("unix", path, 150*time.Millisecond); dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("浏览器本机通道已在监听：%s", path)
		}
		_ = os.Remove(path)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("无法创建浏览器本机通道：%w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return &unixListener{listener: listener, path: path}, nil
}

func (l *unixListener) Accept() (channelConn, error) {
	conn, err := l.listener.Accept()
	if err != nil {
		return nil, err
	}
	return unixConn{Conn: conn}, nil
}

func (l *unixListener) Close() error { return l.listener.Close() }

func (l *unixListener) Destroy() { _ = os.Remove(l.path) }

type unixConn struct{ net.Conn }

func (c unixConn) cancelIO() { _ = c.SetDeadline(time.Now()) }

// dialChannel connects to the unix socket; any failure to connect wraps
// ErrNotListening, matching the Windows named pipe contract.
func dialChannel(name string, timeout time.Duration) (channelConn, error) {
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}
	conn, err := net.DialTimeout("unix", socketPath(name), timeout)
	if err != nil {
		return nil, fmtNotListening(err)
	}
	return unixConn{Conn: conn}, nil
}
