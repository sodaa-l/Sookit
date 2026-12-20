package sniffpage

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sookit/internal/sniff"
	"sookit/internal/subtitle"
	"sookit/internal/ui/kit"
)

// resetTracks clears subtitle discovery state at the start of a new sniff.
func (p *Page) resetTracks() {
	p.tracks.Set(nil)
	p.trackSignals = map[string]*ui.Signal[bool]{}
	p.trackSel.Set(nil)
	p.subQuery.Set("")
	p.showAuto.Set(false)
	p.commentOptions.Set(nil)
	p.commentChoice.Set("")
	p.subProgress.Set(0)
}

func subtitleInfoFromSniff(info *sniff.Info) subtitle.Info {
	si := subtitle.Info{ID: info.ID, Title: info.Title}
	if info.Raw != nil {
		if v, ok := info.Raw["language"].(string); ok {
			si.Language = v
		}
		if v, ok := info.Raw["original_language"].(string); ok {
			si.OriginalLanguage = v
		}
	}
	convert := func(src map[string][]sniff.SubtitleEntry) map[string][]subtitle.SubtitleEntry {
		out := make(map[string][]subtitle.SubtitleEntry, len(src))
		for lang, entries := range src {
			list := make([]subtitle.SubtitleEntry, 0, len(entries))
			for _, e := range entries {
				se := subtitle.SubtitleEntry{URL: e.URL, Ext: e.Ext, Name: e.Name}
				if e.Raw != nil {
					if d, ok := e.Raw["data"].(string); ok {
						se.Data = d
					}
				}
				list = append(list, se)
			}
			out[lang] = list
		}
		return out
	}
	si.Subtitles = convert(info.Subtitles)
	si.AutomaticCaptions = convert(info.AutomaticCaptions)
	return si
}

// buildTracks discovers subtitle and comment tracks for the sniffed info.
func (p *Page) buildTracks(info *sniff.Info) {
	tracks := subtitle.BuildTracks(subtitleInfoFromSniff(info))
	signals := make(map[string]*ui.Signal[bool], len(tracks))
	for _, t := range tracks {
		signals[t.Key] = ui.NewSignal(false)
	}
	p.trackSignals = signals
	p.tracks.Set(tracks)
	p.trackSel.Set(nil)
	p.subQuery.Set("")
	p.showAuto.Set(false)
	comments := subtitle.CommentTracks(tracks)
	labels := make([]string, 0, len(comments))
	for _, t := range comments {
		labels = append(labels, commentTrackLabel(t))
	}
	p.commentOptions.Set(labels)
	if len(labels) > 0 {
		p.commentChoice.Set(labels[0])
	} else {
		p.commentChoice.Set("")
	}
}

func commentTrackLabel(t subtitle.Track) string {
	name := t.Name
	if name == "" {
		name = t.Language
	}
	formats := strings.ToUpper(strings.Join(t.Formats, " / "))
	if formats == "" {
		formats = "原格式"
	}
	return fmt.Sprintf("%s · %s · %s", name, t.Language, formats)
}

func trackCheckboxLabel(t subtitle.Track) string {
	name := t.Name
	if name == "" {
		name = t.Language
	}
	return fmt.Sprintf("选择字幕 %s (%s · %s)", name, t.Language, subtitle.TrackSourceLabel(t))
}

func (p *Page) subtitleBody() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.TextInput(p.subQuery).Placeholder("搜索字幕语言或语言码").Label("搜索字幕").
			Key("subtitle-search").Style(s.Grow(1))
		ui.Switch(p.showAuto, "显示自动生成字幕").Key("subtitle-auto").OnChange(p.onShowAutoChanged)
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Button(func() string {
			if p.allVisibleSelected() {
				return "全不选"
			}
			return "全选"
		}).Disabled(func() bool { return len(p.visibleTracks()) == 0 }).
			Key("subtitle-select-all").OnClick(p.toggleAllVisible)
		ui.Spacer()
		ui.Text(func() string { return p.subSelectionText() }).Style(kit.SmallStyle).Key("subtitle-selection")
	})
	ui.Dynamic(func() {
		tracks := p.visibleTracks()
		if len(tracks) == 0 {
			ui.Text(func() string { return p.subtitleEmptyHint() }).
				Style(kit.SmallStyle, s.Width(s.Fill), s.Padding(12, 16), s.TextAlign(s.Center)).
				Key("subtitle-empty")
			return
		}
		for _, t := range tracks {
			p.trackRow(t)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(6, 8), s.Radius(8),
		s.Background(s.Palette.Background)).Key("subtitle-format").Children(func() {
		ui.Text("输出格式:").Style(kit.SmallStyle, s.NoShrink(true))
		ui.Checkbox(p.fmtSRT, "SRT").Key("subtitle-format-srt")
		ui.Checkbox(p.fmtTXT, "TXT").Key("subtitle-format-txt")
		ui.Checkbox(p.fmtVTT, "VTT").Key("subtitle-format-vtt")
	})
	ui.Show(func() bool { return len(p.commentOptions.Get()) > 0 }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("实时评论").Style(kit.SmallStyle, s.NoShrink(true))
			ui.Select(p.commentChoice, p.commentOptions).Label("评论轨道").Key("subtitle-comment-track").
				Style(s.Grow(1), s.MinWidth(0))
			ui.Button("下载实时评论").Disabled(func() bool {
				return p.subRunning.Get() || len(p.commentOptions.Get()) == 0
			}).Key("subtitle-comments-download").OnClick(p.onCommentsDownload)
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.PrimaryButton(func() string { return p.subDownloadLabel() }).
			Disabled(p.subDownloadDisabled).Key("subtitle-download").OnClick(p.onSubtitleDownload)
		ui.Spacer()
		ui.Show(func() bool { return p.subRunning.Get() }, func() {
			ui.ProgressBar(func() float64 { return p.subProgress.Get() / 100 }).
				Style(s.Width(110), s.NoShrink(true)).Key("subtitle-progress")
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", p.subProgress.Get()) }).
				Style(kit.SmallStyle, s.Width(36), s.TextAlign(s.End)).Key("subtitle-progress-text")
		})
	})
}

func (p *Page) trackRow(t subtitle.Track) {
	sig := p.trackSignals[t.Key]
	if sig == nil {
		return
	}
	name := t.Name
	if name == "" {
		name = t.Language
	}
	details := t.Language + " · " + subtitle.TrackSourceLabel(t)
	if len(t.Formats) > 0 {
		details += " · " + strings.Join(t.Formats, " / ")
	}
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(4, 8), s.Gap(8), s.Align(s.Center), s.Radius(6),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Background),
		s.Dynamic(func() s.Attr {
			if sig.Get() {
				return s.Of(s.Background(s.Palette.Accent.Alpha(0.10)), s.BorderColor(s.Palette.Accent))
			}
			return s.Of(s.Background(s.Palette.Background), s.BorderColor(s.Palette.Border))
		}),
	).Children(func() {
		ui.Checkbox(sig, "").Label(trackCheckboxLabel(t)).Key("subtitle-track-" + t.Key).
			OnChange(func() { p.onTrackToggle(t.Key) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true))
			ui.Text(details).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(details)
		})
	})
}

func (p *Page) visibleTracks() []subtitle.Track {
	return subtitle.FilterTracks(p.tracks.Get(), p.subQuery.Get(), p.showAuto.Get())
}

func (p *Page) visibleTracksPeek() []subtitle.Track {
	return subtitle.FilterTracks(p.tracks.Peek(), p.subQuery.Peek(), p.showAuto.Peek())
}

func (p *Page) subtitleEmptyHint() string {
	tracks := p.tracks.Get()
	if len(tracks) == 0 {
		if p.info.Get() == nil {
			return "粘贴视频链接并点击「嗅探」，嗅探成功后这里会列出字幕"
		}
		return subtitle.EmptyHint(nil, p.subQuery.Get(), p.showAuto.Get())
	}
	return subtitle.EmptyHint(tracks, p.subQuery.Get(), p.showAuto.Get())
}

func (p *Page) subSelectionText() string {
	return fmt.Sprintf("已选 %d 条 · 当前显示 %d 条", len(p.trackSel.Get()), len(p.visibleTracks()))
}

func (p *Page) allVisibleSelected() bool {
	vis := p.visibleTracks()
	if len(vis) == 0 {
		return false
	}
	sel := make(map[string]bool, len(p.trackSel.Get()))
	for _, key := range p.trackSel.Get() {
		sel[key] = true
	}
	for _, t := range vis {
		if !sel[t.Key] {
			return false
		}
	}
	return true
}

func (p *Page) onTrackToggle(key string) {
	sig := p.trackSignals[key]
	if sig == nil {
		return
	}
	cur := p.trackSel.Peek()
	next := make([]string, 0, len(cur)+1)
	exists := false
	for _, k := range cur {
		if k == key {
			exists = true
		} else {
			next = append(next, k)
		}
	}
	if sig.Peek() && !exists {
		next = append(next, key)
	}
	p.trackSel.Set(next)
}

func (p *Page) trackByKey(key string) (subtitle.Track, bool) {
	for _, t := range p.tracks.Peek() {
		if t.Key == key {
			return t, true
		}
	}
	return subtitle.Track{}, false
}

func (p *Page) onShowAutoChanged() {
	if p.showAuto.Peek() {
		return
	}
	cur := p.trackSel.Peek()
	keep := make([]string, 0, len(cur))
	for _, key := range cur {
		t, ok := p.trackByKey(key)
		if ok && t.IsAutomatic() {
			if sig := p.trackSignals[key]; sig != nil {
				sig.Set(false)
			}
			continue
		}
		keep = append(keep, key)
	}
	p.trackSel.Set(keep)
}

func (p *Page) toggleAllVisible() {
	vis := p.visibleTracksPeek()
	if len(vis) == 0 {
		return
	}
	sel := make(map[string]bool, len(p.trackSel.Peek()))
	for _, key := range p.trackSel.Peek() {
		sel[key] = true
	}
	all := true
	for _, t := range vis {
		if !sel[t.Key] {
			all = false
			break
		}
	}
	for _, t := range vis {
		if all {
			if sig := p.trackSignals[t.Key]; sig != nil {
				sig.Set(false)
			}
			delete(sel, t.Key)
		} else {
			if sig := p.trackSignals[t.Key]; sig != nil {
				sig.Set(true)
			}
			sel[t.Key] = true
		}
	}
	next := make([]string, 0, len(sel))
	for _, t := range p.tracks.Peek() {
		if sel[t.Key] {
			next = append(next, t.Key)
		}
	}
	p.trackSel.Set(next)
}

func (p *Page) selectedTracks() []subtitle.Track {
	sel := make(map[string]bool, len(p.trackSel.Get()))
	for _, key := range p.trackSel.Get() {
		sel[key] = true
	}
	out := make([]subtitle.Track, 0, len(sel))
	for _, t := range p.tracks.Get() {
		if sel[t.Key] {
			out = append(out, t)
		}
	}
	return out
}

func (p *Page) selectedTracksPeek() []subtitle.Track {
	sel := make(map[string]bool, len(p.trackSel.Peek()))
	for _, key := range p.trackSel.Peek() {
		sel[key] = true
	}
	out := make([]subtitle.Track, 0, len(sel))
	for _, t := range p.tracks.Peek() {
		if sel[t.Key] {
			out = append(out, t)
		}
	}
	return out
}

func (p *Page) selectedFormats() []string {
	out := make([]string, 0, 3)
	if p.fmtSRT.Get() {
		out = append(out, "srt")
	}
	if p.fmtTXT.Get() {
		out = append(out, "txt")
	}
	if p.fmtVTT.Get() {
		out = append(out, "vtt")
	}
	return out
}

func (p *Page) selectedFormatsPeek() []string {
	out := make([]string, 0, 3)
	if p.fmtSRT.Peek() {
		out = append(out, "srt")
	}
	if p.fmtTXT.Peek() {
		out = append(out, "txt")
	}
	if p.fmtVTT.Peek() {
		out = append(out, "vtt")
	}
	return out
}

func (p *Page) subDownloadLabel() string {
	count := len(p.selectedTracks()) * len(p.selectedFormats())
	return fmt.Sprintf("▶ 下载字幕（%d）", count)
}

func (p *Page) subDownloadDisabled() bool {
	return p.subRunning.Get() || p.sniffedURL.Get() == "" ||
		len(p.selectedTracks()) == 0 || len(p.selectedFormats()) == 0
}

func (p *Page) onSubtitleDownload() {
	if p.subRunning.Peek() {
		return
	}
	rawURL := p.sniffedURL.Peek()
	if rawURL == "" {
		p.setAlert("请先嗅探视频链接", kit.ToneWarn)
		return
	}
	tracks := p.selectedTracksPeek()
	formats := p.selectedFormatsPeek()
	if len(tracks) == 0 {
		p.setAlert("请至少选择一条字幕轨道", kit.ToneWarn)
		return
	}
	if len(formats) == 0 {
		p.setAlert("请选择字幕导出格式", kit.ToneWarn)
		return
	}
	outDir := p.resolveOutDir()
	c := ui.Current()
	opts := subtitle.Options{
		URL:       rawURL,
		OutputDir: outDir,
		Tracks:    tracks,
		Formats:   formats,
		Remote:    p.remote.Peek(),
		Context:   context.Background(),
		Runner:    p.SubtitleRunner,
		Log: func(msg string) error {
			c.Post(func() { p.appendLog("[字幕] " + msg) })
			return nil
		},
		OnProgress: func(pct float64) {
			c.Post(func() { p.subProgress.Set(pct) })
		},
	}
	p.subRunning.Set(true)
	p.subProgress.Set(0)
	p.appendLog(fmt.Sprintf("▶ 开始下载字幕: %d 条轨道 × %d 种格式", len(tracks), len(formats)))
	p.setAlert("正在下载字幕…", kit.ToneInfo)
	go func() {
		var files []string
		var err error
		if p.SubtitleFunc != nil {
			files, err = p.SubtitleFunc(opts)
		} else {
			files, err = subtitle.DownloadSubtitles(opts)
		}
		c.Post(func() { p.finishSubtitleDownload(files, err, false) })
	}()
}

func (p *Page) onCommentsDownload() {
	if p.subRunning.Peek() {
		return
	}
	rawURL := p.sniffedURL.Peek()
	if rawURL == "" {
		p.setAlert("请先嗅探视频链接", kit.ToneWarn)
		return
	}
	choice := p.commentChoice.Peek()
	var track subtitle.Track
	found := false
	for _, t := range subtitle.CommentTracks(p.tracks.Peek()) {
		if commentTrackLabel(t) == choice {
			track, found = t, true
			break
		}
	}
	if !found {
		p.setAlert("没有可下载的实时评论轨道", kit.ToneWarn)
		return
	}
	outDir := p.resolveOutDir()
	c := ui.Current()
	opts := subtitle.Options{
		URL:       rawURL,
		OutputDir: outDir,
		Tracks:    []subtitle.Track{track},
		Remote:    p.remote.Peek(),
		Context:   context.Background(),
		Runner:    p.SubtitleRunner,
		Log: func(msg string) error {
			c.Post(func() { p.appendLog("[评论] " + msg) })
			return nil
		},
		OnProgress: func(pct float64) {
			c.Post(func() { p.subProgress.Set(pct) })
		},
	}
	p.subRunning.Set(true)
	p.subProgress.Set(0)
	p.appendLog("▶ 开始下载实时评论: " + track.Language)
	p.setAlert("正在下载实时评论…", kit.ToneInfo)
	go func() {
		var files []string
		var err error
		if p.CommentFunc != nil {
			files, err = p.CommentFunc(opts)
		} else {
			files, err = subtitle.DownloadComments(opts)
		}
		c.Post(func() { p.finishSubtitleDownload(files, err, true) })
	}()
}

func (p *Page) finishSubtitleDownload(files []string, err error, comment bool) {
	p.subRunning.Set(false)
	if err != nil {
		label := "字幕下载失败"
		if comment {
			label = "实时评论下载失败"
		}
		p.setAlert(label+": "+err.Error(), kit.ToneError)
		p.appendLog("❌ " + label + ": " + err.Error())
		return
	}
	label := "字幕下载完成"
	if comment {
		label = "实时评论下载完成"
	}
	if len(files) == 0 {
		p.appendLog("✓ " + label + "（未返回文件）")
		p.setAlert(label, kit.ToneSuccess)
		return
	}
	p.appendLog("✓ " + label + ": " + strings.Join(files, "、"))
	p.setAlert(label+"，已保存到: "+strings.Join(files, "、"), kit.ToneSuccess)
}
