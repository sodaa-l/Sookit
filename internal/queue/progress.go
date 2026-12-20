package queue

import (
	"fmt"
	"regexp"
	"strconv"
)

var (
	reAriaHours   = regexp.MustCompile(`(\d+)h`)
	reAriaMinutes = regexp.MustCompile(`(\d+)m`)
	reAriaSeconds = regexp.MustCompile(`(\d+)s`)
)

// ProgressParser rules migrated from the old core/task_queue.py. The regular
// expressions are kept deliberately close to the originals so that old log
// lines keep producing the same structured values.
const fragMin = 5

var (
	reYTDLPProgress = regexp.MustCompile(`\[(?:download|aria2c|NativeDownloader|wget|curl)\]\s+(?:Downloaded\s+)?(\d+\.?\d*)%`)
	reFragment      = regexp.MustCompile(`\(frag\s+(\d+)/(\d+)\)`)
	reYTDLPSpeed    = regexp.MustCompile(`at\s+(\d+\.?\d*\w+/s)`)
	reYTDLPETA      = regexp.MustCompile(`ETA\s+(\d+:\d+)`)
	reYTDLPSize     = regexp.MustCompile(`\bof\s+~?\s*(\d+(?:\.\d+)?)\s*([KMGTP]?i?B)\b`)

	reAriaNative = regexp.MustCompile(`\[#[0-9a-fA-F]+[^\n]*?\((\d+(?:\.\d+)?)%\)`)
	reAriaSpeed  = regexp.MustCompile(`DL:\s*(\d+(?:\.\d+)?[KMG]?i?B)`)
	reAriaETA    = regexp.MustCompile(`ETA:\s*((?:\d+h)?(?:\d+m)?(?:\d+s)?)`)
	reAriaSize   = regexp.MustCompile(`\[#[0-9a-fA-F]+\s+(\d+(?:\.\d+)?[KMG]?i?B)/(\d+(?:\.\d+)?[KMG]?i?B)\(`)

	reFFmpegSpeed    = regexp.MustCompile(`speed=\s*(\d+\.?\d*)x`)
	reFFmpegTime     = regexp.MustCompile(`time=(\d{2}):(\d{2}):(\d{2})\.(\d+)`)
	reFFmpegDuration = regexp.MustCompile(`Duration:\s*(\d+):(\d{2}):(\d{2})\.(\d+)`)
)

// ParseYTDLPOutput parses one yt-dlp output line (native downloader, wrapped
// aria2c, HLS fragment line or native aria2c summary line). It returns false
// for lines that do not carry progress. ETA is normalized to mm:ss (or
// h:mm:ss for hour-long aria2c ETAs); an absent/Unknown ETA is the empty
// string, which callers must apply as "clear the previous ETA" (decision 45).
//
// HLS fragment lines take precedence over their unstable byte percentage:
// done/total is monotonic, except total < 5 where the byte percentage is used
// (decision 39).
func ParseYTDLPOutput(line string) (Progress, bool) {
	progressMatch := reYTDLPProgress.FindStringSubmatch(line)

	var fragProgress *float64
	if m := reFragment.FindStringSubmatch(line); m != nil {
		done, errDone := strconv.Atoi(m[1])
		total, errTotal := strconv.Atoi(m[2])
		if errDone == nil && errTotal == nil && total >= fragMin {
			v := float64(done) / float64(total) * 100.0
			if v > 100 {
				v = 100
			}
			fragProgress = &v
		}
	}

	if fragProgress != nil || progressMatch != nil {
		p := Progress{HasPercent: true}
		if fragProgress != nil {
			p.Percent = *fragProgress
		} else {
			v, err := strconv.ParseFloat(progressMatch[1], 64)
			if err != nil {
				return Progress{}, false
			}
			p.Percent = v
		}
		if m := reYTDLPSpeed.FindStringSubmatch(line); m != nil {
			p.Speed = m[1]
			p.HasSpeed = true
		}
		if m := reYTDLPETA.FindStringSubmatch(line); m != nil {
			p.ETA = m[1]
		}
		if m := reYTDLPSize.FindStringSubmatch(line); m != nil {
			p.Size = m[1] + m[2]
		}
		return p, true
	}

	if m := reAriaNative.FindStringSubmatch(line); m != nil {
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return Progress{}, false
		}
		p := Progress{Percent: v, HasPercent: true}
		if sm := reAriaSpeed.FindStringSubmatch(line); sm != nil {
			p.Speed = sm[1] + "/s"
			p.HasSpeed = true
		}
		if em := reAriaETA.FindStringSubmatch(line); em != nil {
			p.ETA = aria2cETAToMMSS(em[1])
		}
		if zm := reAriaSize.FindStringSubmatch(line); zm != nil {
			p.Size = zm[2]
		}
		return p, true
	}

	return Progress{}, false
}

// aria2cETAToMMSS converts aria2c's native ETA tokens (`19s`, `1m42s`,
// `3m`, `1h2m3s`) into the display format used by the rest of the app.
// Empty or zero tokens mean "unknown" and stay empty; hour values use
// h:mm:ss because mm:ss would be ambiguous.
func aria2cETAToMMSS(token string) string {
	if token == "" {
		return ""
	}
	total := 0
	if m := reAriaHours.FindStringSubmatch(token); m != nil {
		v, _ := strconv.Atoi(m[1])
		total += v * 3600
	}
	if m := reAriaMinutes.FindStringSubmatch(token); m != nil {
		v, _ := strconv.Atoi(m[1])
		total += v * 60
	}
	if m := reAriaSeconds.FindStringSubmatch(token); m != nil {
		v, _ := strconv.Atoi(m[1])
		total += v
	}
	if total <= 0 {
		return ""
	}
	hours, rem := total/3600, total%3600
	minutes, seconds := rem/60, rem%60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

// ParseFFmpegDuration extracts the total duration from ffmpeg's input header
// (`Duration: 00:00:10.50`). It mirrors the old fallback used when task
// metadata did not carry a duration.
func ParseFFmpegDuration(line string) (float64, bool) {
	m := reFFmpegDuration.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	frac, _ := strconv.Atoi(m[4])
	return float64(h*3600+min*60+sec) + float64(frac)/100.0, true
}

// ParseFFmpegOutput parses one ffmpeg stderr/stdout statistics line.
// `totalDuration` is the known input duration in seconds (0 when unknown).
// With a known duration, a `time=` field yields a percentage capped at 100
// and an ETA computed from `speed=` (default 1.0 when no speed is present, as
// before). A speed-only line returns HasSpeed=true and HasPercent=false so the
// caller keeps the previous percentage, updates speed, and clears ETA.
func ParseFFmpegOutput(line string, totalDuration float64) (Progress, bool) {
	speedMatch := reFFmpegSpeed.FindStringSubmatch(line)
	var p Progress
	speedValue := 1.0
	if speedMatch != nil {
		p.Speed = speedMatch[1] + "x"
		p.HasSpeed = true
		if v, err := strconv.ParseFloat(speedMatch[1], 64); err == nil {
			speedValue = v
		} else {
			speedValue = 0
		}
	}

	if timeMatch := reFFmpegTime.FindStringSubmatch(line); timeMatch != nil && totalDuration > 0 {
		h, _ := strconv.Atoi(timeMatch[1])
		m, _ := strconv.Atoi(timeMatch[2])
		s, _ := strconv.Atoi(timeMatch[3])
		current := float64(h*3600 + m*60 + s)
		progress := current / totalDuration * 100.0
		if progress > 100 {
			progress = 100
		}
		p.Percent = progress
		p.HasPercent = true
		if speedValue > 0 {
			remaining := totalDuration - current
			if remaining < 0 {
				remaining = 0
			}
			etaSeconds := remaining / speedValue
			totalSeconds := int(etaSeconds)
			p.ETA = fmt.Sprintf("%02d:%02d", totalSeconds/60, totalSeconds%60)
		}
	}

	if p.HasSpeed || p.HasPercent {
		return p, true
	}
	return Progress{}, false
}
