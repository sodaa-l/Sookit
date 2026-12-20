package browser

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func uniqueChannelName(t *testing.T) string {
	t.Helper()
	var buffer [6]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		t.Fatal(err)
	}
	return "Sookit.Test." + hex.EncodeToString(buffer[:])
}

func startTestServer(t *testing.T, handler Handler) (*Server, string) {
	t.Helper()
	name := uniqueChannelName(t)
	server := NewServer(ServerOptions{
		Handler: handler,
		Name:    name,
		Logger:  log.New(io.Discard, "", 0),
	})
	if err := server.Listen(); err != nil {
		t.Fatalf("Listen(%s): %v", name, err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return server, name
}

func sendRawFrame(t *testing.T, name string, frame []byte) Response {
	t.Helper()
	conn, err := dialChannel(name, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	response, err := ReadMessage(conn)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return Response(response)
}

func TestServerClientRoundTrip(t *testing.T) {
	received := make(chan Request, 4)
	handler := func(request Request) Response {
		received <- request
		return Response{"ok": true, "message": "后台嗅探已启动", "action": request.Action}
	}
	_, name := startTestServer(t, handler)
	client := &Client{Name: name, Timeout: 2 * time.Second}
	response, err := client.Send(map[string]any{"action": "sniff", "url": testVideoURL + "&list=PLx&t=3"})
	if err != nil {
		t.Fatal(err)
	}
	if response["ok"] != true || response["message"] != "后台嗅探已启动" || response["action"] != "sniff" {
		t.Fatalf("response = %#v", response)
	}
	if got := <-received; got != (Request{Action: "sniff", URL: testVideoURL}) {
		t.Fatalf("handler request = %#v", got)
	}

	// monitor carries validated metadata through the local channel.
	_, err = client.Send(map[string]any{
		"action": "monitor", "url": "https://youtu.be/Yb9H5vhWyHg?t=10",
		"video_metadata": map[string]any{"title": " 标题 ", "channel": "频道", "duration": 42, "evil": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := <-received
	want := Request{Action: "monitor", URL: testVideoURL, VideoMetadata: &VideoMetadata{Title: "标题", Channel: "频道", Duration: 42}}
	if got.Action != want.Action || got.URL != want.URL || got.VideoMetadata == nil || *got.VideoMetadata != *want.VideoMetadata {
		t.Fatalf("monitor request = %#v", got)
	}
}

func TestFragmentedRequestIsDispatchedOnce(t *testing.T) {
	var calls atomic.Int32
	done := make(chan Request, 1)
	handler := func(request Request) Response {
		calls.Add(1)
		done <- request
		return Response{"ok": true, "message": "已收到"}
	}
	_, name := startTestServer(t, handler)
	conn, err := dialChannel(name, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	frame, _ := EncodeMessage(map[string]any{"action": "sniff", "url": testVideoURL})
	if _, err := conn.Write(frame[:2]); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("handler ran before the frame was complete")
	}
	if _, err := conn.Write(frame[2:]); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	response, err := ReadMessage(conn)
	if err != nil || response["ok"] != true {
		t.Fatalf("response = %#v, %v", response, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1", calls.Load())
	}
	if got := <-done; got.URL != testVideoURL {
		t.Fatalf("request URL = %q", got.URL)
	}
}

func TestBadSizeOrURLNeverReachesHandler(t *testing.T) {
	var calls atomic.Int32
	handler := func(request Request) Response {
		calls.Add(1)
		return Response{"ok": true}
	}
	_, name := startTestServer(t, handler)

	oversizedHeader := make([]byte, 4)
	binary.LittleEndian.PutUint32(oversizedHeader, MaxMessageBytes+1)
	invalidJSON := make([]byte, 5)
	binary.LittleEndian.PutUint32(invalidJSON, 1)
	invalidJSON[4] = '{'
	nonObject := make([]byte, 6)
	binary.LittleEndian.PutUint32(nonObject, 2)
	copy(nonObject[4:], "[]")
	evilURLFrame, _ := EncodeMessage(map[string]any{"action": "sniff", "url": "https://evil.test/"})
	launchFrame, _ := EncodeMessage(map[string]any{"action": "launch"})

	cases := []struct {
		name  string
		frame []byte
		want  string
	}{
		{"oversized header", oversizedHeader, "消息长度无效"},
		{"zero header", []byte{0, 0, 0, 0}, "消息长度无效"},
		{"invalid json", invalidJSON, ""},
		{"non-object json", nonObject, "消息必须是对象"},
		{"bad url", evilURLFrame, "仅支持 HTTPS YouTube 视频链接"},
		{"host-only action", launchFrame, "不支持的浏览器请求"},
	}
	for _, c := range cases {
		response := sendRawFrame(t, name, c.frame)
		if response["ok"] != false {
			t.Errorf("%s: response %#v not a failure", c.name, response)
		}
		errorText, _ := response["error"].(string)
		if errorText == "" {
			t.Errorf("%s: missing error text", c.name)
		}
		if c.want != "" && errorText != c.want {
			t.Errorf("%s: error = %q, want %q", c.name, errorText, c.want)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("handler called %d times for invalid requests", calls.Load())
	}

	// The connection itself still works after the bad frames (the server is fine).
	client := &Client{Name: name, Timeout: time.Second}
	if response, err := client.Send(map[string]any{"action": "status"}); err != nil || response["ok"] != true {
		t.Fatalf("status after bad frames = %#v, %v", response, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1", calls.Load())
	}
}

func TestStatusAndActivateReachUIWhileLaunchIsRefusedLocally(t *testing.T) {
	var gotActions []string
	var mu sync.Mutex
	handler := func(request Request) Response {
		mu.Lock()
		gotActions = append(gotActions, request.Action)
		mu.Unlock()
		return Response{"ok": true, "enabled": true, "theme_color": "#3A9B8A", "dark": false}
	}
	_, name := startTestServer(t, handler)
	client := &Client{Name: name, Timeout: time.Second}
	for _, action := range []string{"status", "activate"} {
		response, err := client.Send(map[string]any{"action": action})
		if err != nil || response["ok"] != true {
			t.Fatalf("%s: %#v, %v", action, response, err)
		}
	}
	if _, err := client.Send(map[string]any{"action": "launch"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(gotActions, ",") != "status,activate" {
		t.Fatalf("handler actions = %v", gotActions)
	}
}

func TestServerConcurrentClients(t *testing.T) {
	var calls atomic.Int32
	handler := func(request Request) Response {
		n := calls.Add(1)
		time.Sleep(time.Millisecond)
		return Response{"ok": true, "action": request.Action, "n": int(n)}
	}
	_, name := startTestServer(t, handler)
	const clientCount = 24
	actions := []string{"sniff", "download_best", "download_cover", "monitor", "parse_gif"}
	var wait sync.WaitGroup
	errs := make(chan error, clientCount)
	for i := 0; i < clientCount; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			client := &Client{Name: name, Timeout: 5 * time.Second}
			action := actions[index%len(actions)]
			url := testVideoURL
			metadata := map[string]any(nil)
			if action == "parse_gif" {
				url = "https://x.com/user/status/123"
			}
			if action == "monitor" || action == "download_best" || action == "download_cover" {
				metadata = map[string]any{"title": fmt.Sprintf("标题 %d", index)}
			}
			request := map[string]any{"action": action, "url": url}
			if metadata != nil {
				request["video_metadata"] = metadata
			}
			response, err := client.Send(request)
			if err != nil {
				errs <- fmt.Errorf("client %d (%s): %w", index, action, err)
				return
			}
			if response["ok"] != true || response["action"] != action {
				errs <- fmt.Errorf("client %d response = %#v", index, response)
			}
		}(i)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := calls.Load(); got != clientCount {
		t.Fatalf("handler calls = %d, want %d", got, clientCount)
	}
}

func TestClientAbsentInstanceReturnsNotListening(t *testing.T) {
	client := &Client{Name: uniqueChannelName(t), Timeout: 80 * time.Millisecond}
	start := time.Now()
	response, err := client.Send(map[string]any{"action": "sniff", "url": testVideoURL})
	if response != nil || !errors.Is(err, ErrNotListening) {
		t.Fatalf("Send = %#v, %v; want ErrNotListening", response, err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("absent dial took %v", elapsed)
	}
}

func TestClientConnectedTimeoutIsNotRetried(t *testing.T) {
	unblock := make(chan struct{})
	var closeOnce sync.Once
	release := func() { closeOnce.Do(func() { close(unblock) }) }
	t.Cleanup(release)
	var calls atomic.Int32
	handler := func(request Request) Response {
		calls.Add(1)
		<-unblock
		return Response{"ok": true}
	}
	_, name := startTestServer(t, handler)
	client := &Client{Name: name, Timeout: 120 * time.Millisecond}
	_, err := client.Send(map[string]any{"action": "sniff", "url": testVideoURL})
	if err == nil || !strings.Contains(err.Error(), "Sookit 未确认接收链接") {
		t.Fatalf("Send error = %v", err)
	}
	if errors.Is(err, ErrNotListening) {
		t.Fatal("connected timeout must not be classified as not listening")
	}
	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1 (no retry)", calls.Load())
	}
	release()
}

func TestHandlerPanicAndInvalidResponseBecomeErrors(t *testing.T) {
	handler := func(request Request) Response {
		switch request.Action {
		case "sniff":
			panic("boom")
		case "monitor":
			return Response{"ok": true, "bad": func() {}}
		default:
			return Response{"ok": true}
		}
	}
	_, name := startTestServer(t, handler)
	client := &Client{Name: name, Timeout: time.Second}
	response, err := client.Send(map[string]any{"action": "sniff", "url": testVideoURL})
	if err != nil {
		t.Fatal(err)
	}
	if response["ok"] != false || response["error"] != "Sookit 处理请求失败，请查看日志" {
		t.Fatalf("panic response = %#v", response)
	}
	// A handler returning an unmarshalable value yields the generic error too.
	response, err = client.Send(map[string]any{"action": "monitor", "url": testVideoURL})
	if err != nil {
		t.Fatal(err)
	}
	if response["ok"] != false || response["error"] != "Sookit 处理请求失败，请查看日志" {
		t.Fatalf("bad response = %#v", response)
	}
	// The server keeps serving after both failures.
	response, err = client.Send(map[string]any{"action": "status"})
	if err != nil || response["ok"] != true {
		t.Fatalf("status after failures = %#v, %v", response, err)
	}
}

func TestNilHandlerGetsGenericError(t *testing.T) {
	_, name := startTestServer(t, nil)
	client := &Client{Name: name, Timeout: time.Second}
	response, err := client.Send(map[string]any{"action": "status"})
	if err != nil {
		t.Fatal(err)
	}
	if response["ok"] != false || response["error"] != "Sookit 处理请求失败，请查看日志" {
		t.Fatalf("nil handler response = %#v", response)
	}
}

func TestCloseDropsIncompleteConnectionsAndReleasesName(t *testing.T) {
	var calls atomic.Int32
	handler := func(request Request) Response {
		calls.Add(1)
		return Response{"ok": true}
	}
	server, name := startTestServer(t, handler)
	conn, err := dialChannel(name, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte{5}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	start := time.Now()
	if err := server.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Close took %v", elapsed)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("incomplete connection still readable after Close")
	}
	replacement := NewServer(ServerOptions{Handler: handler, Name: name, Logger: log.New(io.Discard, "", 0)})
	if err := replacement.Listen(); err != nil {
		t.Fatalf("replacement Listen after Close: %v", err)
	}
	client := &Client{Name: name, Timeout: time.Second}
	response, err := client.Send(map[string]any{"action": "status"})
	if err != nil || response["ok"] != true {
		t.Fatalf("replacement response = %#v, %v", response, err)
	}
	if err := replacement.Close(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1", calls.Load())
	}
}

func TestSecondListenOnSameNameFails(t *testing.T) {
	server, name := startTestServer(t, func(Request) Response { return Response{"ok": true} })
	second := NewServer(ServerOptions{Handler: func(Request) Response { return Response{"ok": true} }, Name: name, Logger: log.New(io.Discard, "", 0)})
	if err := second.Listen(); err == nil {
		_ = second.Close()
		t.Fatal("second Listen on the same name succeeded")
	}
	// The first server is unaffected.
	client := &Client{Name: name, Timeout: time.Second}
	if response, err := client.Send(map[string]any{"action": "status"}); err != nil || response["ok"] != true {
		t.Fatalf("first server after collision = %#v, %v", response, err)
	}
	_ = server.Close()
	if err := second.Listen(); err != nil {
		t.Fatalf("second Listen after first closed: %v", err)
	}
	_ = second.Close()
}

func TestServerReadTimeoutDropsConnectionSilently(t *testing.T) {
	var calls atomic.Int32
	name := uniqueChannelName(t)
	server := NewServer(ServerOptions{
		Handler:     func(Request) Response { calls.Add(1); return Response{"ok": true} },
		Name:        name,
		Logger:      log.New(io.Discard, "", 0),
		ReadTimeout: 120 * time.Millisecond,
	})
	if err := server.Listen(); err != nil {
		t.Fatal(err)
	}
	conn, err := dialChannel(name, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte{1, 2}); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buffer := make([]byte, 16)
	n, readErr := conn.Read(buffer)
	if n != 0 || readErr == nil {
		t.Fatalf("Read after server timeout = %d, %v; want closing error", n, readErr)
	}
	if calls.Load() != 0 {
		t.Fatal("handler ran for timed-out connection")
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestServerNameShape(t *testing.T) {
	name := ServerName()
	parts := strings.Split(name, ".")
	if len(parts) != 4 || parts[0] != "Sookit" || parts[1] != "Browser" || len(parts[2]) != 16 {
		t.Fatalf("ServerName() = %q", name)
	}
	for _, r := range parts[2] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			t.Fatalf("hash is not lowercase hex: %q", name)
		}
	}
	for _, r := range parts[3] {
		if r < '0' || r > '9' {
			t.Fatalf("session is not numeric: %q", name)
		}
	}
}
