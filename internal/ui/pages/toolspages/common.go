// Package toolspages implements Sookit's three media tool pages using the
// MyGo native UI: subtitle burn-in, audio replacement and audio extraction.
// Each page mirrors the legacy PyQt6 page's inputs, default output naming,
// metadata and ffmpeg task, while keeping disk/process work off the UI thread.
package toolspages

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/media"
	"sookit/internal/ui/kit"
)

// Encoder and mode values passed to internal/media. The legacy burn page
// always used "software" (libx265); the media layer switches to h264_nvenc
// for any non-empty encoder other than "software".
const (
	EncoderSoftware = "software"
	EncoderNVENC    = "nvenc"

	ModeDirect    = "direct"
	ModeTranscode = "transcode"
)

const (
	burnSuffix    = "_sub.mkv"
	replaceSuffix = "_newaudio.mkv"
	extractSuffix = ".m4a"
)

// Drop target identifiers shared by the reactive drag-over hint. dropTargetPage
// is the page-wide fallback listener, not a path input of its own.
const (
	dropTargetVideo    = "video"
	dropTargetSubtitle = "subtitle"
	dropTargetAudio    = "audio"
	dropTargetPage     = "page"
)

const missingFFmpegMsg = "依赖缺失：FFmpeg 未安装，此功能不可用。请将 FFmpeg 放入 tools/ffmpeg/ 目录，或安装并添加到 PATH。"

// splitLegacyExt mirrors Python's os.path.splitext for the last path
// component: leading dots do not start an extension, and both slash kinds are
// accepted so paths copied from either Windows or POSIX tools resolve alike.
func splitLegacyExt(path string) (root, ext string) {
	sep := strings.LastIndexAny(path, `/\`)
	dot := strings.LastIndex(path, ".")
	if dot > sep {
		for i := sep + 1; i < dot; i++ {
			if path[i] != '.' {
				return path[:dot], path[dot:]
			}
		}
	}
	return path, ""
}

func legacyBase(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// mediaBaseName is os.path.splitext(os.path.basename(video))[0], used for
// task titles, metadata["filename"] and directory-mode output names.
func mediaBaseName(video string) string {
	root, _ := splitLegacyExt(legacyBase(video))
	return root
}

// resolveOutput reproduces the legacy page's output path rule: an empty
// output directory keeps the input's directory; a directory or extensionless
// value receives {base}{suffix}; any value with an extension is used as-is.
func resolveOutput(video, outRaw, suffix string) (string, error) {
	video = strings.TrimSpace(video)
	outRaw = strings.TrimSpace(outRaw)
	if video == "" {
		return "", errors.New("请选择视频文件")
	}
	root, _ := splitLegacyExt(video)
	base := mediaBaseName(video)
	if outRaw == "" {
		return root + suffix, nil
	}
	_, outExt := splitLegacyExt(outRaw)
	if outExt == "" || strings.HasSuffix(outRaw, "/") || strings.HasSuffix(outRaw, `\`) {
		return filepath.Join(outRaw, base+suffix), nil
	}
	return outRaw, nil
}

// BurnOutputPath returns the subtitle burn-in destination for video and an
// optional raw output directory field (empty, a directory, or a full file).
func BurnOutputPath(video, outRaw string) (string, error) {
	return resolveOutput(video, outRaw, burnSuffix)
}

// ReplaceOutputPath returns the audio replacement destination.
func ReplaceOutputPath(video, outRaw string) (string, error) {
	return resolveOutput(video, outRaw, replaceSuffix)
}

// ExtractOutputPath returns the audio extraction destination.
func ExtractOutputPath(video, outRaw string) (string, error) {
	return resolveOutput(video, outRaw, extractSuffix)
}

type inputSpec struct {
	label string
	path  string
}

// preflightOutput validates input files and the destination directory inside
// the queue executor, before any external process starts. It returns readable
// errors instead of letting ffmpeg fail opaquely or crash the page.
func preflightOutput(output string, inputs ...inputSpec) error {
	for _, in := range inputs {
		p := strings.TrimSpace(in.path)
		if p == "" {
			return fmt.Errorf("请选择%s", in.label)
		}
		info, err := os.Stat(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%s不存在: %s", in.label, p)
			}
			return fmt.Errorf("无法访问%s: %s（%v）", in.label, p, err)
		}
		if info.IsDir() {
			return fmt.Errorf("%s是目录，请选择文件: %s", in.label, p)
		}
	}
	output = strings.TrimSpace(output)
	if output == "" {
		return errors.New("输出路径为空")
	}
	// ffmpeg runs with -y: writing onto an input (including through a
	// hardlink/reparse point to the same file) would truncate the source.
	outAbs, absErr := filepath.Abs(output)
	if absErr != nil {
		outAbs = output
	}
	outInfo, outStatErr := os.Stat(output)
	for _, in := range inputs {
		inAbs, e := filepath.Abs(in.path)
		if e != nil {
			inAbs = in.path
		}
		if strings.EqualFold(filepath.Clean(inAbs), filepath.Clean(outAbs)) {
			return fmt.Errorf("输出文件不能与%s相同，以免覆盖源文件: %s", in.label, output)
		}
		if outStatErr == nil {
			if inInfo, e := os.Stat(in.path); e == nil && os.SameFile(inInfo, outInfo) {
				return fmt.Errorf("输出文件与%s指向同一文件，以免覆盖源文件: %s", in.label, output)
			}
		}
	}
	if info, err := os.Stat(output); err == nil && info.IsDir() {
		return fmt.Errorf("输出路径是目录，请指定文件名: %s", output)
	}
	dir := filepath.Dir(output)
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("输出目录不存在: %s", dir)
		}
		return fmt.Errorf("无法访问输出目录 %s: %v", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("输出目录不可用（不是文件夹）: %s", dir)
	}
	return nil
}

// pickFileFunc matches mygo.Dialog.Open so tests can replace native dialogs.
type pickFileFunc func(mygo.OpenDialogOptions) ([]string, error)

// browseButton creates a secondary "浏览…" button that opens the native picker
// on a goroutine and writes the chosen path back on the UI thread via c.Post.
// Directory picks get a trailing separator so dotted directory names still
// resolve as directories when the output field is evaluated.
func browseButton(c *ui.Context, key, label, text string, directory bool, filters []mygo.FileFilter, pick pickFileFunc, target *ui.Signal[string]) ui.Element {
	return kit.SecondaryButton(text).Key(key).Label(label).Tooltip(label).OnClick(func() {
		choose := pick
		if choose == nil {
			choose = mygo.Dialog.Open
		}
		opts := mygo.OpenDialogOptions{
			Parent:    mygo.FocusedWindow(),
			Title:     label,
			Directory: directory,
			Filters:   filters,
		}
		go func() {
			paths, err := choose(opts)
			if err != nil || len(paths) == 0 {
				return
			}
			picked := strings.TrimSpace(paths[0])
			if picked == "" {
				return
			}
			if directory && !strings.HasSuffix(picked, string(filepath.Separator)) && !strings.HasSuffix(picked, "/") {
				picked += string(filepath.Separator)
			}
			c.Post(func() { target.Set(picked) })
		}()
	}).Style(s.NoShrink(true))
}

func videoFilters() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: "视频文件", Extensions: []string{"mp4", "mkv", "avi", "mov"}}}
}

func subtitleFilters() []mygo.FileFilter {
	return []mygo.FileFilter{
		{Name: "字幕文件", Extensions: []string{"ass", "srt"}},
		{Name: "所有文件", Extensions: []string{"*"}},
	}
}

func audioFilters() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: "音频文件", Extensions: []string{"mp3", "wav", "flac", "aac"}}}
}

// startFFmpegCheck probes for ffmpeg/ffprobe availability on a goroutine and
// reports a missing dependency through c.Post. A present dependency leaves
// the signal at its initial false value.
func startFFmpegCheck(c *ui.Context, missing *ui.Signal[bool]) {
	go func() {
		if !media.Check() {
			c.Post(func() { missing.Set(true) })
		}
	}()
}

// statusBlock renders the spinner/status/percent row and the progress bar
// shared by the three pages. Running shows an indeterminate bar; success
// settles at 100% and idle/failure shows the numeric progress.
func statusBlock(running *ui.Signal[bool], status *ui.Signal[string], progress *ui.Signal[float64], statusKey, percentKey, progressKey string) ui.Element {
	col := ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.MinWidth(0))
	col.Children(func() {
		row := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
		row.Children(func() {
			ui.Show(running, func() {
				ui.Spinner().Style(s.Width(16), s.Height(16))
			})
			ui.Text(status).Key(statusKey).Style(s.FontSize(14), s.FontWeight(s.Medium), s.BreakAll(true))
			ui.Box().Style(s.Grow(1))
			ui.Text(func() string {
				return fmt.Sprintf("%d%%", int(math.Round(progress.Get()*100)))
			}).Key(percentKey).Style(kit.SmallStyle)
		})
		ui.ProgressBar(func() float64 {
			if running.Get() {
				return -1
			}
			return progress.Get()
		}).Key(progressKey).Style(s.Width(s.Fill), s.Height(6))
	})
	return col
}

// headerView builds the page header: an accent-tinted icon tile, large title,
// muted subtitle and an optional trailing badge, as in the shared shell.
func headerView(iconName, title, desc, badge, badgeKey string) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center), s.Padding(2, 0))
	row.Children(func() {
		ui.Box().Style(
			s.Width(46), s.Height(46), s.Radius(14), s.NoShrink(true),
			s.Background(s.Palette.Accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(kit.Get(iconName)).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(26), s.FontWeight(s.Bold), s.NoWrap(true))
			ui.Text(desc).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.BreakAll(true))
		})
		if badge != "" {
			kit.Badge(badge).Key(badgeKey)
		}
	})
	return row
}

// pageContent centers a readable-width column inside the page ScrollView so
// wide windows do not stretch forms across the whole content area.
func pageContent(body func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Start))
	row.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(920), s.Gap(16)).Children(body)
	})
	return row
}

// outputStrip is the quiet destination preview below the form fields. The
// badge reflects whether the default naming/directory is in effect.
func outputStrip(text func() string, mode func() string, pathKey, badgeKey string) ui.Element {
	row := ui.Row().Style(
		s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(12, 14),
		s.Radius(10), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)
	row.Children(func() {
		ui.Icon(kit.Get("folder")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent), s.NoShrink(true))
		ui.Text(text).Style(kit.MonoStyle, s.BreakAll(true), s.Grow(1), s.MinWidth(0)).Key(pathKey).Selectable()
		kit.Badge(mode).Key(badgeKey)
	})
	return row
}

// infoNote is a subdued hint below a panel; it carries practical guidance
// without adding another boxed surface.
func infoNote(text string) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start), s.Padding(2, 4))
	row.Children(func() {
		ui.Icon(kit.Get("info")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(text).Style(kit.SmallStyle, s.BreakAll(true), s.Grow(1), s.MinWidth(0))
	})
	return row
}

// dropTargetHighlight returns the reactive style for a path input that can
// take dropped files. over reports whether this input is the drag destination.
// The input keeps its normal 1 DIP border width; an outer accent ring and light
// accent wash make the target distinct without moving the layout. Use the real
// theme accent rather than s.Palette.Accent: MyGo fades the latter to
// InactiveAccent while Explorer holds focus during an external file drag.
func dropTargetHighlight(over func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		if !over() {
			return s.Of()
		}
		accent := kit.ActiveAccent()
		return s.Of(
			s.BorderColor(accent),
			s.Background(accent.Alpha(0.08)),
			s.Shadow(s.BoxShadow{Spread: 2, Color: accent}),
		)
	})
}

// recordDropOver stores which drop target currently shows the drag hint.
// Clearing only the target that received the leave event prevents an old
// input's exit from erasing the newly entered target during a handoff.
func recordDropOver(sig *ui.Signal[string], target string, over bool) {
	if over {
		sig.Set(target)
	} else if sig.Peek() == target {
		sig.Set("")
	}
}

// dropHighlighted reports whether target is the input a file drop would fill
// now: the exact input under the pointer, or for page-wide drops the fallback
// input selected by the page.
func dropHighlighted(sig *ui.Signal[string], target, pageFallback string) bool {
	over := sig.Get()
	if over == target {
		return true
	}
	return over == dropTargetPage && pageFallback == target
}
