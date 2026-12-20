//go:build windows

package browser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errIOTimeout = errors.New("本机通道读写超时")

// currentSessionID returns the Windows session of this process; the channel
// name is scoped to it so two sessions of the same user never share a pipe.
func currentSessionID() uint32 {
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		return 0
	}
	return session
}

func pipePath(name string) string {
	return `\\.\pipe\` + name
}

// channelListener is implemented per platform by ipc_windows.go / ipc_other.go.
// pipeSecurityAttributes builds a DACL that grants full access only to the
// current user and SYSTEM. Combined with PIPE_REJECT_REMOTE_CLIENTS and the
// session-scoped name this keeps the channel local to this user/session.
func pipeSecurityAttributes() (*windows.SecurityAttributes, *windows.SECURITY_DESCRIPTOR, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return nil, nil, err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return nil, nil, err
	}
	sddl := "D:P(A;;GA;;;" + user.User.Sid.String() + ")(A;;GA;;;SY)"
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, nil, err
	}
	attributes := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}
	return attributes, descriptor, nil
}

func createPipeInstance(namePointer *uint16, first bool, attributes *windows.SecurityAttributes) (windows.Handle, error) {
	flags := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
	if first {
		flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	mode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS)
	return windows.CreateNamedPipe(namePointer, flags, mode, windows.PIPE_UNLIMITED_INSTANCES, 64*1024, 64*1024, 0, attributes)
}

type pipeListener struct {
	path       string
	attributes *windows.SecurityAttributes
	descriptor *windows.SECURITY_DESCRIPTOR
	stopEvent  windows.Handle

	mu        sync.Mutex
	next      windows.Handle
	closed    bool
	destroyed bool
}

func listenChannel(name string) (channelListener, error) {
	path := pipePath(name)
	namePointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	attributes, descriptor, err := pipeSecurityAttributes()
	if err != nil {
		return nil, fmt.Errorf("无法创建本机通道安全描述：%w", err)
	}
	first, err := createPipeInstance(namePointer, true, attributes)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, fmt.Errorf("浏览器本机通道已在监听或无法创建：%w", err)
		}
		return nil, fmt.Errorf("无法创建浏览器本机通道：%w", err)
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(first)
		return nil, err
	}
	return &pipeListener{
		path:       path,
		attributes: attributes,
		descriptor: descriptor,
		stopEvent:  stopEvent,
		next:       first,
	}, nil
}

// Close wakes a pending Accept so the server's accept loop can exit.
func (l *pipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	event := l.stopEvent
	l.mu.Unlock()
	if event != 0 {
		_ = windows.SetEvent(event)
	}
	return nil
}

// Destroy closes the stop event and any eagerly created, unused instance.
func (l *pipeListener) Destroy() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.destroyed {
		return
	}
	l.destroyed = true
	if l.next != 0 {
		_ = windows.CloseHandle(l.next)
		l.next = 0
	}
	if l.stopEvent != 0 {
		_ = windows.CloseHandle(l.stopEvent)
		l.stopEvent = 0
	}
	runtime.KeepAlive(l.descriptor)
}

func (l *pipeListener) Accept() (channelConn, error) {
	for {
		l.mu.Lock()
		closed := l.closed
		handle := l.next
		l.next = 0
		l.mu.Unlock()
		if closed {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			return nil, errChannelClosed
		}
		if handle == 0 {
			namePointer, err := windows.UTF16PtrFromString(l.path)
			if err != nil {
				return nil, err
			}
			handle, err = createPipeInstance(namePointer, false, l.attributes)
			if err != nil {
				return nil, err
			}
		}
		err := l.waitConnect(handle)
		if err != nil {
			_ = windows.CancelIoEx(handle, nil)
			_ = windows.CloseHandle(handle)
			if errors.Is(err, errChannelClosed) {
				return nil, err
			}
			// A client that connected and vanished before ConnectNamedPipe
			// completed must not tear down the listening loop.
			if errors.Is(err, windows.ERROR_NO_DATA) || errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) {
				continue
			}
			return nil, err
		}
		// Prepare the next listening instance before serving this connection
		// so concurrent clients never observe ERROR_PIPE_BUSY.
		if namePointer, err := windows.UTF16PtrFromString(l.path); err == nil {
			if next, err := createPipeInstance(namePointer, false, l.attributes); err == nil {
				l.mu.Lock()
				if l.closed || l.next != 0 {
					l.mu.Unlock()
					_ = windows.CloseHandle(next)
				} else {
					l.next = next
					l.mu.Unlock()
				}
			}
		}
		runtime.KeepAlive(l.descriptor)
		return &pipeConn{handle: handle}, nil
	}
}

func isConnectSuccess(err error) bool {
	return err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED)
}

func (l *pipeListener) waitConnect(handle windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	overlapped := new(windows.Overlapped)
	overlapped.HEvent = event
	defer runtime.KeepAlive(overlapped)

	err = windows.ConnectNamedPipe(handle, overlapped)
	if isConnectSuccess(err) {
		return nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	index, waitErr := windows.WaitForMultipleObjects([]windows.Handle{event, l.stopEvent}, false, windows.INFINITE)
	if waitErr != nil {
		_ = windows.CancelIoEx(handle, overlapped)
		_, _ = windows.WaitForSingleObject(event, windows.INFINITE)
		return waitErr
	}
	if index == 0 {
		var done uint32
		resultErr := windows.GetOverlappedResult(handle, overlapped, &done, false)
		if isConnectSuccess(resultErr) {
			return nil
		}
		return resultErr
	}
	// Stop signal: cancel the pending connect and wait for its completion so
	// the handle can be closed safely.
	_ = windows.CancelIoEx(handle, overlapped)
	_, _ = windows.WaitForSingleObject(event, windows.INFINITE)
	var done uint32
	_ = windows.GetOverlappedResult(handle, overlapped, &done, false)
	return errChannelClosed
}

type pipeConn struct {
	handle windows.Handle

	mu            sync.Mutex
	readDeadline  time.Time
	writeDeadline time.Time

	closeOnce sync.Once
	closeErr  error
}

func (c *pipeConn) SetReadDeadline(deadline time.Time) error {
	c.mu.Lock()
	c.readDeadline = deadline
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) SetWriteDeadline(deadline time.Time) error {
	c.mu.Lock()
	c.writeDeadline = deadline
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) currentDeadline(write bool) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if write {
		return c.writeDeadline
	}
	return c.readDeadline
}

func timeoutMilliseconds(deadline time.Time) uint32 {
	if deadline.IsZero() {
		return windows.INFINITE
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return 0
	}
	milliseconds := remaining.Milliseconds()
	if milliseconds == 0 {
		return 1
	}
	if milliseconds >= int64(windows.INFINITE) {
		return windows.INFINITE - 1
	}
	return uint32(milliseconds)
}

// cancelIO aborts any pending overlapped operation on this connection.
func (c *pipeConn) cancelIO() {
	_ = windows.CancelIoEx(c.handle, nil)
}

func (c *pipeConn) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = windows.CloseHandle(c.handle)
	})
	return c.closeErr
}

// overlappedIO performs one overlapped ReadFile/WriteFile and waits for its
// completion event (bounded by timeoutMS). On timeout the operation is
// cancelled and awaited so the buffer/OVERLAPPED stay valid until the kernel
// is done with them.
func overlappedIO(handle windows.Handle, buffer []byte, write bool, timeoutMS uint32) (int, error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	overlapped := new(windows.Overlapped)
	overlapped.HEvent = event
	defer func() {
		runtime.KeepAlive(buffer)
		runtime.KeepAlive(overlapped)
	}()

	var done uint32
	if write {
		err = windows.WriteFile(handle, buffer, &done, overlapped)
	} else {
		err = windows.ReadFile(handle, buffer, &done, overlapped)
	}
	if err == nil {
		return int(done), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}
	result, waitErr := windows.WaitForSingleObject(event, timeoutMS)
	if waitErr != nil {
		_ = windows.CancelIoEx(handle, overlapped)
		_, _ = windows.WaitForSingleObject(event, windows.INFINITE)
		return 0, waitErr
	}
	if result == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CancelIoEx(handle, overlapped)
		_, _ = windows.WaitForSingleObject(event, windows.INFINITE)
		var ignored uint32
		_ = windows.GetOverlappedResult(handle, overlapped, &ignored, false)
		return 0, errIOTimeout
	}
	err = windows.GetOverlappedResult(handle, overlapped, &done, false)
	if err != nil {
		return int(done), err
	}
	return int(done), nil
}

func (c *pipeConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	timeout := timeoutMilliseconds(c.currentDeadline(false))
	n, err := overlappedIO(c.handle, p, false, timeout)
	if n > 0 {
		return n, nil
	}
	if err == nil {
		// A zero-byte read from a byte-mode pipe normally means EOF conditions
		// reported via error; treat a bare zero result as EOF to avoid spinning.
		return 0, io.EOF
	}
	switch {
	case errors.Is(err, errIOTimeout), errors.Is(err, windows.ERROR_OPERATION_ABORTED), errors.Is(err, syscall.ERROR_OPERATION_ABORTED):
		return 0, os.ErrDeadlineExceeded
	case errors.Is(err, windows.ERROR_BROKEN_PIPE), errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED), errors.Is(err, windows.ERROR_NO_DATA):
		return 0, io.EOF
	default:
		return 0, err
	}
}

func (c *pipeConn) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		timeout := timeoutMilliseconds(c.currentDeadline(true))
		n, err := overlappedIO(c.handle, p, true, timeout)
		total += n
		p = p[n:]
		if err != nil {
			switch {
			case errors.Is(err, errIOTimeout), errors.Is(err, windows.ERROR_OPERATION_ABORTED):
				return total, os.ErrDeadlineExceeded
			default:
				return total, err
			}
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

// dialChannel connects to the current user's pipe. Any failure to establish a
// connection (missing instance, busy beyond the timeout, access denied) wraps
// ErrNotListening, matching the old "None means not listening" contract.
func dialChannel(name string, timeout time.Duration) (channelConn, error) {
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}
	pathPointer, err := windows.UTF16PtrFromString(pipePath(name))
	if err != nil {
		return nil, fmtNotListening(err)
	}
	deadline := time.Now().Add(timeout)
	for {
		handle, err := windows.CreateFile(
			pathPointer,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED,
			0,
		)
		if err == nil {
			return &pipeConn{handle: handle}, nil
		}
		if errors.Is(err, windows.ERROR_PIPE_BUSY) {
			if time.Now().After(deadline) {
				return nil, ErrNotListening
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		return nil, fmtNotListening(err)
	}
}
