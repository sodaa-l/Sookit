package toolspages

import (
	"path/filepath"
	"testing"
)

func TestToolPageFileDropPriorityAndCleaning(t *testing.T) {
	video := filepath.Join("media", "clip.mp4")
	subtitle := filepath.Join("media", "sub.srt")
	quoted := func(p string) string { return "  \"" + p + "\"  " }

	burn := NewBurn(nil)
	burn.dropFocus = "subtitle"
	burn.handleDropFiles("", []string{quoted(subtitle), quoted(video)})
	if got := burn.subtitle.Peek(); got != subtitle {
		t.Fatalf("focused subtitle drop = %q, want %q", got, subtitle)
	}
	if got := burn.video.Peek(); got != "" {
		t.Fatalf("video filled by focused subtitle drop: %q", got)
	}
	burn.handleDropFiles("video", []string{quoted(video)})
	if got := burn.video.Peek(); got != video {
		t.Fatalf("explicit video target = %q, want %q", got, video)
	}
	burn.handleDropFiles("", []string{bad("x\ny")})
	if burn.errMsg.Peek() == "" {
		t.Fatal("invalid dropped path gave no readable error")
	}

	replace := NewReplace(nil)
	replace.dropFocus = "audio"
	audio := filepath.Join("media", "voice.flac")
	replace.handleDropFiles("", []string{quoted(audio)})
	if got := replace.audio.Peek(); got != audio {
		t.Fatalf("focused audio drop = %q, want %q", got, audio)
	}
	if got := replace.video.Peek(); got != "" {
		t.Fatalf("video filled by focused audio drop: %q", got)
	}

	// Extract page declares its video field as the page-wide drop target:
	// drops fill it regardless of focus on other fields (legacy _drop_target).
	extract := NewExtract(nil)
	extract.handleDropFiles([]string{quoted(video)})
	if got := extract.video.Peek(); got != video {
		t.Fatalf("extract _drop_target = %q, want %q", got, video)
	}
	extract.handleDropFiles([]string{bad("x\ny")})
	if extract.errMsg.Peek() == "" || extract.video.Peek() != video {
		t.Fatalf("invalid extract drop altered state: err=%q video=%q", extract.errMsg.Peek(), extract.video.Peek())
	}
}

func bad(s string) string { return s }
