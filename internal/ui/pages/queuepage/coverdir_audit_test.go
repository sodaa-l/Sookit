package queuepage

import (
	"path/filepath"
	"testing"

	"sookit/internal/app"
)

func TestCoverPathUsesAppCoverDir(t *testing.T) {
	p := &Page{a: &app.App{DataDir: filepath.Join(t.TempDir(), "roaming"), CoverDir: filepath.Join(t.TempDir(), "local-covers")}}
	got := p.coverPath("abc12345")
	want := filepath.Join(p.a.CoverDir, "abc12345.jpg")
	if got != want {
		t.Fatalf("coverPath = %q, want %q (must follow queue Manager CoverDir, not DataDir/covers)", got, want)
	}
	if p.coverPath("") != "" {
		t.Fatal("empty id must yield empty cover path")
	}
}
