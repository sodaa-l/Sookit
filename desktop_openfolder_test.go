package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenFolderCommandShowsExplorerWindow(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "成片 1.mp4")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "不存在")
	cases := []struct {
		name    string
		path    string
		wantArg string
	}{
		{name: "folder opens itself", path: dir, wantArg: filepath.Clean(dir)},
		{name: "file selects in parent", path: file, wantArg: "/select," + filepath.Clean(file)},
		{name: "missing path falls back to opening it", path: missing, wantArg: filepath.Clean(missing)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := openFolderCommand(tc.path)
			if cmd.Path != "explorer.exe" {
				t.Fatalf("Path = %q, want explorer.exe", cmd.Path)
			}
			if !cmd.ShowWindow {
				t.Error("ShowWindow = false: hidden Explorer launch creates an invisible folder window")
			}
			if len(cmd.Args) != 1 || cmd.Args[0] != tc.wantArg {
				t.Fatalf("Args = %q, want [%q]", cmd.Args, tc.wantArg)
			}
		})
	}
}
