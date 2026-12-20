package browser

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func frameFor(t *testing.T, value any) []byte {
	t.Helper()
	frame, err := EncodeMessage(value)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func decodeSingleFrame(t *testing.T, data []byte) Response {
	t.Helper()
	frame, err := io.ReadAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	message, err := DecodeMessage(frame)
	if err != nil {
		t.Fatalf("DecodeMessage(%d bytes): %v", len(data), err)
	}
	return Response(message)
}

func TestRunHostBridgeCapabilities(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := RunHost([]string{"--bridge-capabilities"}, strings.NewReader(""), &stdout, &stderr, HostOptions{})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	items, ok := response["actions"].([]any)
	if !ok {
		t.Fatalf("actions = %#v", response["actions"])
	}
	got := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			t.Fatalf("action is not a string: %#v", item)
		}
		got = append(got, text)
	}
	want := HostActions.Sorted()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("actions = %v, want %v", got, want)
	}
	if strings.Join(want, ",") != "download_best,download_cover,launch,monitor,parse_gif,sniff,status" {
		t.Fatalf("unexpected capability list: %v", want)
	}
}

func TestRunHostRejectsUnapprovedOrigin(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := RunHost([]string{"chrome-extension://wrong/"}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, &stderr, HostOptions{})
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false {
		t.Fatalf("response = %#v", response)
	}
	if text, _ := response["error"].(string); !strings.Contains(text, "仅允许") {
		t.Fatalf("error = %q", text)
	}
	if !strings.Contains(stderr.String(), "Sookit browser bridge:") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	// Missing origin argument is equally refused.
	stdout.Reset()
	code = RunHost(nil, strings.NewReader(""), &stdout, io.Discard, HostOptions{})
	if code != 0 || decodeSingleFrame(t, stdout.Bytes())["ok"] != false {
		t.Fatal("missing origin was accepted")
	}
}

func TestRunHostForwardsPageAndControlRequests(t *testing.T) {
	requests := make(chan Request, 4)
	handler := func(request Request) Response {
		requests <- request
		if request.Action == "status" {
			return Response{"ok": true, "enabled": true, "theme_color": "#3A9B8A", "dark": false}
		}
		return Response{"ok": true, "action": request.Action, "echo": request.URL}
	}
	_, name := startTestServer(t, handler)
	var enabledCalls, commandCalls, spawnCalls atomic.Int32
	options := HostOptions{
		Client: &Client{Name: name, Timeout: time.Second},
		Enabled: func() (bool, error) {
			enabledCalls.Add(1)
			return true, nil
		},
		AppCommand: func(silent bool) ([]string, string, error) {
			commandCalls.Add(1)
			return nil, "", errors.New("must not be called")
		},
		Spawn: func(command []string, cwd string) error {
			spawnCalls.Add(1)
			return errors.New("must not be called")
		},
	}
	var stdout, stderr bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, &stderr, options)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != true || response["action"] != "sniff" || response["echo"] != testVideoURL {
		t.Fatalf("page response = %#v", response)
	}
	if got := <-requests; got != (Request{Action: "sniff", URL: testVideoURL}) {
		t.Fatalf("handler request = %#v", got)
	}

	// status is forwarded as-is (GUI receipt) without launching or reading config.
	stdout.Reset()
	code = RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "status"})), &stdout, &stderr, options)
	if code != 0 {
		t.Fatal("status exit code")
	}
	receipt := decodeSingleFrame(t, stdout.Bytes())
	if receipt["ok"] != true || receipt["enabled"] != true || receipt["theme_color"] != "#3A9B8A" || receipt["dark"] != false {
		t.Fatalf("status receipt = %#v", receipt)
	}
	if got := <-requests; got.Action != "status" {
		t.Fatalf("handler got %#v", got)
	}

	// Validation errors never reach the handler.
	stdout.Reset()
	code = RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": "https://evil.test/"})), &stdout, &stderr, options)
	if code != 0 {
		t.Fatal("invalid request exit code")
	}
	failure := decodeSingleFrame(t, stdout.Bytes())
	if failure["ok"] != false || failure["error"] != "仅支持 HTTPS YouTube 视频链接" {
		t.Fatalf("invalid request = %#v", failure)
	}
	select {
	case extra := <-requests:
		t.Fatalf("handler received invalid request %#v", extra)
	default:
	}
	// Truncated stdin becomes a readable error frame.
	stdout.Reset()
	truncated := frameFor(t, map[string]any{"action": "status"})
	code = RunHost([]string{ExtensionOrigin}, bytes.NewReader(truncated[:len(truncated)-1]), &stdout, &stderr, options)
	if code != 0 || decodeSingleFrame(t, stdout.Bytes())["ok"] != false {
		t.Fatal("truncated stdin response")
	}
	if enabledCalls.Load() != 0 || commandCalls.Load() != 0 || spawnCalls.Load() != 0 {
		t.Fatalf("running instance triggered cold-start hooks: enabled=%d command=%d spawn=%d", enabledCalls.Load(), commandCalls.Load(), spawnCalls.Load())
	}
}

// spawnStartsServer returns a Spawn hook that records its arguments and starts
// a real server on channelName after a short delay (simulating Sookit's
// startup). The returned function waits for the server and registers cleanup.
func spawnStartsServer(t *testing.T, channelName string, handler Handler, delay time.Duration) (spawn func([]string, string) error, wait func() *Server, calls *atomic.Int32) {
	t.Helper()
	counter := &atomic.Int32{}
	ready := make(chan *Server, 1)
	start := func() {
		time.Sleep(delay)
		server := NewServer(ServerOptions{Handler: handler, Name: channelName, Logger: log.New(io.Discard, "", 0)})
		if err := server.Listen(); err != nil {
			ready <- nil
			return
		}
		ready <- server
	}
	spawn = func(command []string, cwd string) error {
		counter.Add(1)
		go start()
		return nil
	}
	wait = func() *Server {
		select {
		case server := <-ready:
			if server == nil {
				t.Fatal("spawned server failed to listen")
			}
			t.Cleanup(func() { _ = server.Close() })
			return server
		case <-time.After(3 * time.Second):
			t.Fatal("spawned server never started")
			return nil
		}
	}
	return spawn, wait, counter
}

func TestRunHostColdStartWaitsForReady(t *testing.T) {
	name := uniqueChannelName(t)
	var enabledCalls, commandCalls atomic.Int32
	var commandArguments []string
	var cwd string
	var mu sync.Mutex
	received := make(chan Request, 4)
	handler := func(request Request) Response {
		received <- request
		return Response{"ok": true, "message": "后台嗅探已启动"}
	}
	spawn, wait, spawnCalls := spawnStartsServer(t, name, handler, 40*time.Millisecond)
	var commandSilent []bool
	command := func(silent bool) ([]string, string, error) {
		commandCalls.Add(1)
		mu.Lock()
		commandSilent = append(commandSilent, silent)
		mu.Unlock()
		if silent {
			return []string{"Sookit.exe", "--silent"}, "C:/Sookit", nil
		}
		return []string{"Sookit.exe"}, "C:/Sookit", nil
	}
	options := HostOptions{
		Client: &Client{Name: name, Timeout: 80 * time.Millisecond},
		Enabled: func() (bool, error) {
			enabledCalls.Add(1)
			return true, nil
		},
		AppCommand: command,
		Spawn: func(cmd []string, dir string) error {
			mu.Lock()
			commandArguments = append([]string{}, cmd...)
			cwd = dir
			mu.Unlock()
			return spawn(cmd, dir)
		},
		StartupTimeout: 3 * time.Second,
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    200 * time.Millisecond,
	}
	var stdout, stderr bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, &stderr, options)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != true || response["message"] != "后台嗅探已启动" {
		t.Fatalf("cold-start response = %#v", response)
	}
	if got := <-received; got.URL != testVideoURL {
		t.Fatalf("handler request = %#v", got)
	}
	server := wait()
	defer server.Close()
	if enabledCalls.Load() != 1 || commandCalls.Load() != 1 || spawnCalls.Load() != 1 {
		t.Fatalf("hook calls: enabled=%d command=%d spawn=%d", enabledCalls.Load(), commandCalls.Load(), spawnCalls.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(commandArguments) != 2 || commandArguments[0] != "Sookit.exe" || commandArguments[1] != "--silent" || cwd != "C:/Sookit" {
		t.Fatalf("spawn args = %v cwd = %q", commandArguments, cwd)
	}
	if len(commandSilent) != 1 || !commandSilent[0] {
		t.Fatalf("AppCommand silent flags = %v; want [true]", commandSilent)
	}
}

func TestRunHostColdStartDisabledOrUnreadableSwitch(t *testing.T) {
	name := uniqueChannelName(t)
	makeOptions := func(enabled func() (bool, error)) (HostOptions, *atomic.Int32, *atomic.Int32) {
		spawnCalls := &atomic.Int32{}
		commandCalls := &atomic.Int32{}
		return HostOptions{
			Client:  &Client{Name: name, Timeout: 60 * time.Millisecond},
			Enabled: enabled,
			AppCommand: func(silent bool) ([]string, string, error) {
				commandCalls.Add(1)
				return []string{"Sookit.exe"}, "C:/Sookit", nil
			},
			Spawn: func([]string, string) error {
				spawnCalls.Add(1)
				return nil
			},
			StartupTimeout: 200 * time.Millisecond,
			PollInterval:   10 * time.Millisecond,
		}, spawnCalls, commandCalls
	}
	// Disabled: fail closed without spawning.
	options, spawnCalls, commandCalls := makeOptions(func() (bool, error) { return false, nil })
	var stdout bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false || response["error"] != "浏览器扩展调用已暂停" {
		t.Fatalf("disabled response = %#v", response)
	}
	if spawnCalls.Load() != 0 || commandCalls.Load() != 0 {
		t.Fatal("disabled cold start spawned the app")
	}
	// Unreadable switch: report the reason, never spawn.
	options, spawnCalls, commandCalls = makeOptions(func() (bool, error) { return false, errors.New("坏配置") })
	stdout.Reset()
	code = RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response = decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false || response["error"] != "无法确认浏览器扩展开关：坏配置" {
		t.Fatalf("unreadable switch response = %#v", response)
	}
	if spawnCalls.Load() != 0 || commandCalls.Load() != 0 {
		t.Fatal("unreadable switch spawned the app")
	}
}

func TestRunHostColdStartTimeoutReportsFailureWithoutRetryingLaunch(t *testing.T) {
	name := uniqueChannelName(t)
	var commandCalls, spawnCalls atomic.Int32
	options := HostOptions{
		Client:  &Client{Name: name, Timeout: 25 * time.Millisecond},
		Enabled: func() (bool, error) { return true, nil },
		AppCommand: func(silent bool) ([]string, string, error) {
			commandCalls.Add(1)
			return []string{"Sookit.exe", "--silent"}, "C:/Sookit", nil
		},
		Spawn: func([]string, string) error {
			spawnCalls.Add(1)
			return nil
		},
		StartupTimeout: 70 * time.Millisecond,
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    30 * time.Millisecond,
	}
	var stdout bytes.Buffer
	start := time.Now()
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, io.Discard, options)
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false || response["error"] != "Sookit 启动超时，请先手动启动后重试" {
		t.Fatalf("timeout response = %#v", response)
	}
	if commandCalls.Load() != 1 || spawnCalls.Load() != 1 {
		t.Fatalf("command calls = %d, spawn calls = %d; want 1/1", commandCalls.Load(), spawnCalls.Load())
	}
	if elapsed < 60*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("timeout elapsed = %v", elapsed)
	}
}

func TestRunHostConnectedTimeoutIsNotRetriedOrRespawned(t *testing.T) {
	unblock := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(unblock) }) }
	t.Cleanup(release)
	var calls atomic.Int32
	handler := func(request Request) Response {
		calls.Add(1)
		<-unblock
		return Response{"ok": true}
	}
	_, name := startTestServer(t, handler)
	var spawnCalls, commandCalls atomic.Int32
	options := HostOptions{
		Client: &Client{Name: name, Timeout: 100 * time.Millisecond},
		Enabled: func() (bool, error) {
			t.Error("enabled consulted after a connected timeout")
			return true, nil
		},
		AppCommand: func(bool) ([]string, string, error) {
			commandCalls.Add(1)
			return nil, "", errors.New("unexpected")
		},
		Spawn: func([]string, string) error {
			spawnCalls.Add(1)
			return errors.New("unexpected")
		},
		StartupTimeout: time.Second,
	}
	var stdout bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false {
		t.Fatalf("response = %#v", response)
	}
	if text, _ := response["error"].(string); !strings.Contains(text, "未确认接收链接") && !strings.Contains(text, "未确认") {
		t.Fatalf("error = %q", text)
	}
	if spawnCalls.Load() != 0 || commandCalls.Load() != 0 {
		t.Fatalf("connected timeout spawned the app: spawn=%d command=%d", spawnCalls.Load(), commandCalls.Load())
	}
	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1", calls.Load())
	}
	release()
}

func TestRunHostStatusOfflineAndUnreadableConfig(t *testing.T) {
	name := uniqueChannelName(t)
	var spawnCalls atomic.Int32
	options := HostOptions{
		Client:     &Client{Name: name, Timeout: 40 * time.Millisecond},
		Enabled:    func() (bool, error) { return false, nil },
		ThemeColor: func() (string, error) { return "#0098FF", nil },
		AppCommand: func(bool) ([]string, string, error) {
			t.Error("status must never query the app command")
			return nil, "", errors.New("unexpected")
		},
		Spawn: func([]string, string) error {
			spawnCalls.Add(1)
			return errors.New("unexpected")
		},
	}
	var stdout bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "status"})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false || response["code"] != "offline" || response["error"] != "Sookit 未运行" {
		t.Fatalf("offline receipt = %#v", response)
	}
	if response["enabled"] != false || response["theme_color"] != "#0098FF" {
		t.Fatalf("offline values = %#v", response)
	}
	if spawnCalls.Load() != 0 {
		t.Fatal("status launched the app")
	}

	// Unreadable config: both fields are explicitly JSON null, not guessed.
	options.Enabled = func() (bool, error) { return false, errors.New("坏配置") }
	options.ThemeColor = func() (string, error) { return "", errors.New("坏配置") }
	stdout.Reset()
	code = RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "status"})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response = decodeSingleFrame(t, stdout.Bytes())
	if value, present := response["enabled"]; !present || value != nil {
		t.Fatalf("enabled = %#v (present=%v), want explicit null", value, present)
	}
	if value, present := response["theme_color"]; !present || value != nil {
		t.Fatalf("theme_color = %#v (present=%v), want explicit null", value, present)
	}
	if response["code"] != "offline" || response["error"] != "Sookit 未运行" {
		t.Fatalf("offline receipt = %#v", response)
	}
}

func TestRunHostLaunchReusesRunningInstance(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	handler := func(request Request) Response {
		mu.Lock()
		actions = append(actions, request.Action)
		mu.Unlock()
		switch request.Action {
		case "status":
			return Response{"ok": true, "enabled": true}
		case "activate":
			return Response{"ok": true, "activated": true}
		}
		return Response{"ok": false}
	}
	_, name := startTestServer(t, handler)
	var commandCalls, spawnCalls atomic.Int32
	options := HostOptions{
		Client: &Client{Name: name, Timeout: time.Second},
		AppCommand: func(bool) ([]string, string, error) {
			commandCalls.Add(1)
			return nil, "", errors.New("unexpected")
		},
		Spawn: func([]string, string) error {
			spawnCalls.Add(1)
			return errors.New("unexpected")
		},
	}
	var stdout bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "launch"})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != true || response["started"] != false || response["activated"] != true {
		t.Fatalf("launch response = %#v", response)
	}
	status, ok := response["status"].(map[string]any)
	if !ok || status["ok"] != true || status["enabled"] != true {
		t.Fatalf("launch status = %#v", response["status"])
	}
	mu.Lock()
	joined := strings.Join(actions, ",")
	mu.Unlock()
	if joined != "status,activate" {
		t.Fatalf("handler actions = %q, want status,activate", joined)
	}
	if commandCalls.Load() != 0 || spawnCalls.Load() != 0 {
		t.Fatal("launch of a running instance spawned another process")
	}
}

func TestRunHostLaunchColdStartIsVisible(t *testing.T) {
	name := uniqueChannelName(t)
	var mu sync.Mutex
	var silentFlags []bool
	var spawnedCommands [][]string
	received := make(chan Request, 4)
	handler := func(request Request) Response {
		received <- request
		return Response{"ok": true, "enabled": true, "theme_color": "#3A9B8A", "dark": false}
	}
	spawn, wait, spawnCalls := spawnStartsServer(t, name, handler, 40*time.Millisecond)
	options := HostOptions{
		Client: &Client{Name: name, Timeout: 60 * time.Millisecond},
		AppCommand: func(silent bool) ([]string, string, error) {
			mu.Lock()
			silentFlags = append(silentFlags, silent)
			mu.Unlock()
			if silent {
				return []string{"Sookit.exe", "--silent"}, "C:/Sookit", nil
			}
			return []string{"Sookit.exe"}, "C:/Sookit", nil
		},
		Spawn: func(command []string, cwd string) error {
			mu.Lock()
			spawnedCommands = append(spawnedCommands, append([]string{}, command...))
			mu.Unlock()
			return spawn(command, cwd)
		},
		StartupTimeout: 3 * time.Second,
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    200 * time.Millisecond,
	}
	var stdout bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "launch"})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != true || response["started"] != true {
		t.Fatalf("launch response = %#v", response)
	}
	status, ok := response["status"].(map[string]any)
	if !ok || status["ok"] != true || status["enabled"] != true {
		t.Fatalf("launch status = %#v", response["status"])
	}
	if got := <-received; got.Action != "status" {
		t.Fatalf("handler got %#v; want status readiness poll", got)
	}
	server := wait()
	defer server.Close()
	if spawnCalls.Load() != 1 {
		t.Fatalf("spawn calls = %d", spawnCalls.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(silentFlags) != 1 || silentFlags[0] {
		t.Fatalf("silent flags = %v; want [false]", silentFlags)
	}
	if len(spawnedCommands) != 1 || len(spawnedCommands[0]) != 1 || spawnedCommands[0][0] != "Sookit.exe" {
		t.Fatalf("spawned commands = %v; want visible launch without --silent", spawnedCommands)
	}
}

func TestRunHostLaunchTimeoutMessage(t *testing.T) {
	name := uniqueChannelName(t)
	options := HostOptions{
		Client:         &Client{Name: name, Timeout: 25 * time.Millisecond},
		AppCommand:     func(bool) ([]string, string, error) { return []string{"Sookit.exe"}, "C:/Sookit", nil },
		Spawn:          func([]string, string) error { return nil },
		StartupTimeout: 50 * time.Millisecond,
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    25 * time.Millisecond,
	}
	var stdout bytes.Buffer
	code := RunHost([]string{ExtensionOrigin}, bytes.NewReader(frameFor(t, map[string]any{"action": "launch"})), &stdout, io.Discard, options)
	if code != 0 {
		t.Fatal("exit code")
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != false || response["error"] != "Sookit 启动超时，请手动启动后重试" {
		t.Fatalf("launch timeout response = %#v", response)
	}
}

func TestAppCommandResolution(t *testing.T) {
	root := t.TempDir()
	hostExecutable := filepath.Join(root, HostExecutableName)
	writeFixtureFile(t, hostExecutable, "host")
	// Neither source-launch.json nor Sookit.exe: installation error message.
	if _, _, err := appCommandForExecutable(hostExecutable, true); err == nil || !strings.Contains(err.Error(), "未找到 Sookit.exe") {
		t.Fatalf("missing app error = %v", err)
	}
	// Packaged layout: sibling Sookit.exe with --silent for requests, without it for visible launch.
	appExecutable := filepath.Join(root, "Sookit.exe")
	writeFixtureFile(t, appExecutable, "app")
	command, cwd, err := appCommandForExecutable(hostExecutable, true)
	if err != nil || len(command) != 2 || command[0] != appExecutable || command[1] != "--silent" || cwd != root {
		t.Fatalf("silent app command = %v, %q, %v", command, cwd, err)
	}
	command, cwd, err = appCommandForExecutable(hostExecutable, false)
	if err != nil || len(command) != 1 || command[0] != appExecutable || cwd != root {
		t.Fatalf("visible app command = %v, %q, %v", command, cwd, err)
	}
	// source-launch.json next to the host wins over the sibling Sookit.exe.
	launchPath := filepath.Join(root, "source-launch.json")
	devCommand := []string{filepath.Join(root, "dev-sookit.exe"), "--silent"}
	writeFixtureFile(t, devCommand[0], "dev app")
	if err := WriteSourceLaunchConfig(launchPath, SourceLaunchConfig{Command: devCommand, Cwd: root}); err != nil {
		t.Fatal(err)
	}
	command, cwd, err = appCommandForExecutable(hostExecutable, true)
	if err != nil || len(command) != 2 || command[0] != devCommand[0] || command[1] != "--silent" || cwd != root {
		t.Fatalf("source silent command = %v, %q, %v", command, cwd, err)
	}
	command, cwd, err = appCommandForExecutable(hostExecutable, false)
	if err != nil || len(command) != 1 || command[0] != devCommand[0] || cwd != root {
		t.Fatalf("source visible command = %v, %q, %v", command, cwd, err)
	}
	// An invalid frozen launch description is rejected with the old message.
	writeFixtureFile(t, launchPath, `{"command": [], "cwd": 5}`)
	_, _, err = appCommandForExecutable(hostExecutable, true)
	if err == nil || err.Error() != "源码启动配置无效，请重新注册浏览器桥接" {
		t.Fatalf("invalid source launch error = %v", err)
	}
}

// TestNativeHostHelperProcess is not a regular test: TestHostSubprocessLoopback
// re-executes the compiled test binary with SOOKIT_HOST_HELPER=1 to act as the
// native host process.
func TestNativeHostHelperProcess(t *testing.T) {
	if os.Getenv("SOOKIT_HOST_HELPER") != "1" {
		return
	}
	args := os.Args[1:]
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	options := HostOptions{
		Client:         &Client{Name: os.Getenv("SOOKIT_HOST_CHANNEL"), Timeout: 300 * time.Millisecond},
		StartupTimeout: 2 * time.Second,
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    300 * time.Millisecond,
	}
	os.Exit(RunHost(args, os.Stdin, os.Stdout, os.Stderr, options))
}

func TestHostSubprocessLoopback(t *testing.T) {
	received := make(chan Request, 2)
	handler := func(request Request) Response {
		received <- request
		return Response{"ok": true, "message": "子进程嗅探已启动", "action": request.Action}
	}
	_, name := startTestServer(t, handler)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeHostHelperProcess$", "-test.v=false", "--", ExtensionOrigin)
	command.Env = append(os.Environ(), "SOOKIT_HOST_HELPER=1", "SOOKIT_HOST_CHANNEL="+name)
	command.Stdin = bytes.NewReader(frameFor(t, map[string]any{"action": "sniff", "url": testVideoURL}))
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("helper process: %v; stderr=%s", err, stderr.String())
	}
	response := decodeSingleFrame(t, stdout.Bytes())
	if response["ok"] != true || response["action"] != "sniff" || response["message"] != "子进程嗅探已启动" {
		t.Fatalf("subprocess response = %#v (stderr=%s)", response, stderr.String())
	}
	if got := <-received; got != (Request{Action: "sniff", URL: testVideoURL}) {
		t.Fatalf("handler request = %#v", got)
	}

	// The same binary answers the capability probe without an origin.
	stdout.Reset()
	stderr.Reset()
	command = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeHostHelperProcess$", "-test.v=false", "--", "--bridge-capabilities")
	command.Env = append(os.Environ(), "SOOKIT_HOST_HELPER=1")
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("capabilities helper: %v; stderr=%s", err, stderr.String())
	}
	capabilities := decodeSingleFrame(t, stdout.Bytes())
	items, ok := capabilities["actions"].([]any)
	if !ok || len(items) != len(HostActions) {
		t.Fatalf("capabilities = %#v", capabilities)
	}
}
