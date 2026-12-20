package queue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const legacyCompletedJSON = `[
  {
    "task_id": "8da62936",
    "task_type": "ytdlp",
    "title": "【初コラボ】テスト <tag>&",
    "output_path": "E:\\Music\\BEMA\\直播\\260624\\video.mp4",
    "metadata": {
      "title": "【初コラボ】テスト <tag>&",
      "channel": "BEMA",
      "duration": 3514,
      "cover_url": "https://i.ytimg.com/vi/sWa2cz4hxTY/maxresdefault.jpg",
      "out_dir": "E:\\Music\\BEMA\\直播\\260624",
      "custom_nested": {"keep": true, "big": 9007199254740993},
      "未知字段": ["值", 2]
    },
    "legacy_extra": {"z": [1, 2, 3], "note": "保留"}
  },
  {
    "task_id": "d069ea6d",
    "task_type": "ffmpeg",
    "title": "字幕烧录 - RARA_终2",
    "output_path": "",
    "metadata": {
      "filename": "RARA_终2",
      "out": "E:/Music/BEMA/直播/260624/final\\RARA_终2_sub.mkv",
      "video": "E:/Music/BEMA/直播/260624/RARA_终2.mp4"
    }
  }
]`

func readRawCompleted(t *testing.T, path string) ([]map[string]json.RawMessage, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read completed file: %v", err)
	}
	var recs []map[string]json.RawMessage
	if err := json.Unmarshal(data, &recs); err != nil {
		t.Fatalf("completed file is not a JSON array of objects: %v\n%s", err, data)
	}
	return recs, data
}

func decodeRawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("decode string %s: %v", raw, err)
	}
	return s
}

func TestCompletedTasksLegacyLoadPreserveUnknownAndCover(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	completedFile := filepath.Join(dataDir, "completed_tasks.json")
	workspacesFile := filepath.Join(dataDir, "active_workspaces.json")
	covers := filepath.Join(base, "covers")
	downloads := filepath.Join(base, "downloads")
	_ = os.MkdirAll(downloads, 0o755)
	if err := os.WriteFile(completedFile, []byte(legacyCompletedJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	coverBytes := []byte("fake-jpeg-cover-bytes")
	if err := os.MkdirAll(covers, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(covers, "8da62936.jpg"), coverBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(Options{MaxConcurrent: 1, CompletedFile: completedFile, ActiveWorkspacesFile: workspacesFile, CoverDir: covers, DownloadsDir: downloads})
	t.Cleanup(func() { _ = m.Close() })
	completed := m.Completed()
	if len(completed) != 2 {
		t.Fatalf("loaded completed = %d, want 2", len(completed))
	}
	first := completed[0]
	if first.TaskID != "8da62936" || first.TaskType != TaskTypeYTDLP || first.Title != "【初コラボ】テスト <tag>&" {
		t.Errorf("first record fields = %+v", first)
	}
	if first.Status != TaskStatusCompleted || first.Progress != 100 || first.Speed != "" || first.ETA != "" {
		t.Errorf("loaded status fields = %+v", first)
	}
	wantPath := `E:\Music\BEMA\直播\260624\video.mp4`
	if first.OutputPath != wantPath {
		t.Errorf("output_path = %q, want %q", first.OutputPath, wantPath)
	}
	if first.Channel != "BEMA" || first.Duration != 3514 || first.CoverURL != "https://i.ytimg.com/vi/sWa2cz4hxTY/maxresdefault.jpg" {
		t.Errorf("derived fields = channel %q duration %v cover %q", first.Channel, first.Duration, first.CoverURL)
	}
	gotCover, ok := first.Metadata["cover_data"].([]byte)
	if !ok || !bytes.Equal(gotCover, coverBytes) {
		t.Errorf("cover_data loaded = %v, want %q", first.Metadata["cover_data"], coverBytes)
	}
	nested, ok := first.Metadata["custom_nested"].(map[string]any)
	if !ok || nested["keep"] != true || fmt.Sprint(nested["big"]) != "9007199254740993" {
		t.Errorf("custom_nested = %#v (want json.Number preserving big int)", first.Metadata["custom_nested"])
	}
	if _, ok := first.Metadata["未知字段"]; !ok {
		t.Error("unknown metadata key was dropped on load")
	}

	second := completed[1]
	if second.TaskID != "d069ea6d" || second.TaskType != TaskTypeFFMPEG {
		t.Errorf("second record = %+v", second)
	}
	wantFallback := `E:/Music/BEMA/直播/260624/final\RARA_终2_sub.mkv`
	if second.OutputPath != wantFallback {
		t.Errorf("empty output_path fallback = %q, want %q", second.OutputPath, wantFallback)
	}

	// Update a completed task's cover: this triggers a full save and must keep
	// the unknown top-level field, unknown metadata keys and big integer.
	if !m.UpdateCoverURL("8da62936", " https://example.test/new-cover.jpg ") {
		t.Fatal("UpdateCoverURL(completed) = false, want true")
	}
	if m.UpdateCoverURL("8da62936", "https://example.test/new-cover.jpg") {
		t.Fatal("UpdateCoverURL with unchanged URL = true, want false")
	}
	if m.UpdateCoverURL("8da62936", "   ") {
		t.Fatal("UpdateCoverURL with blank URL = true, want false")
	}
	if m.UpdateCoverURL("missing", "https://example.test/x.jpg") {
		t.Fatal("UpdateCoverURL(unknown) = true, want false")
	}

	recs, data := readRawCompleted(t, completedFile)
	if len(recs) != 2 {
		t.Fatalf("raw completed len = %d, want 2", len(recs))
	}
	if len(recs[0]) != 6 {
		t.Errorf("first raw record keys = %v, want 5 legacy + legacy_extra", recs[0])
	}
	for _, key := range []string{"task_id", "task_type", "title", "output_path", "metadata"} {
		if _, ok := recs[0][key]; !ok {
			t.Errorf("legacy field %q missing from saved record", key)
		}
	}
	if _, ok := recs[0]["legacy_extra"]; !ok {
		t.Error("unknown top-level field legacy_extra dropped on save")
	}
	var extra any
	if err := json.Unmarshal(recs[0]["legacy_extra"], &extra); err != nil {
		t.Fatalf("decode legacy_extra: %v", err)
	}
	wantExtra := map[string]any{"z": []any{float64(1), float64(2), float64(3)}, "note": "保留"}
	if !reflect.DeepEqual(extra, wantExtra) {
		t.Errorf("legacy_extra = %#v, want %#v", extra, wantExtra)
	}
	var meta map[string]any
	if err := json.Unmarshal(recs[0]["metadata"], &meta); err != nil {
		t.Fatalf("decode first metadata: %v", err)
	}
	if _, exists := meta["cover_data"]; exists {
		t.Error("cover_data binary must not be written into completed_tasks.json")
	}
	if _, exists := meta["custom_nested"]; !exists {
		t.Error("unknown metadata key custom_nested dropped on save")
	}
	if _, exists := meta["未知字段"]; !exists {
		t.Error("unknown metadata key 未知字段 dropped on save")
	}
	if meta["cover_url"] != "https://example.test/new-cover.jpg" {
		t.Errorf("saved cover_url = %v, want updated value", meta["cover_url"])
	}
	if !strings.Contains(string(data), "9007199254740993") {
		t.Error("big integer precision was lost in metadata")
	}
	if !strings.Contains(string(data), "初コラボ") || !strings.Contains(string(data), "<tag>&") {
		t.Error("unicode/HTML characters should remain readable (ensure_ascii=False-like output)")
	}
	if bytes.Contains(data, []byte(`\u521d`)) {
		t.Error("unicode text was escaped as \\u... unexpectedly")
	}
	if b, err := os.ReadFile(filepath.Join(covers, "8da62936.jpg")); err != nil || !bytes.Equal(b, coverBytes) {
		t.Errorf("cover cache file was lost/changed: %v %q", err, b)
	}

	// Completing a new task appends to the same legacy-shaped file and keeps
	// all old unknown fields intact.
	c := collectEvents(m)
	defer c.stop()
	newOut := filepath.Join(base, "new-output.mp4")
	newSnap, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "new task", Executor: func(ctx *TaskContext) error {
		ctx.SetOutputs([]string{newOut})
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	waitCompletedEvent(t, c, newSnap.TaskID)
	recs, data = readRawCompleted(t, completedFile)
	if len(recs) != 3 {
		t.Fatalf("raw completed len after new task = %d, want 3", len(recs))
	}
	if _, ok := recs[0]["legacy_extra"]; !ok {
		t.Error("legacy_extra dropped when appending a new completed task")
	}
	if decodeRawString(t, recs[2]["task_id"]) != newSnap.TaskID {
		t.Errorf("third record task_id = %s, want %s", recs[2]["task_id"], newSnap.TaskID)
	}
	if len(recs[2]) != 5 {
		t.Errorf("new record keys = %v, want exactly the five legacy fields", recs[2])
	}
	if decodeRawString(t, recs[2]["output_path"]) != newOut {
		t.Errorf("new record output_path = %q, want %q", recs[2]["output_path"], newOut)
	}
	if !strings.Contains(string(data), "【初コラボ】テスト <tag>&") {
		t.Error("old title lost or escaped after append")
	}

	entries, _ := os.ReadDir(dataDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".completed_tasks") || strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary atomic-write file left behind: %s", e.Name())
		}
	}

	// Removing the new completed task rewrites the file and keeps old data.
	if !m.RemoveCompleted(newSnap.TaskID) {
		t.Fatal("RemoveCompleted(new) = false")
	}
	if m.RemoveCompleted(newSnap.TaskID) {
		t.Fatal("second RemoveCompleted(new) = true")
	}
	recs, _ = readRawCompleted(t, completedFile)
	if len(recs) != 2 {
		t.Fatalf("raw completed len after remove = %d, want 2", len(recs))
	}
	if _, ok := recs[0]["legacy_extra"]; !ok {
		t.Error("legacy_extra lost after removing another completed task")
	}
}

func TestCompletedFileCorruptBacksUpAndRecovers(t *testing.T) {
	base := t.TempDir()
	completedFile := filepath.Join(base, "data", "completed_tasks.json")
	if err := os.MkdirAll(filepath.Dir(completedFile), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := []byte("{this is not valid json")
	if err := os.WriteFile(completedFile, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Options{MaxConcurrent: 1, CompletedFile: completedFile, ActiveWorkspacesFile: filepath.Join(base, "data", "active_workspaces.json"), CoverDir: filepath.Join(base, "covers"), DownloadsDir: filepath.Join(base, "downloads")})
	t.Cleanup(func() { _ = m.Close() })
	if len(m.Completed()) != 0 {
		t.Errorf("corrupt file should load as empty, got %d", len(m.Completed()))
	}
	bak, err := os.ReadFile(completedFile + ".bak")
	if err != nil || !bytes.Equal(bak, broken) {
		t.Errorf("corrupt completed file backup = %q, err=%v; want original bytes", bak, err)
	}
	c := collectEvents(m)
	defer c.stop()
	snap, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "after-corrupt", Executor: func(ctx *TaskContext) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	waitCompletedEvent(t, c, snap.TaskID)
	recs, _ := readRawCompleted(t, completedFile)
	if len(recs) != 1 {
		t.Errorf("new completed file len = %d, want 1", len(recs))
	}
	if b, _ := os.ReadFile(completedFile + ".bak"); !bytes.Equal(b, broken) {
		t.Error("backup was overwritten after saving new completed file")
	}
}

func TestConcurrentCompletionsPersistAll(t *testing.T) {
	m, p := newTestManager(t, 4)
	c := collectEvents(m)
	defer c.stop()
	outDir := t.TempDir()
	const n = 24
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		idx := i
		snap, err := m.AddTask(TaskSpec{
			TaskType: TaskTypeFFMPEG,
			Title:    fmt.Sprintf("concurrent-%d", idx),
			Executor: func(ctx *TaskContext) error {
				ctx.Log(fmt.Sprintf("noise line %d", idx))
				ctx.SetProgress(float64(idx%100), "running")
				ctx.SetOutputs([]string{filepath.Join(outDir, fmt.Sprintf("out_%d.mp4", idx))})
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, snap.TaskID)
	}
	waitFor(t, 15*time.Second, "all concurrent tasks completed", func() bool {
		return len(m.Completed()) == n && len(m.Active()) == 0
	})
	completed := m.Completed()
	if len(completed) != n {
		t.Fatalf("completed len = %d, want %d", len(completed), n)
	}
	seen := map[string]bool{}
	for _, s := range completed {
		if s.Status != TaskStatusCompleted || s.Progress != 100 {
			t.Errorf("completed snapshot wrong: %+v", s)
		}
		if seen[s.TaskID] {
			t.Errorf("duplicate completed task id %s", s.TaskID)
		}
		seen[s.TaskID] = true
	}
	recs, _ := readRawCompleted(t, p.Completed)
	if len(recs) != n {
		t.Errorf("persisted completed records = %d, want %d", len(recs), n)
	}
	if len(seen) != n {
		t.Errorf("unique completed ids = %d, want %d", len(seen), n)
	}
	entries, _ := os.ReadDir(filepath.Dir(p.Completed))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover temp file: %s", e.Name())
		}
	}
}
