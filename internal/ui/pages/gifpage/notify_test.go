package gifpage

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sookit/internal/sniff"
)

type notifyCapture struct {
	title string
	body  string
	click func()
}

// captureGifNotifications installs the page-side Notify hook used by tests
// (the production hook is the desktop notifier, which applies the toast switch
// and the window-focus gate).
func captureGifNotifications(h *harness) <-chan notifyCapture {
	ch := make(chan notifyCapture, 8)
	h.a.Hooks.Notify = func(title, body string, onClick func()) {
		ch <- notifyCapture{title: title, body: body, click: onClick}
	}
	return ch
}

func (h *harness) nextNotification(ch <-chan notifyCapture) notifyCapture {
	h.t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		h.tt.Advance(20 * time.Millisecond)
		select {
		case n := <-ch:
			return n
		default:
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for notification; texts=%q", h.tt.Texts())
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func (h *harness) expectNoNotification(ch <-chan notifyCapture, frames int) {
	h.t.Helper()
	for i := 0; i < frames; i++ {
		h.tt.Advance(20 * time.Millisecond)
		select {
		case n := <-ch:
			h.t.Fatalf("unexpected notification: title=%q body=%q", n.title, n.body)
		default:
		}
		time.Sleep(time.Millisecond)
	}
}

func TestParseSuccessNotificationCountsAndRoutesToGif(t *testing.T) {
	h := newHarness(t)
	notes := captureGifNotifications(h)
	var routed []string
	h.a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }

	h.parseFixture()
	n := h.nextNotification(notes)
	if n.title != "解析成功" {
		t.Fatalf("notification title = %q, want 解析成功", n.title)
	}
	if want := "测试推文\n共解析到 2 个动图、1 个视频"; n.body != want {
		t.Fatalf("notification body = %q, want %q", n.body, want)
	}
	if n.click == nil {
		t.Fatal("parse success notification has no click handler")
	}
	n.click()
	if len(routed) != 1 || routed[0] != "gif" {
		t.Fatalf("notification click routed to %v, want [gif]", routed)
	}
	h.expectNoNotification(notes, 5)
}

func TestParseSuccessNotificationWithoutVideos(t *testing.T) {
	h := newHarness(t)
	notes := captureGifNotifications(h)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return &sniff.GifItems{
			Title: "纯动图",
			Items: []sniff.GifItem{{Index: 1, Kind: "gif", URL: "https://video.example/a.mp4"}},
		}, nil
	})
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	h.waitFor("one gif card", func() bool { return len(h.p.cards.Peek()) == 1 })
	n := h.nextNotification(notes)
	if n.title != "解析成功" || n.body != "纯动图\n共解析到 1 个动图" {
		t.Fatalf("gif-only notification = %q / %q", n.title, n.body)
	}
}

func TestParseNoItemsNotification(t *testing.T) {
	h := newHarness(t)
	notes := captureGifNotifications(h)
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return &sniff.GifItems{Title: "只有图片"}, nil
	})
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	n := h.nextNotification(notes)
	if n.title != "未找到动图" {
		t.Fatalf("empty notification title = %q", n.title)
	}
	if want := "只有图片\n该链接没有动图或视频（推文只含图片）"; n.body != want {
		t.Fatalf("empty notification body = %q, want %q", n.body, want)
	}
	if n.click == nil {
		t.Fatal("empty-result notification has no click handler")
	}
	// With no tweet title the legacy notice falls back to the parsed URL.
	h2 := newHarness(t)
	notes2 := captureGifNotifications(h2)
	h2.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		return &sniff.GifItems{}, nil
	})
	h2.typeInto("动图链接输入", testURL)
	h2.click("解析")
	n2 := h2.nextNotification(notes2)
	if n2.body != testURL+"\n该链接没有动图或视频（推文只含图片）" {
		t.Fatalf("untitled empty notification body = %q", n2.body)
	}
}

func TestParseFailureNotificationVariants(t *testing.T) {
	long := strings.Repeat("错", 260)
	cases := []struct {
		name   string
		err    error
		detail string
	}{
		{name: "error", err: errors.New("网络错误"), detail: "网络错误"},
		{name: "timeout", err: context.DeadlineExceeded, detail: "解析超时，请稍后重试"},
		{name: "truncated", err: errors.New(long), detail: strings.Repeat("错", 200) + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			notes := captureGifNotifications(h)
			h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
				return nil, tc.err
			})
			h.typeInto("动图链接输入", testURL)
			h.click("解析")
			n := h.nextNotification(notes)
			if n.title != "解析失败" {
				t.Fatalf("failure notification title = %q", n.title)
			}
			if want := testURL + "\n" + tc.detail; n.body != want {
				t.Fatalf("failure notification body = %q, want %q", n.body, want)
			}
			if n.click == nil {
				t.Fatal("failure notification has no click handler")
			}
		})
	}
}

func TestSupersededParseDoesNotNotifyOldResult(t *testing.T) {
	h := newHarness(t)
	notes := captureGifNotifications(h)
	var calls atomic.Int32
	firstStarted := make(chan struct{})
	oldReturned := make(chan struct{})
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		if calls.Add(1) == 1 {
			close(firstStarted)
			<-ctx.Done()
			close(oldReturned)
			return nil, ctx.Err()
		}
		return fixtureResult(), nil
	})
	if _, err := h.p.ParseFromBrowser(testURL); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("first parse did not start")
	}
	// Browser direct push supersedes the in-flight parse (gen bump + cancel).
	if _, err := h.p.ParseFromBrowser(testURL); err != nil {
		t.Fatal(err)
	}
	h.waitFor("second parse cards", func() bool { return len(h.p.cards.Peek()) == 3 })
	n := h.nextNotification(notes)
	if n.title != "解析成功" || !strings.HasPrefix(n.body, "测试推文\n") {
		t.Fatalf("second parse notification = %q / %q", n.title, n.body)
	}
	select {
	case <-oldReturned:
	case <-time.After(3 * time.Second):
		t.Fatal("superseded parse did not observe cancellation")
	}
	h.expectNoNotification(notes, 30)
}

func TestStopCancelsParseWithoutNotification(t *testing.T) {
	h := newHarness(t)
	notes := captureGifNotifications(h)
	started := make(chan struct{})
	returned := make(chan struct{})
	h.setFetch(func(ctx context.Context, url string) (*sniff.GifItems, error) {
		close(started)
		<-ctx.Done()
		close(returned)
		return nil, ctx.Err()
	})
	h.typeInto("动图链接输入", testURL)
	h.click("解析")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("parse did not start")
	}
	h.p.Stop()
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("parse did not observe Stop cancellation")
	}
	h.expectNoNotification(notes, 30)
}
