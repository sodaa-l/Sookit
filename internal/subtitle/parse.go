package subtitle

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type cue struct {
	start, end int64
	payload    string
}

var (
	timingRe          = regexp.MustCompile(`^(?P<start>(?:\d{2,}:)?\d{2}:\d{2}[.,]\d{3})\s+-->\s+(?P<end>(?:\d{2,}:)?\d{2}:\d{2}[.,]\d{3})(?:\s+.*)?$`)
	inlineTimestampRe = regexp.MustCompile(`<(?:\d{2,}:)?\d{2}:\d{2}\.\d{3}>`)
	blankBlockRe      = regexp.MustCompile(`\n[ \t]*\n`)
)

func readCues(path string) ([]cue, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("字幕文件不是有效 UTF-8")
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if strings.EqualFold(filepath.Ext(path), ".vtt") && headerHasCaptionsKind(text) {
		text = normalizeYouTubeVTT(text)
	}
	blocks := blankBlockRe.Split(strings.TrimSpace(text), -1)
	cues := []cue{}
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		if len(lines) == 1 && lines[0] == "" {
			continue
		}
		first := lines[0]
		if first == "WEBVTT" || first == "NOTE" || first == "STYLE" || first == "REGION" ||
			strings.HasPrefix(first, "WEBVTT ") || strings.HasPrefix(first, "WEBVTT\t") ||
			strings.HasPrefix(first, "NOTE ") || strings.HasPrefix(first, "NOTE\t") {
			continue
		}
		timingIndex := -1
		for i := 0; i < len(lines) && i < 2; i++ {
			if strings.Contains(lines[i], "-->") {
				timingIndex = i
				break
			}
		}
		if timingIndex < 0 {
			return nil, errors.New("字幕包含无法识别的段落")
		}
		match := timingRe.FindStringSubmatch(strings.TrimSpace(lines[timingIndex]))
		if match == nil {
			return nil, errors.New("字幕时间轴无效")
		}
		start, err := milliseconds(match[1])
		if err != nil {
			return nil, err
		}
		end, err := milliseconds(match[2])
		if err != nil {
			return nil, err
		}
		if end < start {
			return nil, errors.New("字幕结束时间早于开始时间")
		}
		payload := plainText(strings.Join(lines[timingIndex+1:], "\n"))
		if payload != "" {
			cues = append(cues, cue{start: start, end: end, payload: payload})
		}
	}
	if len(cues) == 0 {
		return nil, errors.New("字幕没有可导出的有效文本")
	}
	return cues, nil
}

func headerHasCaptionsKind(text string) bool {
	header := text
	if i := strings.Index(text, "\n\n"); i >= 0 {
		header = text[:i]
	}
	for _, line := range strings.Split(header, "\n") {
		if line == "Kind: captions" {
			return true
		}
	}
	return false
}

// normalizeYouTubeVTT keeps whitespace-only lines that YouTube places between
// a timing line and its cue text with that cue, while retaining a separator for
// an empty cue that precedes the next timing line.
func normalizeYouTubeVTT(text string) string {
	lines := strings.Split(text, "\n")
	normalized := make([]string, 0, len(lines))
	index := 0
	for index < len(lines) {
		line := lines[index]
		normalized = append(normalized, line)
		index++
		if !timingRe.MatchString(strings.TrimSpace(line)) {
			continue
		}
		blankEnd := index
		for blankEnd < len(lines) && strings.TrimSpace(lines[blankEnd]) == "" {
			blankEnd++
		}
		if blankEnd == index {
			continue
		}
		nextIsCue := (blankEnd < len(lines) && timingRe.MatchString(strings.TrimSpace(lines[blankEnd]))) ||
			(blankEnd+1 < len(lines) && timingRe.MatchString(strings.TrimSpace(lines[blankEnd+1])))
		if nextIsCue {
			normalized = append(normalized, "")
		}
		index = blankEnd
	}
	return strings.Join(normalized, "\n")
}

func milliseconds(timestamp string) (int64, error) {
	parts := strings.Split(strings.ReplaceAll(timestamp, ",", "."), ":")
	if len(parts) == 2 {
		parts = []string{"0", parts[0], parts[1]}
	}
	if len(parts) != 3 {
		return 0, errors.New("字幕时间轴无效")
	}
	secondsParts := strings.SplitN(parts[2], ".", 2)
	if len(secondsParts) != 2 {
		return 0, errors.New("字幕时间轴无效")
	}
	hours, err1 := strconv.ParseInt(parts[0], 10, 64)
	minutes, err2 := strconv.ParseInt(parts[1], 10, 64)
	seconds, err3 := strconv.ParseInt(secondsParts[0], 10, 64)
	millis, err4 := strconv.ParseInt(secondsParts[1], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || minutes >= 60 || seconds >= 60 {
		return 0, errors.New("字幕时间轴无效")
	}
	return ((hours*60+minutes)*60+seconds)*1000 + millis, nil
}

func plainText(text string) string {
	text = inlineTimestampRe.ReplaceAllString(text, "")
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] != 60 { // <
			j := strings.IndexByte(text[i:], 60)
			var chunk string
			if j < 0 {
				chunk = text[i:]
				i = len(text)
			} else {
				chunk = text[i : i+j]
				i += j
			}
			b.WriteString(html.UnescapeString(chunk))
			continue
		}
		rest := text[i:]
		if strings.HasPrefix(rest, "<!--") {
			if end := strings.Index(rest[4:], "-->"); end >= 0 {
				i += 4 + end + 3
			} else {
				i = len(text)
			}
			continue
		}
		if strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?") {
			if end := strings.IndexByte(rest, 62); end >= 0 {
				i += end + 1
			} else {
				i = len(text)
			}
			continue
		}
		j := i + 1
		closing := false
		if j < len(text) && text[j] == 47 { // /
			closing = true
			j++
		}
		if j < len(text) && isASCIIAlpha(text[j]) {
			nameStart := j
			for j < len(text) && !isTagNameStop(text[j]) {
				j++
			}
			name := strings.ToLower(text[nameStart:j])
			end, ok := tagEnd(text, j)
			if !ok {
				b.WriteString("<")
				i++
				continue
			}
			if !closing && name == "br" {
				b.WriteByte(10)
			}
			i = end
			continue
		}
		b.WriteString("<")
		i++
	}
	return strings.TrimSpace(b.String())
}

func isASCIIAlpha(b byte) bool {
	return (b >= 65 && b <= 90) || (b >= 97 && b <= 122)
}

func isTagNameStop(b byte) bool {
	return strings.ContainsRune(" \t\n\r\f/>\x00", rune(b))
}

func tagEnd(text string, j int) (int, bool) {
	var quote byte
	for ; j < len(text); j++ {
		c := text[j]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == 34 || c == 39 { // " or '
			quote = c
			continue
		}
		if c == 62 { // >
			return j + 1, true
		}
	}
	return 0, false
}

func formatTimestamp(ms int64, separator byte) string {
	seconds := ms / 1000
	millis := ms % 1000
	minutes := seconds / 60
	seconds %= 60
	hours := minutes / 60
	minutes %= 60
	return fmt.Sprintf("%02d:%02d:%02d%c%03d", hours, minutes, seconds, separator, millis)
}

func escapePayload(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
