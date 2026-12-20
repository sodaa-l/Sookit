package media

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// helperReport is what the test binary records when it is executed as a fake
// ffmpeg through SOOKIT_MEDIA_TEST_REPORT (see TestMain). This lets unit tests
// assert the exact argv/cwd/filter script handed to ffmpeg, including the
// NVENC branch that cannot run without a GPU.
type helperReport struct {
	Args          []string `json:"args"`
	Dir           string   `json:"dir"`
	FilterPath    string   `json:"filter_path,omitempty"`
	FilterContent string   `json:"filter_content,omitempty"`
}

func TestMain(m *testing.M) {
	if reportPath := os.Getenv("SOOKIT_MEDIA_TEST_REPORT"); reportPath != "" {
		runTestHelper(reportPath)
		return
	}
	os.Exit(m.Run())
}

func runTestHelper(reportPath string) {
	rec := helperReport{Args: append([]string(nil), os.Args[1:]...)}
	rec.Dir, _ = os.Getwd()
	for i, a := range rec.Args {
		if a == "-filter_script:v" && i+1 < len(rec.Args) {
			rec.FilterPath = rec.Args[i+1]
			if b, err := os.ReadFile(rec.FilterPath); err == nil {
				rec.FilterContent = string(b)
			}
		}
	}
	code := 0
	if s := os.Getenv("SOOKIT_MEDIA_TEST_EXIT"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			code = n
		}
	}
	if f, err := os.OpenFile(reportPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if b, err := json.Marshal(rec); err == nil {
			_, _ = f.Write(append(b, '\n'))
		}
		_ = f.Close()
	}
	os.Exit(code)
}

// useHelper returns an absolute executable path (the current test binary)
// that appends one helperReport per invocation and a reader for those reports.
func useHelper(t *testing.T) (bin string, reports func() []helperReport) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	reportPath := t.TempDir() + string(os.PathSeparator) + "helper-report.jsonl"
	t.Setenv("SOOKIT_MEDIA_TEST_REPORT", reportPath)
	t.Setenv("SOOKIT_MEDIA_TEST_EXIT", "0")
	return exe, func() []helperReport {
		data, err := os.ReadFile(reportPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			t.Fatalf("read helper report: %v", err)
		}
		var out []helperReport
		for len(data) > 0 {
			nl := -1
			for i, c := range data {
				if c == '\n' {
					nl = i
					break
				}
			}
			if nl < 0 {
				break
			}
			var rec helperReport
			if err := json.Unmarshal(data[:nl], &rec); err != nil {
				t.Fatalf("decode helper report: %v", err)
			}
			out = append(out, rec)
			data = data[nl+1:]
		}
		return out
	}
}
