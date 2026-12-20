package download

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain doubles as the controllable fake yt-dlp / child process. The test
// binary is copied to <tmp>/tools/yt-dlp/yt-dlp.exe and re-executed with
// SOOKIT_DOWNLOAD_FAKE_SCENARIO set; behaviour comes from a JSON scenario so
// no real yt-dlp, network or shell wrapper is needed.
func TestMain(m *testing.M) {
	if hb := os.Getenv("SOOKIT_DOWNLOAD_FAKE_HEARTBEAT"); hb != "" {
		for {
			_ = os.WriteFile(hb, []byte("alive"), 0o644)
			time.Sleep(60 * time.Millisecond)
		}
	}
	if scenario := os.Getenv("SOOKIT_DOWNLOAD_FAKE_SCENARIO"); scenario != "" {
		os.Exit(runFakeYTDLP(scenario))
	}
	os.Exit(m.Run())
}

type fakeArtifact struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type fakeScenario struct {
	// ArgsFile receives the JSON-encoded argv (without the executable).
	ArgsFile string `json:"args_file"`
	PIDFile  string `json:"pid_file"`
	// Lines are printed before artifacts are created; PostLines afterwards.
	Lines     []string       `json:"lines"`
	PostLines []string       `json:"post_lines"`
	ExitCode  int            `json:"exit_code"`
	Artifacts []fakeArtifact `json:"artifacts"`
	// PrintToFile lines are appended to the --print-to-file target; a non-empty
	// RawPrintFile is written to it first (subtitle manifest mode).
	PrintToFile  []string `json:"print_to_file"`
	RawPrintFile string   `json:"raw_print_file"`
	SleepMS      int      `json:"sleep_ms"`
	// Optional process-tree helpers: the parent spawns a copy of itself in
	// heartbeat mode, and both write heartbeat files until killed.
	ChildHeartbeatFile  string `json:"child_heartbeat_file"`
	ChildPIDFile        string `json:"child_pid_file"`
	ParentHeartbeatFile string `json:"parent_heartbeat_file"`
}

func fakeWaitForPath(path string, max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func runFakeYTDLP(scenarioPath string) int {
	raw, err := os.ReadFile(scenarioPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake yt-dlp: read scenario:", err)
		return 97
	}
	var sc fakeScenario
	if err := json.Unmarshal(raw, &sc); err != nil {
		fmt.Fprintln(os.Stderr, "fake yt-dlp: bad scenario:", err)
		return 97
	}
	args := os.Args[1:]
	if sc.ArgsFile != "" {
		data, _ := json.Marshal(args)
		if err := os.WriteFile(sc.ArgsFile, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "fake yt-dlp: write args:", err)
			return 97
		}
	}
	if sc.PIDFile != "" {
		_ = os.WriteFile(sc.PIDFile, []byte(strconv.Itoa(os.Getpid())), 0o644)
	}
	printTarget := ""
	for i := 0; i+2 < len(args); i++ {
		if args[i] == "--print-to-file" {
			printTarget = args[i+2]
		}
	}

	// Spawn the tree child and make sure it is alive before any line is
	// printed, so a test cancelling on the first line already has a real tree.
	var child *exec.Cmd
	if sc.ChildHeartbeatFile != "" {
		exe, err := os.Executable()
		if err == nil {
			cmd := exec.Command(exe)
			env := make([]string, 0, len(os.Environ())+1)
			for _, kv := range os.Environ() {
				if strings.HasPrefix(kv, "SOOKIT_DOWNLOAD_FAKE_SCENARIO=") {
					continue
				}
				env = append(env, kv)
			}
			env = append(env, "SOOKIT_DOWNLOAD_FAKE_HEARTBEAT="+sc.ChildHeartbeatFile)
			cmd.Env = env
			if err := cmd.Start(); err == nil {
				child = cmd
				if sc.ChildPIDFile != "" {
					_ = os.WriteFile(sc.ChildPIDFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
				}
				fakeWaitForPath(sc.ChildHeartbeatFile, 3*time.Second)
			}
		}
	}
	if sc.ParentHeartbeatFile != "" {
		go func(path string) {
			for {
				_ = os.WriteFile(path, []byte("alive"), 0o644)
				time.Sleep(60 * time.Millisecond)
			}
		}(sc.ParentHeartbeatFile)
	}

	for _, line := range sc.Lines {
		fmt.Fprintln(os.Stdout, line)
	}
	for _, a := range sc.Artifacts {
		if dir := filepath.Dir(a.Path); dir != "" {
			_ = os.MkdirAll(dir, 0o755)
		}
		if err := os.WriteFile(a.Path, []byte(a.Content), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "fake yt-dlp: write artifact:", err)
			return 97
		}
	}
	if printTarget != "" {
		if sc.RawPrintFile != "" {
			if err := os.WriteFile(printTarget, []byte(sc.RawPrintFile), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "fake yt-dlp: write raw print file:", err)
				return 97
			}
		}
		if len(sc.PrintToFile) > 0 {
			f, err := os.OpenFile(printTarget, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				fmt.Fprintln(os.Stderr, "fake yt-dlp: open print file:", err)
				return 97
			}
			for _, ln := range sc.PrintToFile {
				fmt.Fprintln(f, ln)
			}
			_ = f.Close()
		}
	}
	for _, line := range sc.PostLines {
		fmt.Fprintln(os.Stdout, line)
	}
	if sc.SleepMS > 0 {
		time.Sleep(time.Duration(sc.SleepMS) * time.Millisecond)
	}
	if child != nil && child.Process != nil {
		_ = child.Process.Kill()
	}
	return sc.ExitCode
}

var (
	selfOnce sync.Once
	selfData []byte
	selfErr  error
)

func testExecutableBytes() ([]byte, error) {
	selfOnce.Do(func() {
		p, err := os.Executable()
		if err != nil {
			selfErr = err
			return
		}
		selfData, selfErr = os.ReadFile(p)
	})
	return selfData, selfErr
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// setupFakeYTDLP installs the current test binary as <tmp>/tools/yt-dlp/yt-dlp.exe
// and points the paths/sniff environment at that temporary tools tree.
func setupFakeYTDLP(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	tools := filepath.Join(root, "tools")
	ytdlpDir := filepath.Join(tools, "yt-dlp")
	if err := os.MkdirAll(ytdlpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := testExecutableBytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ytdlpDir, exeName("yt-dlp")), data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIDEOTOOLBOX_TOOLS_DIR", tools)
	t.Setenv("VIDEOTOOLBOX_YTDLP_DIR", ytdlpDir)
	return tools
}

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readArgsFile(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read args file: %v", err)
	}
	var args []string
	if err := json.Unmarshal(data, &args); err != nil {
		t.Fatalf("decode args file: %v", err)
	}
	return args
}

// setScenario writes sc to a fresh scenario file for the next fake yt-dlp run.
func setScenario(t *testing.T, sc fakeScenario) {
	t.Helper()
	data, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "scenario.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOOKIT_DOWNLOAD_FAKE_SCENARIO", path)
}

func newArgsFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "args.json")
}

func indexOfLine(lines []string, want string) int {
	for i, ln := range lines {
		if ln == want {
			return i
		}
	}
	return -1
}

func hasLine(lines []string, want string) bool {
	return indexOfLine(lines, want) >= 0
}

func hasPrefixLine(lines []string, prefix string) bool {
	for _, ln := range lines {
		if strings.HasPrefix(ln, prefix) {
			return true
		}
	}
	return false
}

func expectArgsEqual(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("argv length = %d, want %d\n got: %q\nwant: %q", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("argv[%d] = %q, want %q\n got: %q\nwant: %q", i, got[i], want[i], got, want)
		}
	}
}
