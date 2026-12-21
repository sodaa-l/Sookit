package monitorpage

import (
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"sookit/internal/sniff"
)

const (
	interval30 = "30 秒"
	interval60 = "60 秒"

	statusChecking    = "检测中"
	statusWaiting     = "等待中"
	statusLive        = "直播中"
	statusDownloading = "下载中"
	statusCompleted   = "已完成"
	statusFailed      = "失败"
	statusCancelled   = "已取消"
	statusRetry       = "等待重试"
)

// isChannelURL mirrors the legacy check: a path segment starting with '@' or
// a channel / c / user segment marks a channel listing.
func isChannelURL(raw string) bool {
	v := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.IndexAny(v, "?#"); i >= 0 {
		v = v[:i]
	}
	for _, part := range strings.Split(v, "/") {
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "@") {
			return true
		}
		switch part {
		case "channel", "c", "user":
			return true
		}
	}
	return false
}

func formatDuration(seconds float64) string {
	if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return ""
	}
	total := int(seconds)
	h := total / 3600
	m := (total % 3600) / 60
	sec := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%02d:%02d", m, sec)
}

func formatScheduled(unix float64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(int64(unix), 0).Format("2006-01-02 15:04")
}

// countdownText is the legacy waiting text: minutes (rounded up) while more
// than a minute remains, whole seconds otherwise.
func countdownText(remainingSeconds float64) string {
	if remainingSeconds < 0 {
		remainingSeconds = 0
	}
	if remainingSeconds > 60 {
		return fmt.Sprintf("等待中（剩余 %d 分钟）", int(math.Ceil(remainingSeconds/60)))
	}
	return fmt.Sprintf("等待中（剩余 %d 秒）", int(remainingSeconds))
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// statusColors maps a badge status to its foreground and tinted background.
func statusColors(kind string) (fg, bg s.Color) {
	switch kind {
	case statusLive:
		return s.Palette.Danger, s.Palette.Danger.Alpha(0.14)
	case statusDownloading:
		return s.Palette.Accent, s.Palette.Accent.Alpha(0.14)
	case statusCompleted:
		return s.Palette.Success, s.Palette.Success.Alpha(0.14)
	case statusFailed:
		return s.Palette.Danger, s.Palette.Danger.Alpha(0.14)
	case statusWaiting:
		return s.Palette.Warning, s.Palette.Warning.Alpha(0.18)
	case statusCancelled:
		return s.Palette.TextMuted, s.Palette.Border.Alpha(0.55)
	default:
		return s.Palette.TextMuted, s.Palette.Border.Alpha(0.55)
	}
}

// applyLiveInfo folds the metadata returned by CheckLive into the card. Empty
// fields keep the previous value so a partial channel listing title survives.
func applyLiveInfo(st *CardState, info *sniff.LiveStatus) {
	if st == nil || info == nil {
		return
	}
	if title := strings.TrimSpace(info.Title); title != "" {
		st.Title = title
	}
	if channel := strings.TrimSpace(info.Channel); channel != "" {
		st.Channel = channel
	}
	if info.Duration != nil && *info.Duration > 0 {
		st.Duration = *info.Duration
	}
	if info.ScheduledStartTime != nil {
		st.Scheduled = *info.ScheduledStartTime
	}
}
