package browser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultStartupTimeout bounds how long the host waits for a cold-started
	// Sookit.exe to start answering local IPC.
	DefaultStartupTimeout = 30 * time.Second
	// DefaultPollInterval is the pause between readiness polls after a spawn.
	DefaultPollInterval = 150 * time.Millisecond
	// DefaultPollTimeout bounds each readiness poll request.
	DefaultPollTimeout = 1000 * time.Millisecond

	bridgeCapabilitiesFlag = "--bridge-capabilities"
)

// HostOptions configures the Native Messaging host entry logic. Every
// dependency is injectable so tests (and the app wiring layer) never touch the
// real config, filesystem or process table accidentally. Zero values pick the
// production defaults documented on each field.
type HostOptions struct {
	// Enabled reads the browser-extension master switch without starting the
	// GUI. It is consulted only on the cold-start path. nil means "no switch
	// source configured" and allows the cold start.
	Enabled func() (bool, error)
	// ThemeColor reads the accent colour reported by an offline status receipt.
	// nil yields null (unknown) in the receipt.
	ThemeColor func() (string, error)
	// AppCommand returns the Sookit command line and working directory.
	// silent=true asks for a hidden launch (cold start from a page action);
	// silent=false must show the main window (the panel's explicit launch).
	// nil uses DefaultAppCommand.
	AppCommand func(silent bool) (command []string, cwd string, err error)
	// Spawn starts the command detached from this host process. nil uses
	// SpawnDetached.
	Spawn func(command []string, cwd string) error
	// Client is the local IPC client (Name/Timeout). nil uses &Client{}.
	Client *Client
	// StartupTimeout bounds the cold-start readiness wait; zero uses
	// DefaultStartupTimeout.
	StartupTimeout time.Duration
	// PollInterval is the pause between readiness polls; zero uses
	// DefaultPollInterval.
	PollInterval time.Duration
	// PollTimeout bounds each readiness poll; zero uses DefaultPollTimeout.
	PollTimeout time.Duration
}

type hostRunner struct {
	options HostOptions
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	client  *Client
}

// RunHost runs one Native Messaging host exchange and returns the process exit
// code. args excludes the program name (pass os.Args[1:]).
//
// With args == ["--bridge-capabilities"] it performs the read-only capability
// probe used by diagnostics (no origin, no GUI, no config). Otherwise args[0]
// must be ExtensionOrigin; exactly one length-prefixed request is read from
// stdin, validated, forwarded to the desktop app (cold-starting it when
// needed), and one response frame is written to stdout. Errors are turned into
// {ok:false,error:...} frames and the exit code stays 0, mirroring the old
// Python host so Chrome always receives a readable response.
func RunHost(args []string, stdin io.Reader, stdout, stderr io.Writer, options HostOptions) int {
	runner := &hostRunner{
		options: options,
		stdin:   stdin,
		stdout:  stdout,
		stderr:  stderr,
		client:  options.Client,
	}
	if runner.client == nil {
		runner.client = &Client{}
	}
	if runner.stderr == nil {
		runner.stderr = io.Discard
	}
	if len(args) == 1 && args[0] == bridgeCapabilitiesFlag {
		frame, err := EncodeMessage(Response{"actions": HostActions.Sorted()})
		if err != nil {
			return 1
		}
		if err := writeAll(runner.stdout, frame); err != nil {
			return 1
		}
		return 0
	}

	var response Response
	if len(args) < 1 || args[0] != ExtensionOrigin {
		response = runner.failure(errors.New("仅允许 Sookit Chrome 扩展连接"))
	} else {
		response = runner.handleExchange()
	}
	frame, err := EncodeMessage(response)
	if err != nil {
		frame, err = EncodeMessage(ErrorResponse("Sookit 本机通信失败"))
		if err != nil {
			return 1
		}
	}
	if err := writeAll(runner.stdout, frame); err != nil {
		return 1
	}
	return 0
}

func (h *hostRunner) handleExchange() Response {
	message, err := ReadMessage(h.stdin)
	if err != nil {
		return h.failure(err)
	}
	request, err := ValidateRequest(message, HostActions)
	if err != nil {
		return h.failure(err)
	}
	var response Response
	if HostControlActions.Contains(request.Action) {
		response, err = h.forwardControl(request)
	} else {
		response, err = h.forwardRequest(request)
	}
	if err != nil {
		return h.failure(err)
	}
	return response
}

// failure mirrors the old host: log the error to stderr and answer with
// {ok:false,error:err.Error()}.
func (h *hostRunner) failure(err error) Response {
	fmt.Fprintf(h.stderr, "Sookit browser bridge: %v\n", err)
	text := err.Error()
	if text == "" {
		text = "Sookit 本机通信失败"
	}
	return ErrorResponse(text)
}

func (h *hostRunner) startupTimeout() time.Duration {
	if h.options.StartupTimeout > 0 {
		return h.options.StartupTimeout
	}
	return DefaultStartupTimeout
}

func (h *hostRunner) pollInterval() time.Duration {
	if h.options.PollInterval > 0 {
		return h.options.PollInterval
	}
	return DefaultPollInterval
}

func (h *hostRunner) pollTimeout() time.Duration {
	if h.options.PollTimeout > 0 {
		return h.options.PollTimeout
	}
	return DefaultPollTimeout
}

func (h *hostRunner) appCommand(silent bool) ([]string, string, error) {
	if h.options.AppCommand != nil {
		return h.options.AppCommand(silent)
	}
	return DefaultAppCommand(silent)
}

func (h *hostRunner) spawn(command []string, cwd string) error {
	if h.options.Spawn != nil {
		return h.options.Spawn(command, cwd)
	}
	return SpawnDetached(command, cwd)
}

// forwardRequest forwards a page action. If no app is listening it consults the
// master switch (fail-closed on read error), launches Sookit silently once and
// polls until it answers. A connected timeout is returned as-is and never
// triggers another spawn.
func (h *hostRunner) forwardRequest(request Request) (Response, error) {
	response, err := h.client.Send(request)
	if err == nil {
		return response, nil
	}
	if !errors.Is(err, ErrNotListening) {
		return nil, err
	}
	if h.options.Enabled != nil {
		enabled, enableErr := h.options.Enabled()
		if enableErr != nil {
			return ErrorResponse("无法确认浏览器扩展开关：" + enableErr.Error()), nil
		}
		if !enabled {
			return ErrorResponse("浏览器扩展调用已暂停"), nil
		}
	}
	command, cwd, err := h.appCommand(true)
	if err != nil {
		return nil, err
	}
	if err := h.spawn(command, cwd); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(h.startupTimeout())
	for time.Now().Before(deadline) {
		response, err := h.client.SendTimeout(request, h.pollTimeout())
		if err == nil {
			return response, nil
		}
		if !errors.Is(err, ErrNotListening) {
			return nil, err
		}
		time.Sleep(h.pollInterval())
	}
	return nil, errors.New("Sookit 启动超时，请先手动启动后重试")
}

// forwardControl implements the panel-only actions:
//   - status never launches; an offline receipt carries the raw config switch
//     and theme colour (null when unreadable) so the popup can label it.
//   - launch reuses a running instance (status, then activate to bring its
//     window foreground) or launches the visible app once and polls to ready.
func (h *hostRunner) forwardControl(request Request) (Response, error) {
	if request.Action == "launch" {
		status, err := h.client.Send(Request{Action: "status"})
		if err == nil {
			activated := true
			_, activateErr := h.client.Send(Request{Action: "activate"})
			if activateErr != nil {
				if errors.Is(activateErr, ErrNotListening) {
					activated = false
				} else {
					return nil, activateErr
				}
			}
			return Response{"ok": true, "started": false, "activated": activated, "status": status}, nil
		}
		if !errors.Is(err, ErrNotListening) {
			return nil, err
		}
		command, cwd, commandErr := h.appCommand(false)
		if commandErr != nil {
			return nil, commandErr
		}
		if err := h.spawn(command, cwd); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(h.startupTimeout())
		for time.Now().Before(deadline) {
			status, statusErr := h.client.SendTimeout(Request{Action: "status"}, h.pollTimeout())
			if statusErr == nil {
				return Response{"ok": true, "started": true, "status": status}, nil
			}
			if !errors.Is(statusErr, ErrNotListening) {
				return nil, statusErr
			}
			time.Sleep(h.pollInterval())
		}
		return nil, errors.New("Sookit 启动超时，请手动启动后重试")
	}
	response, err := h.client.Send(request)
	if err == nil {
		return response, nil
	}
	if !errors.Is(err, ErrNotListening) {
		return nil, err
	}
	return h.offlineStatus(), nil
}

// offlineStatus builds the receipt answered when the desktop app is not
// running. Read failures are reported as JSON null (unknown), never guessed.
func (h *hostRunner) offlineStatus() Response {
	receipt := Response{"ok": false, "code": "offline", "error": "Sookit 未运行"}
	var enabled any
	if h.options.Enabled != nil {
		if value, err := h.options.Enabled(); err == nil {
			enabled = value
		}
	}
	receipt["enabled"] = enabled
	var theme any
	if h.options.ThemeColor != nil {
		if value, err := h.options.ThemeColor(); err == nil {
			theme = value
		}
	}
	receipt["theme_color"] = theme
	return receipt
}

// SourceLaunchConfig is the frozen source-layout cold start description written
// next to the source host executable.
type SourceLaunchConfig struct {
	Command []string `json:"command"`
	Cwd     string   `json:"cwd"`
}

func stringList(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, text)
	}
	return out, true
}

// parseSourceLaunchConfig reads and validates source-launch.json, returning
// both the parsed config and the human-readable issue list used by diagnostics.
func parseSourceLaunchConfig(path string) (SourceLaunchConfig, []string) {
	var config SourceLaunchConfig
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrInvalid) {
			return config, []string{"缺少源码启动配置：" + path}
		}
		return config, []string{fmt.Sprintf("源码启动配置路径无效：%s（%v）", path, err)}
	}
	if info.IsDir() {
		return config, []string{"缺少源码启动配置：" + path}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return config, []string{fmt.Sprintf("源码启动配置无法读取：%s（%v）", path, err)}
	}
	value, err := decodeConfigJSON(data)
	if err != nil {
		return config, []string{fmt.Sprintf("源码启动配置无法读取：%s（%v）", path, err)}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return config, []string{"源码启动配置格式无效：" + path}
	}
	issues := make([]string, 0, 2)
	command, commandOK := stringList(object["command"])
	if !commandOK || len(command) == 0 {
		issues = append(issues, "源码启动配置的 command 无效："+path)
	} else {
		config.Command = command
		entry, statErr := os.Stat(command[0])
		if statErr != nil || entry.IsDir() {
			issues = append(issues, "源码启动配置的 command 入口不存在："+command[0])
		}
	}
	cwd, cwdOK := object["cwd"].(string)
	if !cwdOK {
		issues = append(issues, "源码启动配置缺少有效的 cwd："+path)
	} else {
		config.Cwd = cwd
		directory, statErr := os.Stat(cwd)
		if statErr != nil || !directory.IsDir() {
			issues = append(issues, "源码启动配置的 cwd 目录不存在："+cwd)
		}
	}
	return config, issues
}

func stripSilentFlag(command []string) []string {
	out := make([]string, 0, len(command))
	for _, arg := range command {
		if arg != "--silent" {
			out = append(out, arg)
		}
	}
	return out
}

// DefaultAppCommand derives the launch command for the Go native host: a
// source-launch.json next to the host executable wins (development layout);
// otherwise a sibling Sookit.exe is used, matching the installed layout.
func DefaultAppCommand(silent bool) ([]string, string, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	return appCommandForExecutable(executable, silent)
}

// appCommandForExecutable is DefaultAppCommand with an explicit host executable
// path, kept separate so the launch-command rules are unit-testable.
func appCommandForExecutable(executable string, silent bool) ([]string, string, error) {
	directory := filepath.Dir(executable)
	launchPath := filepath.Join(directory, "source-launch.json")
	if info, statErr := os.Stat(launchPath); statErr == nil && !info.IsDir() {
		config, issues := parseSourceLaunchConfig(launchPath)
		if len(issues) > 0 {
			return nil, "", errors.New("源码启动配置无效，请重新注册浏览器桥接")
		}
		command := config.Command
		if !silent {
			command = stripSilentFlag(command)
		}
		return command, config.Cwd, nil
	}
	target := filepath.Join(directory, "Sookit.exe")
	info, statErr := os.Stat(target)
	if statErr != nil || info.IsDir() {
		return nil, "", errors.New("未找到 Sookit.exe，请重新安装 Sookit")
	}
	command := []string{target}
	if silent {
		command = append(command, "--silent")
	}
	return command, directory, nil
}

// SpawnDetached starts command in cwd fully detached from the Chrome host's
// stdin/stdout pipes so it survives the host process. It never uses a shell.
func SpawnDetached(command []string, cwd string) error {
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return errors.New("启动命令为空")
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = cwd
	configureDetached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
