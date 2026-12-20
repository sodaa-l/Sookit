package sniffpage

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"sookit/internal/sniff"
)

func slicesEqual[T comparable](a, b []T) bool { return slices.Equal(a, b) }

func viewOptionsEqual(a, b sniff.ViewOptions) bool {
	return slices.Equal(a.Video, b.Video) && slices.Equal(a.Audio, b.Audio)
}

// formatDuration mirrors the legacy format_duration: HH:MM:SS, empty input
// reports 未知 in the page meta line.
func formatDuration(seconds float64) string {
	if seconds <= 0 {
		return "未知"
	}
	total := int(seconds)
	h := total / 3600
	m := (total % 3600) / 60
	sec := total % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, sec)
}

func displayChannel(info *sniff.Info) string {
	if info != nil && strings.TrimSpace(info.Channel) != "" {
		return info.Channel
	}
	return "未知"
}

// optionColumns is the base column rule for one default-view group: up to
// three options sit in one full row (the common case for X/YouTube videos),
// four options prefer a balanced 2x2 grid, and larger groups use three
// columns. The video and audio groups then share the larger of their two
// rule values through sharedOptionColumns, so both groups align on the same
// column tracks.
func optionColumns(n int) int {
	switch {
	case n <= 0:
		return 0
	case n <= 3:
		return n
	case n == 4:
		return 2
	default:
		return 3
	}
}

// sharedOptionColumns returns the single column count used by both the video
// and audio groups: the larger of their individual optionColumns rules.
// Example: four videos (2x2 rule) with three audio options (3-column rule)
// render both groups on three column tracks.
func sharedOptionColumns(videoCount, audioCount int) int {
	return max(optionColumns(videoCount), optionColumns(audioCount))
}

// buildOptionRows groups one default-view kind into rows using the caller's
// shared column count. Every row (including a partial last row) keeps those
// tracks, so a group with five options on three columns renders 3 + 2 with
// both cards of the last row exactly as wide as a top-row card.
func buildOptionRows(kind string, opts []sniff.ViewOption, cols int) []optionRow {
	if len(opts) == 0 || cols <= 0 {
		return nil
	}
	rows := make([]optionRow, 0, (len(opts)+cols-1)/cols)
	for i := 0; i < len(opts); i += cols {
		end := i + cols
		if end > len(opts) {
			end = len(opts)
		}
		cells := make([]optionCell, 0, end-i)
		for j := i; j < end; j++ {
			cells = append(cells, optionCell{Kind: kind, Index: j, Opt: opts[j]})
		}
		rows = append(rows, optionRow{Cells: cells, Cols: cols})
	}
	return rows
}

var (
	resolutionRe  = regexp.MustCompile(`(\d+)\s*x\s*(\d+)`)
	progressiveRe = regexp.MustCompile(`(\d+)\s*p`)
	kiloRe        = regexp.MustCompile(`(\d+)\s*k`)
	firstNumberRe = regexp.MustCompile(`(\d+)`)
)

// parseQualityValue mirrors the legacy _parse_quality_value helper used for
// table sorting.
func parseQualityValue(q string) int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return 0
	}
	if m := resolutionRe.FindStringSubmatch(q); m != nil {
		v, _ := strconv.Atoi(m[2])
		return v
	}
	if m := progressiveRe.FindStringSubmatch(q); m != nil {
		v, _ := strconv.Atoi(m[1])
		return v
	}
	if m := kiloRe.FindStringSubmatch(q); m != nil {
		v, _ := strconv.Atoi(m[1])
		if v <= 16 {
			return v * 540
		}
		return v
	}
	if m := firstNumberRe.FindStringSubmatch(q); m != nil {
		v, _ := strconv.Atoi(m[1])
		return v
	}
	return 0
}

func formatCategory(f sniff.Format) int {
	switch f.Type {
	case sniff.TypeVideoAudio:
		return 0
	case sniff.TypeAudioOnly:
		return 1
	case sniff.TypeVideoOnly:
		return 2
	default:
		return 3
	}
}

// sortFormats mirrors the legacy table order: combined video+audio first, then
// audio-only, then video-only, then other; within a category by quality value
// descending. The input slice is never modified.
func sortFormats(formats []sniff.Format) []sniff.Format {
	out := append([]sniff.Format(nil), formats...)
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := formatCategory(out[i]), formatCategory(out[j])
		if ci != cj {
			return ci < cj
		}
		return parseQualityValue(out[i].Quality) > parseQualityValue(out[j].Quality)
	})
	return out
}

func codecDisplay(f sniff.Format) string {
	var codec string
	switch f.Type {
	case sniff.TypeAudioOnly:
		codec = f.ACodec
	case sniff.TypeVideoAudio:
		if f.VCodec != "" && f.ACodec != "" {
			codec = f.VCodec + "+" + f.ACodec
		} else if f.VCodec != "" {
			codec = f.VCodec
		} else {
			codec = f.ACodec
		}
	case sniff.TypeOther:
		return ""
	default:
		codec = f.VCodec
	}
	if codec == "" {
		return "未知"
	}
	return codec
}

func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	return string(r[:limit]) + "…"
}

func sanitizeFileBase(title string) string {
	var b strings.Builder
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" _-.,()[]", r) {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if runes := []rune(out); len(runes) > 120 {
		out = strings.TrimSpace(string(runes[:120]))
	}
	return out
}

func coverExtension(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err == nil {
		ext := strings.ToLower(filepath.Ext(u.Path))
		switch ext {
		case ".jpg", ".jpeg", ".png", ".webp", ".avif":
			return ext
		}
	}
	return ".jpg"
}

func coverBaseName(info *sniff.Info, rawURL string) string {
	if info != nil {
		if base := sanitizeFileBase(info.Title); base != "" {
			return base
		}
	}
	if id := sniff.ExtractYouTubeID(rawURL); id != "" {
		return id
	}
	return "cover"
}

// coverLabels builds the resolution dropdown labels, matching the legacy
// wording: "宽x高 (id)" when sizes are known, otherwise 最佳分辨率/备选分辨率 N.
// Labels are made unique because ui.Select stores the chosen label as value.
func coverLabels(thumbs []sniff.Thumbnail) []string {
	out := make([]string, 0, len(thumbs))
	seen := map[string]int{}
	for i, t := range thumbs {
		var label string
		switch {
		case t.Width > 0 && t.Height > 0:
			if t.ID != "" && !allDigits(t.ID) {
				label = fmt.Sprintf("%dx%d (%s)", t.Width, t.Height, t.ID)
			} else {
				label = fmt.Sprintf("%dx%d", t.Width, t.Height)
			}
		case i == 0:
			label = "最佳分辨率"
		default:
			label = fmt.Sprintf("备选分辨率 %d", i+1)
		}
		seen[label]++
		if n := seen[label]; n > 1 {
			label = fmt.Sprintf("%s #%d", label, n)
		}
		out = append(out, label)
	}
	return out
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func logTimestamp() string { return time.Now().Format("15:04:05") }
