package browser

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/user"
	"strconv"
	"sync"
	"time"
)

// ErrNotListening means no Sookit instance is listening on the channel (the
// dial failed before a connection was established). The Native Messaging host
// uses it to decide whether a cold start should be attempted; once connected,
// timeouts are reported as ordinary errors and are never retried by spawning
// another process.
var ErrNotListening = errors.New("Sookit 未运行")

var errChannelClosed = errors.New("本机通道已关闭")

// channelListener is implemented per platform by ipc_windows.go / ipc_other.go.
type channelListener interface {
	Accept() (channelConn, error)
	// Close signals Accept to stop without blocking.
	Close() error
	// Destroy releases resources after Accept has returned.
	Destroy()
}

type channelConn interface {
	io.Reader
	io.Writer
	io.Closer
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
	// cancelIO aborts pending reads/writes (server shutdown or client timeout).
	cancelIO()
}

// Response is the JSON object returned for one request. ok=false responses
// always carry a user-visible "error" string; the app layer builds the payload.
type Response map[string]any

// Handler handles a validated request. A Server invokes it from a connection
// goroutine (never under an internal lock), so the app layer is responsible for
// hopping to its UI thread before touching widgets. A panic is recovered and
// answered with the generic processing error.
type Handler func(Request) Response

// ErrorResponse builds the standard failure receipt.
func ErrorResponse(message string) Response {
	return Response{"ok": false, "error": message}
}

const (
	// DefaultServerReadTimeout is how long an accepted connection may take to
	// deliver one complete request before it is dropped silently.
	DefaultServerReadTimeout = 5 * time.Second
	// DefaultClientTimeout bounds connect, write and response read of one send.
	DefaultClientTimeout = 1500 * time.Millisecond
)

// userForChannelName mirrors getpass.getuser(): LOGNAME, USER, LNAME, USERNAME
// and finally the OS user record, hashed to 16 hex characters.
func userForChannelName() string {
	for _, key := range []string{"LOGNAME", "USER", "LNAME", "USERNAME"} {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	if current, err := user.Current(); err == nil {
		return current.Username
	}
	return ""
}

// ServerName returns the local channel name scoped to the current user and
// Windows session: "Sookit.Browser.<sha256(user)[:16]>.<session>". Two users or
// two sessions never share a channel.
func ServerName() string {
	sum := sha256.Sum256([]byte(userForChannelName()))
	hash := hex.EncodeToString(sum[:])[:16]
	return "Sookit.Browser." + hash + "." + strconv.FormatUint(uint64(currentSessionID()), 10)
}

// ServerOptions configures a local IPC server.
type ServerOptions struct {
	// Handler receives every validated local request.
	Handler Handler
	// Name is the logical channel name; empty means ServerName().
	Name string
	// Logger receives listener failures; nil means log.Default().
	Logger *log.Logger
	// ReadTimeout bounds one request read; zero means DefaultServerReadTimeout.
	ReadTimeout time.Duration
}

// Server accepts local IPC connections, reads exactly one length-prefixed
// request per connection, validates it against LocalActions and writes one
// response frame. It is safe to call Close from any goroutine; Close cancels
// pending reads, waits for in-flight handlers/connections to finish and then
// releases the channel name so a replacement server can listen.
type Server struct {
	handler     Handler
	name        string
	logger      *log.Logger
	readTimeout time.Duration

	mu       sync.Mutex
	ln       channelListener
	conns    map[channelConn]struct{}
	started  bool
	closing  bool
	closed   bool
	acceptWg sync.WaitGroup
	connWg   sync.WaitGroup
}

// NewServer creates a server; it does not listen until Listen is called.
func NewServer(options ServerOptions) *Server {
	name := options.Name
	if name == "" {
		name = ServerName()
	}
	logger := options.Logger
	if logger == nil {
		logger = log.Default()
	}
	timeout := options.ReadTimeout
	if timeout <= 0 {
		timeout = DefaultServerReadTimeout
	}
	return &Server{
		handler:     options.Handler,
		name:        name,
		logger:      logger,
		readTimeout: timeout,
		conns:       make(map[channelConn]struct{}),
	}
}

// Name returns the logical channel name this server uses.
func (s *Server) Name() string { return s.name }

// Listen creates the channel and starts accepting connections. It returns an
// error when the name is already served by another live instance.
func (s *Server) Listen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.ln != nil {
		return errors.New("浏览器本机通道已监听")
	}
	if s.closed || s.closing {
		return errors.New("浏览器本机通道已关闭")
	}
	listener, err := listenChannel(s.name)
	if err != nil {
		return err
	}
	s.ln = listener
	s.started = true
	s.acceptWg.Add(1)
	go s.acceptLoop(listener)
	return nil
}

func (s *Server) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

func (s *Server) acceptLoop(listener channelListener) {
	defer s.acceptWg.Done()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if !s.isClosing() {
				s.logger.Printf("浏览器本机通道监听失败: %v", err)
			}
			return
		}
		s.mu.Lock()
		if s.closing {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.connWg.Add(1)
		s.mu.Unlock()
		go s.serveConn(conn)
	}
}

// Close stops accepting, drops incomplete connections, waits for in-flight
// handlers to return and releases the pipe/socket name. It is idempotent.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.closing = true
	listener := s.ln
	s.ln = nil
	conns := make([]channelConn, 0, len(s.conns))
	for conn := range s.conns {
		conns = append(conns, conn)
	}
	s.mu.Unlock()

	if listener == nil {
		return nil
	}
	_ = listener.Close()
	for _, conn := range conns {
		conn.cancelIO()
	}
	s.acceptWg.Wait()
	s.connWg.Wait()
	listener.Destroy()
	return nil
}

func (s *Server) serveConn(conn channelConn) {
	defer s.connWg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
		_ = conn.Close()
	}()

	_ = conn.SetReadDeadline(time.Now().Add(s.readTimeout))
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		// Timeout, EOF or server shutdown before a full header: drop silently.
		return
	}
	size := binary.LittleEndian.Uint32(header)
	if size == 0 || size > MaxMessageBytes {
		s.reply(conn, ErrorResponse("消息长度无效"))
		return
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return
	}
	frame := make([]byte, 4+size)
	copy(frame, header)
	copy(frame[4:], payload)
	message, err := DecodeMessage(frame)
	if err != nil {
		s.reply(conn, ErrorResponse(err.Error()))
		return
	}
	request, err := ValidateRequest(message, LocalActions)
	if err != nil {
		s.reply(conn, ErrorResponse(err.Error()))
		return
	}
	s.reply(conn, s.callHandler(request))
}

func (s *Server) callHandler(request Request) (response Response) {
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Printf("浏览器请求处理失败: %v", recovered)
			response = ErrorResponse("Sookit 处理请求失败，请查看日志")
		}
	}()
	if s.handler == nil {
		return ErrorResponse("Sookit 处理请求失败，请查看日志")
	}
	response = s.handler(request)
	if response == nil {
		response = ErrorResponse("Sookit 处理请求失败，请查看日志")
	}
	return response
}

func (s *Server) reply(conn channelConn, response Response) {
	frame, err := EncodeMessage(response)
	if err != nil {
		s.logger.Printf("浏览器响应编码失败: %v", err)
		frame, err = EncodeMessage(ErrorResponse("Sookit 处理请求失败，请查看日志"))
		if err != nil {
			return
		}
	}
	_ = conn.SetWriteDeadline(time.Now().Add(s.readTimeout))
	_, _ = conn.Write(frame)
}

// Client is a one-shot local IPC client. The zero value talks to ServerName()
// with DefaultClientTimeout. Send never retries a connected timeout.
type Client struct {
	// Name is the logical channel name; empty means ServerName().
	Name string
	// Timeout bounds connect, write and response read of one Send; zero means
	// DefaultClientTimeout. SendTimeout overrides it per call.
	Timeout time.Duration
}

func (c *Client) channelName() string {
	if c != nil && c.Name != "" {
		return c.Name
	}
	return ServerName()
}

// Send sends request with the client's Timeout and returns the decoded response
// object. It returns an error wrapping ErrNotListening when no server answered
// the dial.
func (c *Client) Send(request any) (Response, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}
	return c.SendTimeout(request, timeout)
}

// SendTimeout is Send with an explicit per-call timeout (used by the host for
// its 1 second readiness polls).
func (c *Client) SendTimeout(request any, timeout time.Duration) (Response, error) {
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}
	frame, err := EncodeMessage(request)
	if err != nil {
		return nil, err
	}
	conn, err := dialChannel(c.channelName(), timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	_ = conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(frame); err != nil {
		return nil, errors.New("无法向 Sookit 发送链接")
	}

	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, errors.New("Sookit 未确认接收链接，请稍后重试")
	}
	size := binary.LittleEndian.Uint32(header)
	if size == 0 || size > MaxMessageBytes {
		return nil, errors.New("Sookit 响应长度无效")
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, errors.New("Sookit 未确认接收链接，请稍后重试")
	}
	full := make([]byte, 4+size)
	copy(full, header)
	copy(full[4:], payload)
	message, err := DecodeMessage(full)
	if err != nil {
		return nil, err
	}
	return Response(message), nil
}

// fmtNotListening wraps a dial error so errors.Is(err, ErrNotListening) holds.
func fmtNotListening(err error) error {
	if err == nil {
		return ErrNotListening
	}
	return fmt.Errorf("%w：%v", ErrNotListening, err)
}
