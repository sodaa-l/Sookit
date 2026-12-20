package gifconv

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"sookit/internal/proc"
)

// Decision constants, kept identical to core/gif_utils.py (decision 29).
const (
	ColorCount            = 4
	AnalysisWidth         = 480
	SampleFrames          = 8
	TrialWidth            = 320
	MaxWidthRounds        = 5
	MaxColorUpgrades      = ColorCount
	MinWidth              = 200
	BudgetStop            = 0.93
	AnalysisSeconds       = 10.0
	DefaultFPSCap         = 30.0
	DefaultQuantThreshold = 1.3
	DefaultMinColors      = 24
	FinalColors           = 256
)

// ColorCandidates are the starting/upgrade palette sizes tried in order.
var ColorCandidates = [...]int{24, 64, 128, 256}

// DitherChoices lists the paletteuse dither algorithms accepted by custom params.
var DitherChoices = [...]string{"none", "bayer", "floyd_steinberg", "sierra2_4a"}

// DitherNone is the default dither algorithm for presets and custom params.
const DitherNone = "none"

// Quality selects an encoding preset. Canonical values are the legacy Chinese
// display strings (also what the old config/task records store). ParseQuality
// additionally accepts the ASCII ids low/standard/high/best/custom.
type Quality string

const (
	QualityLow      Quality = "低质量"
	QualityStandard Quality = "标准"
	QualityHigh     Quality = "高质量"
	QualityBest     Quality = "最佳质量"
	QualityCustom   Quality = "自定义"
)

// DisplayName returns the Chinese label shown in the legacy UI. ASCII ids
// such as "low" are mapped to their canonical Chinese value; unknown values
// are returned unchanged.
func (q Quality) DisplayName() string {
	if c, ok := ParseQuality(string(q)); ok {
		return string(c)
	}
	return string(q)
}

// ParseQuality maps a legacy display label or an ASCII id (low, standard,
// high, best, custom; also "自定义…") to its canonical Quality.
func ParseQuality(s string) (Quality, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "低质量", "low":
		return QualityLow, true
	case "标准", "standard":
		return QualityStandard, true
	case "高质量", "high":
		return QualityHigh, true
	case "最佳质量", "best":
		return QualityBest, true
	case "自定义", "自定义…", "自定义...", "custom":
		return QualityCustom, true
	}
	return Quality(s), false
}

func canonicalQuality(q Quality) Quality {
	if q == "" {
		return QualityHigh
	}
	if c, ok := ParseQuality(string(q)); ok {
		return c
	}
	return q
}

// QualityBudgetMB returns the soft budget in MiB for a preset. BEST, CUSTOM
// and unknown values report false.
func QualityBudgetMB(q Quality) (float64, bool) {
	switch canonicalQuality(q) {
	case QualityLow:
		return 2.0, true
	case QualityStandard:
		return 4.0, true
	case QualityHigh:
		return 10.0, true
	}
	return 0, false
}

// CustomParams mirrors GifCustomParams. Dither == "" means "none".
type CustomParams struct {
	Width  int
	FpsCap float64
	Colors int
	Dither string
}

// DitherOrDefault resolves the empty dither string to "none".
func (p CustomParams) DitherOrDefault() string {
	if p.Dither == "" {
		return DitherNone
	}
	return p.Dither
}

func validDither(d string) bool {
	for _, c := range DitherChoices {
		if d == c {
			return true
		}
	}
	return false
}

// Validate reports the same invalid-parameter conditions as the legacy
// GifCustomParams.validate (width, fps cap, colours, dither). The empty dither
// value defaults to "none".
func (p CustomParams) Validate() error {
	if p.Width <= 0 {
		return fmt.Errorf("自定义宽度必须为正整数，当前: %d", p.Width)
	}
	if math.IsNaN(p.FpsCap) || math.IsInf(p.FpsCap, 0) || p.FpsCap <= 0 {
		return fmt.Errorf("自定义帧率上限必须为正数，当前: %s", pyFloat(p.FpsCap))
	}
	if p.Colors < 2 || p.Colors > 256 {
		return fmt.Errorf("自定义色数必须在 2~256 之间，当前: %d", p.Colors)
	}
	d := p.DitherOrDefault()
	if !validDither(d) {
		return fmt.Errorf("未知 dither 算法: '%s'（应为 %s）", p.Dither, strings.Join(DitherChoices[:], " / "))
	}
	return nil
}

// Options configures all gifconv entry points. The zero value is valid: it
// means quality HIGH, fps cap 30, quantisation threshold 1.3, min colours 24,
// bundled-tools-first discovery, PATH fallback, no callbacks and no timeout.
type Options struct {
	// Quality is LOW/STANDARD/HIGH/BEST; empty means HIGH. Ignored when Custom != nil.
	Quality Quality
	// Custom selects custom single-pass encoding (non-nil ignores Quality).
	Custom *CustomParams
	// MaxMB overrides the preset soft budget; nil derives it from Quality.
	// Ignored for BEST and custom.
	MaxMB *float64
	// FPSCap is the preset/BEST cap; 0 means DefaultFPSCap (30).
	FPSCap float64
	// QuantThreshold is the colour-decision MAE threshold; 0 means 1.3.
	QuantThreshold float64
	// MinColors is the colour-decision floor; 0 means 24.
	MinColors int
	// Dither is used by preset and BEST encoding; empty means "none".
	Dither string

	// Executable overrides. Empty fields resolve bundled tools first, then PATH.
	FFmpeg   string
	FFprobe  string
	YTDLP    string
	Aria2C   string
	ToolsDir string
	// YTDLPDir overrides the bundled yt-dlp/deno directory.
	YTDLPDir string

	// SelectedIndexes filters DownloadAndConvert to legacy 1-based original
	// entry indexes; nil/empty converts every gif and video entry.
	SelectedIndexes []int
	// UseAria2C enables the bundled aria2c downloader when present; nil means
	// true (legacy default).
	UseAria2C *bool
	// Aria2CConnections is passed as aria2c -x/-s; 0 means 16.
	Aria2CConnections int
	// ConcurrentFragments is passed as yt-dlp -N when > 1; 0 means 8.
	ConcurrentFragments int

	// Log receives progress/log lines ([GIF] stage lines plus child output).
	Log func(string)
	// OnProgress receives 0..100 monotonically non-decreasing during conversion.
	OnProgress func(float64)
	// OnProcess is called whenever a process starts (cancel kills the tree).
	OnProcess func(*proc.Running)
	// Context cancels work and kills registered children; nil means Background.
	Context context.Context
}

func (o Options) ctx() context.Context {
	if o.Context != nil {
		return o.Context
	}
	return context.Background()
}

// Result describes one finished GIF conversion. Path is the output argument
// as supplied by the caller.
type Result struct {
	Path         string  `json:"path"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	FPS          float64 `json:"fps"`
	Colors       int     `json:"colors"`
	Size         int64   `json:"size"`
	Budget       int64   `json:"budget,omitempty"`
	WithinBudget bool    `json:"within_budget"`
	Fallback     bool    `json:"fallback,omitempty"`
	Quality      Quality `json:"quality"`
	Dither       string  `json:"dither"`
}

// ErrYTDLPNotFound is returned when neither the bundled nor PATH yt-dlp exists.
var ErrYTDLPNotFound = errors.New("未找到 yt-dlp，请在设置页下载安装")

// pyFloat formats a float the way Python's str(float) does for the range of
// values used here (always showing a decimal point for integral values).
func pyFloat(v float64) string {
	if math.IsNaN(v) {
		return "nan"
	}
	if math.IsInf(v, 1) {
		return "inf"
	}
	if math.IsInf(v, -1) {
		return "-inf"
	}
	s := strconv.FormatFloat(v, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// fmtFPS mirrors _fmt_fps: four decimal places with trailing zeros removed.
func fmtFPS(f float64) string {
	s := strconv.FormatFloat(f, 'f', 4, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		if s == "-0" {
			return "-0"
		}
		return "0"
	}
	return s
}

// even mirrors _even: round v/2 to the nearest even integer (banker's rounding
// like Python's round), multiply by two and clamp to at least 2.
func even(v float64) int {
	r := int(math.RoundToEven(v/2.0)) * 2
	if r < 2 {
		return 2
	}
	return r
}

// lockFPS implements the legacy fps rule: keep the source fps when it is at
// or below the cap, otherwise lock to the cap.
func lockFPS(srcFPS, cap float64) float64 {
	if srcFPS <= cap {
		return srcFPS
	}
	return cap
}

type progress struct {
	cb   func(float64)
	last float64
}

func (p *progress) set(pct float64) {
	if math.IsNaN(pct) {
		return
	}
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	if pct > p.last {
		p.last = pct
	}
	if p.cb != nil {
		p.cb(p.last)
	}
}

func (p *progress) span(lo, hi, frac float64) {
	if math.IsNaN(frac) {
		frac = 0
	}
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	p.set(lo + (hi-lo)*frac)
}
