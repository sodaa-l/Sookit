package sniffpage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"sookit/internal/config"
	"sookit/internal/download"
	"sookit/internal/paths"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

// doneContext adapts queue.TaskContext.Done to context.Context without an
// extra goroutine, so download.DownloadVideo observes the queue cancellation.
type doneContext struct{ done <-chan struct{} }

func (c doneContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c doneContext) Done() <-chan struct{}       { return c.done }
func (c doneContext) Err() error {
	select {
	case <-c.done:
		return context.Canceled
	default:
		return nil
	}
}
func (c doneContext) Value(any) any { return nil }

func (p *Page) sniffTimeout() time.Duration {
	if p.SniffTimeout > 0 {
		return p.SniffTimeout
	}
	return defaultSniffTimeout
}

func sniffErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "嗅探超时，请检查网络或链接有效（60 秒内未返回视频信息）"
	}
	return err.Error()
}

func (p *Page) callSniff(ctx context.Context, rawURL string) (*sniff.Info, error) {
	var opts *sniff.Options
	if p.app != nil {
		opts = &p.app.SniffOpts
	}
	if p.SniffFunc != nil {
		return p.SniffFunc(ctx, rawURL, opts)
	}
	return sniff.Sniff(ctx, rawURL, opts)
}

// SniffFromBrowser handles a browser-extension "sniff" request. It mirrors the
// legacy sniff_from_browser: an in-flight sniff is rejected, a missing yt-dlp
// is rejected, and success fills the URL field and starts the normal sniff
// flow. The desktop bridge runs it on the UI goroutine and switches to this
// page only after a successful start.
func (p *Page) SniffFromBrowser(rawURL string) (string, error) {
	if p.sniffing.Peek() {
		return "", errors.New("Sookit 正在嗅探其他请求，请完成后再试")
	}
	if p.app == nil || p.app.ToolStatus().Source == "" {
		return "", errors.New("Sookit 尚未安装 yt-dlp，请到设置页下载安装")
	}
	p.url.Set(strings.TrimSpace(rawURL))
	p.startSniff()
	return "Sookit 已在后台开始嗅探", nil
}

// startSniff is the 嗅探 handler. It clears the previous result, starts a new
// generation, and calls SniffFunc/sniff.Sniff in a goroutine.
func (p *Page) startSniff() {
	rawURL := strings.TrimSpace(p.url.Peek())
	if rawURL == "" {
		p.setAlert("请先输入视频链接", kit.ToneWarn)
		p.appendLog("请输入视频链接")
		return
	}
	if p.sniffing.Peek() {
		return
	}
	gen := p.gen.Add(1)
	p.cancelCoverFallback()
	ctx, cancel := context.WithTimeout(context.Background(), p.sniffTimeout())
	p.cancelMu.Lock()
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel = cancel
	p.cancelMu.Unlock()

	p.sniffing.Set(true)
	p.failed.Set(false)
	p.sniffErr.Set("")
	p.clearAlert()
	p.info.Set(nil)
	p.sniffedURL.Set("")
	p.viewOpts.Set(sniff.ViewOptions{})
	p.videoRows.Set(nil)
	p.audioRows.Set(nil)
	p.selKind.Set("")
	p.selIndex.Set(-1)
	p.tableFormats.Set(nil)
	p.tableSignals = map[string]*ui.Signal[bool]{}
	p.tableSel.Set(nil)
	p.customSpec.Set("")
	p.resetTracks()
	p.contentTab.Set(0)
	p.cover.Set(nil)
	p.coverData = nil
	p.coverLoading.Set(false)
	p.coverFailed.Set(false)
	p.lastKey, p.lastTaskID = "", ""

	// Like the legacy page, a YouTube id lets us fetch the best thumbnail
	// before yt-dlp returns.
	if thumbs := sniff.GetThumbnailsList(rawURL); len(thumbs) > 0 {
		p.setCoverThumbs(thumbs)
		p.appendLog(fmt.Sprintf("找到 %d 个封面分辨率", len(thumbs)))
		p.startCoverLoad(gen, thumbs)
	} else {
		p.setCoverThumbs(nil)
	}
	p.appendLog("▶ 正在嗅探视频信息...")

	c := ui.Current()
	go func() {
		info, err := p.callSniff(ctx, rawURL)
		c.Post(func() { p.finishSniff(gen, rawURL, info, err) })
	}()
}

// onSniffButton toggles the primary URL-bar action: idle starts a sniff,
// while a sniff is in flight the same button becomes "停止嗅探".
func (p *Page) onSniffButton() {
	if p.sniffing.Peek() {
		p.stopSniff()
		return
	}
	p.startSniff()
}

// stopSniff cancels the in-flight sniff (the yt-dlp process tree is killed by
// the context-aware sniff runner), invalidates its generation so a late
// result/error can never touch this round's UI or fire a failure
// notification, and resets the page so another sniff can start immediately.
func (p *Page) stopSniff() {
	if !p.sniffing.Peek() {
		return
	}
	p.gen.Add(1)
	p.cancelMu.Lock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.cancelMu.Unlock()
	p.cancelCoverFallback()
	p.sniffing.Set(false)
	p.failed.Set(false)
	p.sniffErr.Set("")
	p.setAlert("嗅探已停止", kit.ToneInfo)
	p.appendLog("嗅探已停止")
}

func (p *Page) finishSniff(gen uint64, rawURL string, info *sniff.Info, err error) {
	if p.gen.Load() != gen {
		return
	}
	p.cancelMu.Lock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.cancelMu.Unlock()
	p.sniffing.Set(false)
	if err != nil {
		msg := sniffErrorText(err)
		p.failed.Set(true)
		p.sniffErr.Set(msg)
		p.info.Set(nil)
		p.sniffedURL.Set("")
		p.setAlert("嗅探失败: "+truncateRunes(msg, 300), kit.ToneError)
		p.appendLog("嗅探失败: " + msg)
		p.notify("嗅探失败", rawURL+"\n"+truncateRunes(msg, 200))
		return
	}
	if info == nil {
		info = &sniff.Info{}
	}
	p.failed.Set(false)
	p.sniffErr.Set("")
	p.info.Set(info)
	p.sniffedURL.Set(rawURL)
	p.buildOptions(info)
	p.buildTable(info)
	p.buildTracks(info)
	count := len(info.Formats)
	p.appendLog(fmt.Sprintf("嗅探完成，共 %d 个格式", count))
	if count == 0 {
		p.setAlert("该视频暂无可用下载格式，但仍可下载封面", kit.ToneWarn)
	} else {
		p.clearAlert()
	}
	if len(info.Thumbnails) > 0 {
		p.setCoverThumbs(info.Thumbnails)
	}
	if p.cover.Peek() == nil && !p.coverLoading.Peek() && len(p.coverThumbs) > 0 {
		p.startCoverLoad(gen, p.coverThumbs)
	}
	title := info.Title
	if title == "" {
		title = rawURL
	}
	p.notify("嗅探成功", fmt.Sprintf("%s\n频道: %s · 时长: %s · 可用格式 %d 个", title, displayChannel(info), formatDuration(info.Duration), count))
}

func (p *Page) buildOptions(info *sniff.Info) {
	opts := sniff.BuildViewOptions(info)
	p.viewOpts.Set(opts)
	cols := sharedOptionColumns(len(opts.Video), len(opts.Audio))
	p.videoRows.Set(buildOptionRows(sniff.OptionKindVideo, opts.Video, cols))
	p.audioRows.Set(buildOptionRows(sniff.OptionKindAudio, opts.Audio, cols))
	if kind, idx, ok := opts.DefaultSelection(); ok {
		p.selKind.Set(kind)
		p.selIndex.Set(idx)
	} else {
		p.selKind.Set("")
		p.selIndex.Set(-1)
	}
}

func (p *Page) buildTable(info *sniff.Info) {
	sorted := sortFormats(info.Formats)
	signals := make(map[string]*ui.Signal[bool], len(sorted))
	for _, f := range sorted {
		signals[f.FormatID] = ui.NewSignal(false)
	}
	firstVA, firstVideo, firstAudio := -1, -1, -1
	for i, f := range sorted {
		switch f.Type {
		case sniff.TypeVideoAudio:
			if firstVA < 0 {
				firstVA = i
			}
		case sniff.TypeVideoOnly:
			if firstVideo < 0 {
				firstVideo = i
			}
		case sniff.TypeAudioOnly:
			if firstAudio < 0 {
				firstAudio = i
			}
		}
	}
	if firstVA >= 0 {
		signals[sorted[firstVA].FormatID].Set(true)
	} else {
		if firstVideo >= 0 {
			signals[sorted[firstVideo].FormatID].Set(true)
		}
		if firstAudio >= 0 {
			signals[sorted[firstAudio].FormatID].Set(true)
		}
	}
	p.tableSignals = signals
	p.tableFormats.Set(sorted)
	p.customSpec.Set("")
	p.syncTableSel()
}

func (p *Page) setViewMode(mode string) {
	if mode != ViewDefault && mode != ViewTable {
		return
	}
	if p.viewMode.Peek() == mode {
		return
	}
	p.viewMode.Set(mode)
	if p.app != nil && p.app.Cfg != nil {
		if err := p.app.Cfg.SaveSniffView(mode); err != nil {
			p.appendLog("保存视图偏好失败: " + err.Error())
		}
	}
}

func (p *Page) selectOption(kind string, index int) {
	p.selKind.Set(kind)
	p.selIndex.Set(index)
}

func (p *Page) selectedOption() (sniff.ViewOption, bool) {
	opts := p.viewOpts.Get()
	kind := p.selKind.Get()
	idx := p.selIndex.Get()
	if kind == sniff.OptionKindVideo && idx >= 0 && idx < len(opts.Video) {
		return opts.Video[idx], true
	}
	if kind == sniff.OptionKindAudio && idx >= 0 && idx < len(opts.Audio) {
		return opts.Audio[idx], true
	}
	return sniff.ViewOption{}, false
}

func (p *Page) selectedOptionPeek() (sniff.ViewOption, bool) {
	opts := p.viewOpts.Peek()
	kind := p.selKind.Peek()
	idx := p.selIndex.Peek()
	if kind == sniff.OptionKindVideo && idx >= 0 && idx < len(opts.Video) {
		return opts.Video[idx], true
	}
	if kind == sniff.OptionKindAudio && idx >= 0 && idx < len(opts.Audio) {
		return opts.Audio[idx], true
	}
	return sniff.ViewOption{}, false
}

func (p *Page) onFormatToggle(id string) {
	sig := p.tableSignals[id]
	if sig == nil {
		return
	}
	if sig.Peek() {
		f, ok := p.formatByID(id)
		if ok {
			// Toggle happens on the checkbox before this hook runs: sig is now
			// selected. A combined video+audio format is a complete download,
			// while standalone video-only/audio-only streams are merge parts.
			// They are alternative modes, so selecting either side deselects
			// the other side. Standalone video+audio may still pair up, and
			// same-kind alternatives stay mutually exclusive.
			switch f.Type {
			case sniff.TypeVideoAudio:
				for otherID, otherSig := range p.tableSignals {
					if otherID == id || otherSig == nil || !otherSig.Peek() {
						continue
					}
					if other, ok := p.formatByID(otherID); ok {
						switch other.Type {
						case sniff.TypeVideoAudio, sniff.TypeVideoOnly, sniff.TypeAudioOnly:
							otherSig.Set(false)
						}
					}
				}
			case sniff.TypeVideoOnly, sniff.TypeAudioOnly:
				for otherID, otherSig := range p.tableSignals {
					if otherID == id || otherSig == nil || !otherSig.Peek() {
						continue
					}
					if other, ok := p.formatByID(otherID); ok && (other.Type == f.Type || other.Type == sniff.TypeVideoAudio) {
						otherSig.Set(false)
					}
				}
			}
		}
	}
	p.syncTableSel()
}

func (p *Page) formatByID(id string) (sniff.Format, bool) {
	for _, f := range p.tableFormats.Peek() {
		if f.FormatID == id {
			return f, true
		}
	}
	return sniff.Format{}, false
}

func (p *Page) syncTableSel() {
	ids := make([]string, 0)
	for _, f := range p.tableFormats.Peek() {
		if sig := p.tableSignals[f.FormatID]; sig != nil && sig.Peek() {
			ids = append(ids, f.FormatID)
		}
	}
	p.tableSel.Set(ids)
}

// needsMergeWarning mirrors the legacy _predict_mkv_merge: only exactly one
// video-only plus one audio-only stream can trigger the mkv warning.
func (p *Page) needsMergeWarning(ids []string) bool {
	if len(ids) != 2 {
		return false
	}
	byID := map[string]sniff.Format{}
	for _, f := range p.tableFormats.Peek() {
		byID[f.FormatID] = f
	}
	a, okA := byID[ids[0]]
	b, okB := byID[ids[1]]
	if !okA || !okB {
		return false
	}
	var v, aFmt sniff.Format
	switch {
	case a.Type == sniff.TypeVideoOnly && b.Type == sniff.TypeAudioOnly:
		v, aFmt = a, b
	case b.Type == sniff.TypeVideoOnly && a.Type == sniff.TypeAudioOnly:
		v, aFmt = b, a
	default:
		return false
	}
	return !sniff.IsStandardPair(v.VCodec, aFmt.ACodec)
}

// specForSelection joins the selected format ids. When exactly one audio-only
// and one video-only stream are selected the video stream is put first
// (yt-dlp's conventional "video+audio" spelling) even though the table lists
// audio-only rows first.
func (p *Page) specForSelection(ids []string) string {
	if len(ids) == 2 {
		a, okA := p.formatByID(ids[0])
		b, okB := p.formatByID(ids[1])
		if okA && okB && a.Type == sniff.TypeAudioOnly && b.Type == sniff.TypeVideoOnly {
			return b.FormatID + "+" + a.FormatID
		}
	}
	return strings.Join(ids, "+")
}

func (p *Page) mediaSummary() string {
	if p.info.Get() == nil {
		// Keep the summary element as the flexible gap before the download
		// action, but do not show a redundant "尚未嗅探" label.
		return ""
	}
	if p.viewMode.Get() == ViewDefault {
		if opt, ok := p.selectedOption(); ok {
			// Default view is a single-choice human-facing picker: show only
			// whether the choice is a video or audio option plus its
			// resolution/bitrate title. Raw format IDs stay in download metadata.
			kind := "视频"
			if p.selKind.Get() == sniff.OptionKindAudio {
				kind = "音频"
			}
			return fmt.Sprintf("已选: %s %s", kind, opt.Title)
		}
		return "请先选择一个画质或音质"
	}
	if spec := strings.TrimSpace(p.customSpec.Get()); spec != "" {
		return "使用自定义格式: " + spec
	}
	ids := p.tableSel.Get()
	if len(ids) == 0 {
		return "请至少勾选一个格式"
	}
	// The bottom bar shows only what is selected. The former
	// "· 预测合并扩展名: <ext>" suffix was redundant UI copy (download/merge
	// behavior still comes from the selected formats, not from this label).
	return "已选: " + strings.Join(ids, " + ")
}

// onDownloadClick validates the current selection and either enqueues or asks
// for confirmation of a non-standard merge.
func (p *Page) onDownloadClick() {
	if p.submitting.Peek() {
		return
	}
	if p.info.Peek() == nil {
		p.setAlert("请先嗅探视频链接", kit.ToneWarn)
		return
	}
	var spec string
	if p.viewMode.Peek() == ViewDefault {
		opt, ok := p.selectedOptionPeek()
		if !ok {
			p.setAlert("请先选择一个画质或音质", kit.ToneWarn)
			p.appendLog("请先选择一个画质或音质")
			return
		}
		spec = strings.TrimSpace(opt.Spec)
	} else if custom := strings.TrimSpace(p.customSpec.Peek()); custom != "" {
		spec = custom
	} else {
		ids := p.tableSel.Peek()
		if len(ids) == 0 {
			p.setAlert("请至少勾选一个格式", kit.ToneWarn)
			p.appendLog("请至少勾选一个格式")
			return
		}
		if p.needsMergeWarning(ids) {
			p.pendingSpec = p.specForSelection(ids)
			p.confirmOpen.Set(true)
			return
		}
		spec = p.specForSelection(ids)
	}
	if spec == "" {
		p.setAlert("请先选择一个画质或音质", kit.ToneWarn)
		return
	}
	p.enqueueDownload(spec)
}

func (p *Page) downloadConfig() config.DownloadConfig {
	if p.app != nil && p.app.Cfg != nil {
		return p.app.Cfg.LoadDownloadConfig()
	}
	return config.DownloadConfig{ConcurrentFragments: config.FragmentDefault, UseAria2c: true, Aria2cConnections: 16}
}

func (p *Page) resolveOutDir() string {
	if dir := strings.TrimSpace(p.outDir.Peek()); dir != "" {
		return dir
	}
	if p.app != nil {
		return p.app.DefaultDownloadDir()
	}
	return paths.DownloadsDir()
}

// BrowserDownloadSettings returns the sniff page's current save directory
// (resolved to the default Downloads folder when the field is empty) and its
// "增强嗅探 (使用 ejs)" switch for a browser download_best request. Call it on
// the UI goroutine, as the desktop bridge does through the shell host.
func (p *Page) BrowserDownloadSettings() (outDir string, remote bool) {
	return p.resolveOutDir(), p.remote.Peek()
}

func (p *Page) bestCoverURL() string {
	if len(p.coverThumbs) > 0 && p.coverThumbs[0].URL != "" {
		return p.coverThumbs[0].URL
	}
	if info := p.info.Peek(); info != nil && len(info.Thumbnails) > 0 {
		return info.Thumbnails[0].URL
	}
	if id := sniff.ExtractYouTubeID(p.url.Peek()); id != "" {
		if thumbs := sniff.BuildThumbnails(id); len(thumbs) > 0 {
			return thumbs[0].URL
		}
	}
	return ""
}

// enqueueDownload builds the TaskSpec with the real download.DownloadVideo
// executor and submits it through EnqueueFunc/app.Queue in a goroutine.
func (p *Page) enqueueDownload(spec string) {
	info := p.info.Peek()
	if info == nil {
		p.setAlert("请先嗅探视频链接", kit.ToneWarn)
		return
	}
	rawURL := strings.TrimSpace(p.sniffedURL.Peek())
	if rawURL == "" {
		rawURL = strings.TrimSpace(p.url.Peek())
	}
	if rawURL == "" {
		p.setAlert("请先输入视频链接", kit.ToneWarn)
		return
	}
	key := rawURL + "|" + spec
	if p.lastTaskID != "" && p.lastKey == key {
		active := true
		if p.app != nil && p.app.Queue != nil {
			if snap, ok := p.app.Queue.Get(p.lastTaskID); ok {
				active = snap.Status == queue.TaskStatusWaiting || snap.Status == queue.TaskStatusRunning || snap.Status == queue.TaskStatusPaused
			} else {
				active = false
			}
		}
		if active {
			p.setAlert("相同下载任务已在队列中，请勿重复提交", kit.ToneInfo)
			p.appendLog("相同下载任务已在队列中，请勿重复提交")
			return
		}
	}
	outDir := p.resolveOutDir()
	cfg := p.downloadConfig()
	remote := p.remote.Peek()
	title := strings.TrimSpace(info.Title)
	if title == "" {
		if id := sniff.ExtractYouTubeID(rawURL); id != "" {
			title = "视频下载 - " + id
		} else {
			title = "视频下载"
		}
	}
	metadata := map[string]any{
		"title":       title,
		"channel":     info.Channel,
		"duration":    info.Duration,
		"cover_url":   p.bestCoverURL(),
		"url":         rawURL,
		"format_spec": spec,
		"out_dir":     outDir,
	}
	if len(p.coverData) > 0 {
		metadata["cover_data"] = append([]byte(nil), p.coverData...)
	}
	task := queue.TaskSpec{
		TaskType:  queue.TaskTypeYTDLP,
		Title:     title,
		Metadata:  metadata,
		OutputDir: outDir,
		Executor:  p.downloadExecutor(rawURL, spec, outDir, remote, cfg),
	}
	p.appendLog("下载格式: " + spec)
	p.appendLog("保存到: " + outDir)
	p.submitting.Set(true)
	p.setAlert("正在加入下载队列…", kit.ToneInfo)
	c := ui.Current()
	go func() {
		var snap queue.TaskSnapshot
		var err error
		switch {
		case p.EnqueueFunc != nil:
			snap, err = p.EnqueueFunc(task)
		case p.app != nil && p.app.Queue != nil:
			snap, err = p.app.Queue.AddTask(task)
		default:
			err = errors.New("任务队列不可用")
		}
		c.Post(func() {
			p.submitting.Set(false)
			if err != nil {
				p.setAlert("加入下载队列失败: "+err.Error(), kit.ToneError)
				p.appendLog("加入下载队列失败: " + err.Error())
				return
			}
			p.lastKey, p.lastTaskID = key, snap.TaskID
			p.setAlert("任务已加入队列: "+title, kit.ToneSuccess)
			p.appendLog("任务已加入队列: " + title)
		})
	}()
}

// downloadExecutor wires queue.TaskContext to download.DownloadVideo.
func (p *Page) downloadExecutor(rawURL, spec, outDir string, remote bool, cfg config.DownloadConfig) queue.Executor {
	return func(ctx *queue.TaskContext) error {
		res, err := download.DownloadVideo(download.Options{
			URL:                 rawURL,
			FormatSpec:          spec,
			OutputDir:           outDir,
			Workspace:           ctx.WorkspaceDir(),
			RemoteComponents:    remote,
			ConcurrentFragments: cfg.ConcurrentFragments,
			UseAria2c:           cfg.UseAria2c,
			Aria2cConnections:   cfg.Aria2cConnections,
			Ctx:                 doneContext{done: ctx.Done()},
			Log:                 ctx.Log,
			OnProcess:           ctx.SetProcess,
		})
		if err != nil {
			return err
		}
		ctx.SetOutputs(res.Files)
		return nil
	}
}

// openOutDir opens the resolved save directory in Explorer. It only runs on
// the UI thread and reports a missing directory via the page alert instead of
// asking Explorer to open an invalid path.
func (p *Page) openOutDir() {
	dir := strings.TrimSpace(p.resolveOutDir())
	if dir == "" {
		return
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		p.setAlert("保存目录不存在: "+dir, kit.ToneWarn)
		return
	}
	if p.OpenFolderFunc != nil {
		p.OpenFolderFunc(dir)
		return
	}
	if p.app != nil {
		p.app.OpenFolder(dir)
	}
}

func (p *Page) browseOutDir() {
	if p.browsing.Peek() {
		return
	}
	start := p.resolveOutDir()
	c := ui.Current()
	if p.PickDirFunc != nil {
		pick := p.PickDirFunc
		p.browsing.Set(true)
		go func() {
			dir, err := pick(start)
			c.Post(func() {
				p.browsing.Set(false)
				p.applyPickedDir(dir, err)
			})
		}()
		return
	}
	// Build dialog options on the UI thread; Dialog.Open blocks so it runs in
	// a goroutine and writes the result back through Post.
	opts := mygo.OpenDialogOptions{Title: "选择下载保存目录", DefaultPath: start, Directory: true}
	p.browsing.Set(true)
	go func() {
		dirs, err := mygo.Dialog.Open(opts)
		var dir string
		if err == nil && len(dirs) > 0 {
			dir = dirs[0]
		}
		c.Post(func() {
			p.browsing.Set(false)
			p.applyPickedDir(dir, err)
		})
	}()
}

func (p *Page) applyPickedDir(dir string, err error) {
	if err != nil {
		p.setAlert("选择目录失败: "+err.Error(), kit.ToneError)
		p.appendLog("选择目录失败: " + err.Error())
		return
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	p.outDir.Set(dir)
	p.appendLog("保存目录: " + dir)
}

func (p *Page) setCoverThumbs(thumbs []sniff.Thumbnail) {
	kept := make([]sniff.Thumbnail, 0, len(thumbs))
	for _, t := range thumbs {
		if strings.TrimSpace(t.URL) != "" {
			kept = append(kept, t)
		}
	}
	p.coverThumbs = kept
	labels := coverLabels(kept)
	if len(labels) == 0 {
		p.coverOptions.Set([]string{"无可用封面"})
		p.coverChoice.Set("无可用封面")
		return
	}
	p.coverOptions.Set(labels)
	p.coverChoice.Set(labels[0])
}

func (p *Page) selectedCoverIndex() int {
	if len(p.coverThumbs) == 0 {
		return -1
	}
	choice := p.coverChoice.Peek()
	for i, label := range coverLabels(p.coverThumbs) {
		if label == choice {
			return i
		}
	}
	return 0
}

func (p *Page) defaultThumb(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("封面数据为空")
	}
	return data, nil
}

func (p *Page) fetchThumb(ctx context.Context, rawURL string) ([]byte, error) {
	if p.ThumbFunc != nil {
		return p.ThumbFunc(ctx, rawURL)
	}
	return p.defaultThumb(ctx, rawURL)
}

// startCoverLoad tries the thumbnail URLs in order (best first, then the
// legacy fallback tiers). Bytes are decoded on the UI thread and stale
// generations are discarded.
func (p *Page) startCoverLoad(gen uint64, thumbs []sniff.Thumbnail) {
	urls := make([]string, 0, len(thumbs))
	for _, t := range thumbs {
		if strings.TrimSpace(t.URL) != "" {
			urls = append(urls, t.URL)
		}
	}
	if len(urls) == 0 {
		return
	}
	p.coverLoading.Set(true)
	c := ui.Current()
	go func() {
		var data []byte
		var lastErr error
		for _, rawURL := range urls {
			if p.gen.Load() != gen {
				return
			}
			b, err := p.fetchThumb(context.Background(), rawURL)
			if err == nil && len(b) > 0 {
				data = b
				break
			}
			if err == nil {
				err = errors.New("封面数据为空")
			}
			lastErr = err
			u, e := rawURL, err
			c.Post(func() {
				if p.gen.Load() == gen {
					p.appendLog(fmt.Sprintf("封面加载失败（%s）: %v；尝试下一档", u, e))
				}
			})
		}
		if len(data) == 0 {
			c.Post(func() {
				if p.gen.Load() != gen {
					return
				}
				p.coverLoading.Set(false)
				p.coverFailed.Set(true)
				if lastErr != nil {
					p.appendLog("封面加载失败: " + lastErr.Error())
				}
				p.maybeStartCoverFallback(gen)
			})
			return
		}
		c.Post(func() {
			if p.gen.Load() != gen {
				return
			}
			p.coverLoading.Set(false)
			bmp, err := ui.DecodeBitmap(data)
			if err != nil {
				p.coverFailed.Set(true)
				p.appendLog("封面解码失败: " + err.Error())
				p.maybeStartCoverFallback(gen)
				return
			}
			p.coverFailed.Set(false)
			p.coverData = append([]byte(nil), data...)
			p.cover.Set(bmp)
		})
	}()
}

func (p *Page) reserveCoverPath(outDir, base, ext string) (string, error) {
	p.coverMu.Lock()
	defer p.coverMu.Unlock()
	for i := 0; i < 10000; i++ {
		suffix := ""
		if i > 0 {
			suffix = fmt.Sprintf("_%d", i)
		}
		name := base + "_cover" + suffix + ext
		path := filepath.Join(outDir, name)
		key := strings.ToLower(filepath.Clean(path))
		if p.coverPaths[key] {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		p.coverPaths[key] = true
		return path, nil
	}
	return "", errors.New("无法生成不重复的封面文件名")
}

func (p *Page) releaseCoverPath(path string) {
	if path == "" {
		return
	}
	p.coverMu.Lock()
	delete(p.coverPaths, strings.ToLower(filepath.Clean(path)))
	p.coverMu.Unlock()
}

// startCoverSave downloads the chosen thumbnail tier to outDir with a unique
// {safeTitle}_cover{ext} file name, like the legacy 下载封面 button.
func (p *Page) startCoverSave() {
	if p.coverSaving.Peek() {
		return
	}
	idx := p.selectedCoverIndex()
	if idx < 0 || idx >= len(p.coverThumbs) {
		p.setAlert("请先选择一个封面分辨率", kit.ToneWarn)
		return
	}
	rawURL := p.coverThumbs[idx].URL
	outDir := p.resolveOutDir()
	base := coverBaseName(p.info.Peek(), p.url.Peek())
	ext := coverExtension(rawURL)
	p.coverSaving.Set(true)
	c := ui.Current()
	go func() {
		path, err := p.reserveCoverPath(outDir, base, ext)
		if err == nil {
			if mkErr := os.MkdirAll(outDir, 0o755); mkErr != nil {
				err = mkErr
			}
		}
		if err == nil {
			p.logFrom(c, "▶ 开始下载封面: "+filepath.Base(path))
			var data []byte
			data, err = p.fetchThumb(context.Background(), rawURL)
			if err == nil && len(data) == 0 {
				err = errors.New("封面数据为空")
			}
			if err == nil {
				err = os.WriteFile(path, data, 0o644)
			}
		}
		c.Post(func() {
			p.coverSaving.Set(false)
			p.releaseCoverPath(path)
			if err != nil {
				p.setAlert("封面下载失败: "+err.Error(), kit.ToneError)
				p.appendLog("封面下载失败: " + err.Error())
				return
			}
			p.setAlert("封面下载完成，已保存到: "+path, kit.ToneSuccess)
			p.appendLog("✓ 封面下载完成: " + path)
		})
	}()
}

func (p *Page) logFrom(c *ui.Context, line string) {
	c.Post(func() { p.appendLog(line) })
}

func (p *Page) setAlert(text, tone string) {
	p.alertText.Set(text)
	p.alertTone.Set(tone)
}

func (p *Page) clearAlert() {
	p.alertText.Set("")
	p.alertTone.Set("")
}

func (p *Page) appendLog(line string) {
	line = logTimestamp() + " " + line
	cur := p.logs.Peek()
	next := make([]string, 0, len(cur)+1)
	if len(cur) >= maxLogLines {
		next = append(next, cur[len(cur)-maxLogLines+1:]...)
	} else {
		next = append(next, cur...)
	}
	next = append(next, line)
	p.logs.Set(next)
}

func (p *Page) notify(title, body string) {
	if p.app != nil {
		p.app.Notify(title, body, func() { p.app.ShowPage("sniff") })
	}
}

// handleDroppedFiles rejects local files dropped on the URL page with a clear
// warning instead of treating a path as a video link. A page-level file drop
// target also makes MyGo route drops even when no input happens to be under
// the pointer.
func (p *Page) handleDroppedFiles(files []string) {
	_ = files
	p.setAlert("仅支持拖入网页链接（文本或链接），不支持本地文件", kit.ToneWarn)
	p.appendLog("已忽略拖入的本地文件：视频嗅探仅接受链接")
}

// handleDroppedText fills the URL field with a dragged link or single-line
// link text. Empty, multi-line or binary payloads produce a readable warning.
func (p *Page) handleDroppedText(drop transfer.Drop) {
	link := kit.DroppedText(drop)
	if link == "" {
		p.setAlert("拖入的内容不是有效链接，请拖入网页链接文本", kit.ToneWarn)
		return
	}
	p.url.Set(link)
	p.setAlert("", kit.ToneInfo)
}
