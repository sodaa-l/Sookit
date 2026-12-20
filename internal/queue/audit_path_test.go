package queue

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeTaskIDRejectsPathTraversal(t *testing.T) {
	good := []string{"8da62936", "task_ID-01"}
	for _, id := range good {
		if !safeTaskID(id) {
			t.Errorf("safeTaskID(%q) = false, want true", id)
		}
	}
	bad := []string{"", ".", "..", "../escape", "a/b", "a\\b", "C:evil", "abc\x00def", "a.jpg", strings.Repeat("a", 65)}
	for _, id := range bad {
		if safeTaskID(id) {
			t.Errorf("safeTaskID(%q) = true, want false", id)
		}
	}
}

func TestIsSookitWorkspacePathRequiresAbsoluteULID(t *testing.T) {
	valid := filepath.Join(t.TempDir(), "._sookit_tmp_0123456789ABCDEFGHJKMNPQRS")
	if !isSookitWorkspacePath(valid) {
		t.Fatalf("generated-shape absolute workspace rejected: %q", valid)
	}
	for _, p := range []string{
		"", "relative/._sookit_tmp_0123456789ABCDEFGHJKMNPQRS", filepath.Join(t.TempDir(), "._sookit_tmp_short"), filepath.Join(t.TempDir(), "._sookit_tmp_0123456789ABCDEFGHJKMNPQRI"), filepath.Join(t.TempDir(), "._sookit_tmp_0123456789abcdefghjkmnpqrs"), filepath.Join(t.TempDir(), "other"),
	} {
		if isSookitWorkspacePath(p) {
			t.Errorf("isSookitWorkspacePath(%q) = true, want false", p)
		}
	}
}

func TestLoadCompletedSkipsUnsafeTaskID(t *testing.T) {
	dir := t.TempDir()
	data := `[{"task_id":"../escape","task_type":"ffmpeg","title":"bad","output_path":"","metadata":{}},{"task_id":"8da62936","task_type":"ffmpeg","title":"good","output_path":"C:/out.mkv","metadata":{}}]`
	if err := os.WriteFile(filepath.Join(dir, "completed_tasks.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Options{CompletedFile: filepath.Join(dir, "completed_tasks.json"), ActiveWorkspacesFile: filepath.Join(dir, "active_workspaces.json"), CoverDir: filepath.Join(dir, "covers"), DownloadsDir: dir})
	defer m.Close()
	for _, rec := range m.Completed() {
		if !safeTaskID(rec.TaskID) {
			t.Errorf("unsafe task id loaded: %q", rec.TaskID)
		}
	}
	if _, ok := m.Get("8da62936"); !ok {
		t.Errorf("valid legacy record missing after load")
	}
	if !strings.Contains(string(mustRead(t, filepath.Join(dir, "completed_tasks.json"))), "8da62936") {
		t.Errorf("valid record not persisted")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
