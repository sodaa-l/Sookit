package sniff

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestManualRealSniff is an opt-in network smoke test; the default unit test
// run skips it so CI never depends on yt-dlp or YouTube reachability.
func TestManualRealSniff(t *testing.T) {
	if os.Getenv("SOOKIT_MANUAL_SNIFF") != "1" {
		t.Skip("set SOOKIT_MANUAL_SNIFF=1 to run the real yt-dlp smoke test")
	}
	if FindYTDLP(nil) == "" {
		t.Skip("no yt-dlp on this machine")
	}
	url := os.Getenv("SOOKIT_MANUAL_SNIFF_URL")
	if url == "" {
		url = "https://www.youtube.com/watch?v=jNQXAC9IVRw"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	info, err := Sniff(ctx, url, nil)
	if err != nil {
		t.Fatalf("real Sniff: %v", err)
	}
	t.Logf("title=%q id=%q formats=%d thumbs=%d subtitles=%d auto=%d", info.Title, info.ID, len(info.Formats), len(info.Thumbnails), len(info.Subtitles), len(info.AutomaticCaptions))
	if info.Title == "" || len(info.Formats) == 0 {
		t.Fatalf("unexpected empty info: %+v", info)
	}
	v := BuildViewOptions(info)
	t.Logf("video options=%d audio options=%d", len(v.Video), len(v.Audio))
	for i, o := range v.Video {
		if i >= 3 {
			break
		}
		t.Logf("video: %s | %s | %s", o.Title, o.Subtitle, o.Spec)
	}
	for i, o := range v.Audio {
		if i >= 2 {
			break
		}
		t.Logf("audio: %s | %s | %s", o.Title, o.Subtitle, o.Spec)
	}
	if d, ok := v.DefaultOption(); ok {
		t.Logf("default: kind=%s title=%s spec=%s", d.Kind, d.Title, d.Spec)
	}

	ch, err := SniffChannel(ctx, url, nil)
	if err != nil {
		t.Logf("real SniffChannel on a single video (expected failure): %v", err)
	} else {
		t.Logf("channel title=%q videos=%d", ch.Title, len(ch.Videos))
	}
	ls, err := CheckLiveStatus(ctx, url, nil)
	if err != nil {
		t.Logf("real CheckLiveStatus failed: %v", err)
	} else {
		t.Logf("live_status=%q title=%q channel=%q is_live=%v", ls.LiveStatus, ls.Title, ls.Channel, ls.IsLive)
	}
}
