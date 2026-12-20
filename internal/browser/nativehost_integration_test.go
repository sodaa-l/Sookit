package browser

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestBuiltNativeHostBinaryCapabilities compiles the real
// ./internal/browser/nativehost main package (the same target
// DefaultRebuildSourceHost and packaging use) and verifies the built host
// answers the capability probe and the origin check exactly like the old
// Python host.
func TestBuiltNativeHostBinaryCapabilities(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the native host binary")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not available in PATH")
	}
	binary := filepath.Join(t.TempDir(), "sookit-native-host")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command(goTool, "build", "-o", binary, "./nativehost")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./nativehost: %v\n%s", err, output)
	}

	if issues := ProbeHostCapabilities(binary); len(issues) != 0 {
		t.Fatalf("ProbeHostCapabilities(built host) = %v", issues)
	}
	// Direct invocation: the capability receipt is one stdout frame, exit 0.
	command := exec.Command(binary, "--bridge-capabilities")
	command.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("host --bridge-capabilities: %v; stderr=%s", err, stderr.String())
	}
	capabilities := decodeSingleFrame(t, stdout.Bytes())
	items, ok := capabilities["actions"].([]any)
	if !ok || len(items) != len(HostActions) {
		t.Fatalf("capabilities = %#v", capabilities)
	}
	// A wrong origin is refused with an error frame and exit code 0; nothing
	// else is written to stdout.
	command = exec.Command(binary, "chrome-extension://wrong/")
	command.Stdin = strings.NewReader("")
	stdout.Reset()
	stderr.Reset()
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("host wrong-origin exit: %v; stderr=%s", err, stderr.String())
	}
	refusal := decodeSingleFrame(t, stdout.Bytes())
	if refusal["ok"] != false {
		t.Fatalf("wrong-origin response = %#v", refusal)
	}
	if text, _ := refusal["error"].(string); !strings.Contains(text, "仅允许") {
		t.Fatalf("wrong-origin error = %q", text)
	}
	if !strings.Contains(stderr.String(), "Sookit browser bridge:") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}
