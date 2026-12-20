package download

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Progress is the state carried by one yt-dlp/aria2c progress line.
//
// ETA is "" when the line has no usable ETA (including `ETA Unknown` and
// aria2c's `ETA:0s`): callers must overwrite their stored ETA with ETA on
// every non-nil result so a stale countdown is cleared (decision 45). Speed
// follows the legacy lenient rule and is left empty when the line has none.
type Progress struct {
	Progress float64 `json:"progress"`
	Speed    string  `json:"speed,omitempty"`
	ETA      string  `json:"eta,omitempty"`
	Total    string  `json:"total,omitempty"`
}

const fragMin = 5

var (
	progressLineRe = regexp.MustCompile(`\[(?:download|aria2c|NativeDownloader|wget|curl)\]\s+(?:Downloaded\s+)?(\d+\.?\d*)%`)
	fragRe         = regexp.MustCompile(`\(frag\s+(\d+)/(\d+)\)`)
	atSpeedRe      = regexp.MustCompile(`at\s+(\d+\.?\d*\w+/s)`)
	etaRe          = regexp.MustCompile(`ETA\s+(\d+:\d+)`)
	totalOfRe      = regexp.MustCompile(`(?i)(?:Downloaded\s+)?[\d.]+%\s+of\s+~?\s*([\d.]+\s*[KMGTPE]?i?B)`)
	ariaNativeRe   = regexp.MustCompile(`\[#[0-9a-fA-F]+[^\n]*?\((\d+(?:\.\d+)?)%\)`)
	ariaDLRe       = regexp.MustCompile(`DL:\s*(\d+(?:\.\d+)?[KMG]?i?B)`)
	ariaETATokenRe = regexp.MustCompile(`ETA:\s*((?:\d+h)?(?:\d+m)?(?:\d+s)?)`)
	ariaSizesRe    = regexp.MustCompile(`([\d.]+[KMG]?i?B)/([\d.]+[KMG]?i?B)\(`)
	ariaHoursRe    = regexp.MustCompile(`(\d+)h`)
	ariaMinutesRe  = regexp.MustCompile(`(\d+)m`)
	ariaSecondsRe  = regexp.MustCompile(`(\d+)s`)
)

// ParseYTDLPLine parses one yt-dlp output line and returns nil when the line
// is not a progress line. It mirrors the legacy ProgressParser:
//
//   - yt-dlp / wrapped aria2c lines: [download]  5.2% of  50.21MiB at 2.50MiB/s ETA 00:19
//   - HLS lines with (frag i/M): i/M*100 wins when M >= 5 (decision 39),
//     otherwise the byte percentage is used;
//   - native aria2c lines: [#gid 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB ETA:19s],
//     converting DL to <size>/s and ETA to mm:ss (h:mm:ss for hours).
//
// Total is the total size token (e.g. "50.21MiB", "1.12GiB") when present.
func ParseYTDLPLine(line string) *Progress {
	pm := progressLineRe.FindStringSubmatch(line)
	fragProgress := -1.0
	if fm := fragRe.FindStringSubmatch(line); fm != nil {
		done, derr := strconv.Atoi(fm[1])
		total, terr := strconv.Atoi(fm[2])
		if derr == nil && terr == nil && total >= fragMin {
			p := float64(done) / float64(total) * 100
			if p > 100 {
				p = 100
			}
			fragProgress = p
		}
	}
	if fragProgress >= 0 || pm != nil {
		out := &Progress{}
		if fragProgress >= 0 {
			out.Progress = fragProgress
		} else {
			v, err := strconv.ParseFloat(pm[1], 64)
			if err != nil {
				return nil
			}
			out.Progress = v
		}
		if sm := atSpeedRe.FindStringSubmatch(line); sm != nil {
			out.Speed = sm[1]
		}
		if em := etaRe.FindStringSubmatch(line); em != nil {
			out.ETA = em[1]
		}
		if tm := totalOfRe.FindStringSubmatch(line); tm != nil {
			out.Total = strings.Join(strings.Fields(tm[1]), "")
		}
		return out
	}
	if am := ariaNativeRe.FindStringSubmatch(line); am != nil {
		v, err := strconv.ParseFloat(am[1], 64)
		if err != nil {
			return nil
		}
		out := &Progress{Progress: v}
		if sm := ariaDLRe.FindStringSubmatch(line); sm != nil {
			out.Speed = sm[1] + "/s"
		}
		if em := ariaETATokenRe.FindStringSubmatch(line); em != nil {
			if eta := aria2cETAToMMSS(em[1]); eta != "" {
				out.ETA = eta
			}
		}
		if zm := ariaSizesRe.FindStringSubmatch(line); zm != nil {
			out.Total = zm[2]
		}
		return out
	}
	return nil
}

// aria2cETAToMMSS converts an aria2c ETA token (19s / 1m42s / 3m / 1h2m3s)
// into mm:ss, using h:mm:ss for hour-long estimates. Empty or zero tokens
// ("0s") mean unknown and return "".
func aria2cETAToMMSS(token string) string {
	if token == "" {
		return ""
	}
	total := 0
	if m := ariaHoursRe.FindStringSubmatch(token); m != nil {
		v, _ := strconv.Atoi(m[1])
		total += v * 3600
	}
	if m := ariaMinutesRe.FindStringSubmatch(token); m != nil {
		v, _ := strconv.Atoi(m[1])
		total += v * 60
	}
	if m := ariaSecondsRe.FindStringSubmatch(token); m != nil {
		v, _ := strconv.Atoi(m[1])
		total += v
	}
	if total <= 0 {
		return ""
	}
	hours := total / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}
