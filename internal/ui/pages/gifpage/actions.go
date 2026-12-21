package gifpage

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sookit/internal/config"
	"sookit/internal/gifconv"
	"sookit/internal/paths"
	"sookit/internal/queue"
	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

var (
	xStatusRe    = regexp.MustCompile(`(?:x\.com|twitter\.com)/.+/status/\d+`)
	xStatusIDRe  = regexp.MustCompile(`/status/(\d+)`)
	xMediaPathRe = regexp.MustCompile(`/(?:video|photo)/\d+`)
)

// --- small helpers ---------------------------------------------------------

func (p *Page) parseTimeout() time.Duration {
	if p.ParseTimeout > 0 {
		return p.ParseTimeout
	}
	return defaultParseTimeout
}

func (p *Page) coverTimeout() time.Duration {
	if p.CoverTimeout > 0 {
		return p.CoverTimeout
	}
	return defaultCoverTimeout
}

func (p *Page) cleanURL(raw string) string {
	if p.Normalize != nil {
		return strings.TrimSpace(p.Normalize(raw))
	}
	return strings.TrimSpace(xMediaPathRe.ReplaceAllString(raw, ""))
}

func cleanOutDir(raw string) string {
	s := strings.TrimSpace(raw)
	for len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			s = strings.TrimSpace(s[1 : len(s)-1])
			continue
		}
		break
	}
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

func (p *Page) defaultOutDir() string {
	if p.app != nil {
		if d := strings.TrimSpace(p.app.DefaultDownloadDir()); d != "" {
			return d
		}
	}
	return paths.DownloadsDir()
}

func (p *Page) downloadConfig() config.DownloadConfig {
	if p.app == nil || p.app.Cfg == nil {
		return config.DownloadConfig{ConcurrentFragments: config.FragmentDefault, UseAria2c: true, Aria2cConnections: 16}
	}
	return p.app.Cfg.LoadDownloadConfig()
}

func (p *Page) uiContext() *ui.Context {
	p.uiMu.Lock()
	defer p.uiMu.Unlock()
	return p.uiCtx
}

// setAlert replaces the persistent alert; an empty text hides it.
func (p *Page) setAlert(text, tone string) {
	p.alertText.Set(text)
	p.alertTone.Set(tone)
}

func (p *Page) clearAlert() {
	p.alertText.Set("")
	p.alertTone.Set(kit.ToneInfo)
}

func (p *Page) warn(msg string) {
	p.setAlert(msg, kit.ToneWarn)
	p.status.Set("")
}

// appendLog keeps a bounded internal log for diagnostics only; it is not
// rendered anywhere on the page (the page shows alerts and a status line).
func (p *Page) appendLog(line string) {
	line = formatTime(time.Now()) + " " + line
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if len(p.logs) >= maxLogLines {
		p.logs = append(p.logs[len(p.logs)-maxLogLines+1:], line)
		return
	}
	p.logs = append(p.logs, line)
}

// logSnapshot returns a copy of the internal diagnostics log.
func (p *Page) logSnapshot() []string {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	return append([]string(nil), p.logs...)
}

// --- custom parameters -----------------------------------------------------

func (p *Page) onQualityChanged(v, prev string) {
	if v == "" {
		return
	}
	if v == labelCustom {
		p.openCustomDialog()
		return
	}
	p.lastPreset = v
	p.refreshCustomSummary()
}

func (p *Page) refreshCustomSummary() {
	if p.quality.Peek() != labelCustom {
		p.customSummary.Set("")
		return
	}
	p.customSummary.Set(summaryFor(p.customParams.Peek()))
}

func (p *Page) openCustomDialog() {
	if p.customOpen.Peek() {
		return
	}
	if params := p.customParams.Peek(); params != nil {
		p.customWidth.Set(strconv.Itoa(params.Width))
		p.customFPS.Set(formatFPS(params.FpsCap))
		colors := strconv.Itoa(params.Colors)
		ok := false
		for _, c := range colorOptions {
			if c == colors {
				ok = true
				break
			}
		}
		if !ok {
			colors = "128"
		}
		p.customColors.Set(colors)
		p.customDither.Set(ditherLabelFor(params.DitherOrDefault()))
	} else {
		p.customWidth.Set("")
		p.customFPS.Set("")
		p.customColors.Set("128")
		p.customDither.Set(labelDitherNone)
	}
	p.customErr.Set("")
	p.refreshCustomSummary()
	p.customOpen.Set(true)
}

func (p *Page) cancelCustom() {
	p.customOpen.Set(false)
	p.handleCustomDismissed()
}

// handleCustomDismissed is used both by the 取消 button and when the dialog is
// dismissed with Escape or a click on the backdrop. An uncommitted custom
// selection falls back to the last committed preset; committed custom params
// and their selection are kept.
func (p *Page) handleCustomDismissed() {
	p.customErr.Set("")
	if p.customParams.Peek() == nil && p.quality.Peek() == labelCustom {
		q := p.lastPreset
		if q == "" || q == labelCustom {
			q = labelHigh
		}
		p.quality.Set(q)
		p.lastPreset = q
	}
	p.refreshCustomSummary()
}

func (p *Page) applyCustom() {
	params, err := p.readCustomParams()
	if err != nil {
		p.customErr.Set(err.Error())
		p.appendLog("自定义参数校验失败: " + err.Error())
		return
	}
	p.customParams.Set(&params)
	p.customErr.Set("")
	p.refreshCustomSummary()
	p.customOpen.Set(false)
	p.appendLog("自定义参数已确认: " + summaryFor(&params))
}

// readCustomParams turns the dialog fields into validated CustomParams. Errors
// are specific and leave the dialog open.
func (p *Page) readCustomParams() (gifconv.CustomParams, error) {
	var out gifconv.CustomParams
	wRaw := strings.TrimSpace(p.customWidth.Peek())
	if wRaw == "" {
		return out, errors.New("请填写自定义宽度")
	}
	w, err := strconv.Atoi(wRaw)
	if err != nil {
		return out, errors.New("宽度须为 2~99999 的整数")
	}
	if w < 2 || w > 99999 {
		return out, fmt.Errorf("宽度必须在 2~99999 之间，当前: %d", w)
	}
	fRaw := strings.TrimSpace(p.customFPS.Peek())
	if fRaw == "" {
		return out, errors.New("请填写帧率上限")
	}
	fps, err := strconv.ParseFloat(fRaw, 64)
	if err != nil || math.IsNaN(fps) || math.IsInf(fps, 0) {
		return out, errors.New("帧率上限须为有效数字")
	}
	if fps < 0.1 || fps > 240 {
		return out, fmt.Errorf("帧率上限必须在 0.1~240 之间，当前: %s", fRaw)
	}
	if math.Abs(fps*100-math.Round(fps*100)) > 1e-7 {
		return out, fmt.Errorf("帧率上限最多保留两位小数，当前: %s", fRaw)
	}
	colors, err := strconv.Atoi(p.customColors.Peek())
	if err != nil {
		return out, fmt.Errorf("色数无效: %s", p.customColors.Peek())
	}
	dither := ditherValues[p.customDither.Peek()]
	if dither == "" {
		dither = gifconv.DitherNone
	}
	out = gifconv.CustomParams{Width: w, FpsCap: fps, Colors: colors, Dither: dither}
	if err := out.Validate(); err != nil {
		return out, err
	}
	return out, nil
}

// --- parsing ---------------------------------------------------------------

func (p *Page) startParse() {
	if p.parsing.Peek() {
		return
	}
	p.beginParse(strings.TrimSpace(p.url.Peek()))
}

// ParseFromBrowser handles a browser-extension "parse_gif" request on the UI
// goroutine. Like the legacy parse_from_browser it accepts an X status URL,
// fills the URL field and starts parsing; an in-flight parse is superseded
// (generation bump + cancel), not rejected as busy.
func (p *Page) ParseFromBrowser(rawURL string) (string, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return "", errors.New("请输入链接")
	}
	if !xStatusRe.MatchString(raw) {
		return "", errors.New("请输入 X/Twitter 状态链接（含 /status/<id>）")
	}
	p.url.Set(raw)
	p.beginParse(raw)
	return "已在 Sookit 动图页开始解析", nil
}

func (p *Page) beginParse(raw string) {
	if raw == "" {
		p.warn("请输入链接")
		return
	}
	if !xStatusRe.MatchString(raw) {
		p.warn("请输入 X/Twitter 状态链接（含 /status/<id>）")
		return
	}
	clean := p.cleanURL(raw)
	gen := p.gen.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), p.parseTimeout())
	p.cancelMu.Lock()
	if p.parseCancel != nil {
		p.parseCancel()
	}
	if p.coverCancel != nil {
		p.coverCancel()
	}
	p.parseCancel = cancel
	p.coverCancel = nil
	p.cancelMu.Unlock()

	p.parsing.Set(true)
	p.parsedURL = ""
	p.lastTitle, p.lastChannel = "", ""
	p.pending = nil
	p.confirmOpen.Set(false)
	p.coverBytes = map[int][]byte{}
	p.cards.Set(nil)
	p.refreshSelection()
	p.setStatus("")
	p.clearAlert()
	p.appendLog("正在解析条目列表（读取标题/封面，不下载媒体）...")

	fetch := p.Fetch
	if fetch == nil {
		fetch = p.defaultFetch
	}
	c := p.uiContext()
	go func() {
		res, err := fetch(ctx, clean)
		if c == nil {
			return
		}
		c.Post(func() { p.finishParse(gen, clean, res, err) })
	}()
}

func countItems(items []sniff.GifItem) (nGif, nVideo int) {
	for _, it := range items {
		if it.Kind == "video" {
			nVideo++
		} else {
			nGif++
		}
	}
	return
}

func (p *Page) finishParse(gen uint64, clean string, res *sniff.GifItems, err error) {
	if p.stopped.Load() || p.gen.Load() != gen {
		return
	}
	p.parsing.Set(false)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "解析超时，请稍后重试"
		}
		p.setStatus("")
		p.setAlert("解析失败："+truncateRunes(msg, maxAlertRunes), kit.ToneError)
		p.appendLog("解析失败: " + msg)
		p.notifyParseResult("解析失败", clean, truncateRunes(msg, 200))
		return
	}
	if res == nil {
		res = &sniff.GifItems{}
	}
	p.lastTitle = res.Title
	p.lastChannel = res.Channel
	nGif, nVideo := countItems(res.Items)
	if len(res.Items) == 0 {
		p.refreshSelection()
		p.selHint.Set("该链接没有动图或视频")
		p.setStatus("")
		p.setAlert("该链接没有动图或视频（推文只含图片）", kit.ToneWarn)
		p.appendLog("该链接没有动图或视频（推文只含图片）")
		p.notifyParseResult("未找到动图", parseResultSubject(p.lastTitle, clean), "该链接没有动图或视频（推文只含图片）")
		return
	}
	p.parsedURL = clean
	cards := make([]*gifCard, 0, len(res.Items))
	for _, it := range res.Items {
		coverText := "封面加载中…"
		if strings.TrimSpace(it.CoverURL) == "" {
			coverText = "无封面"
		}
		cards = append(cards, &gifCard{
			item:      it,
			checked:   ui.NewSignal(it.Kind != "video"),
			cover:     ui.NewSignal[ui.ImageSource](nil),
			coverText: ui.NewSignal(coverText),
		})
	}
	p.cards.Set(cards)
	p.refreshSelection()
	if nVideo > 0 {
		p.appendLog(fmt.Sprintf("解析到 %d 个动图、%d 个视频；动图默认勾选，视频需手动勾选", nGif, nVideo))
		p.setStatus(fmt.Sprintf("解析成功 · 共 %d 个动图、%d 个视频", nGif, nVideo))
	} else {
		p.appendLog(fmt.Sprintf("解析到 %d 个动图，默认全部勾选", nGif))
		p.setStatus(fmt.Sprintf("解析成功 · 共 %d 个动图", nGif))
	}
	p.clearAlert()
	summary := fmt.Sprintf("共解析到 %d 个动图", nGif)
	if nVideo > 0 {
		summary = fmt.Sprintf("共解析到 %d 个动图、%d 个视频", nGif, nVideo)
	}
	p.notifyParseResult("解析成功", parseResultSubject(p.lastTitle, clean), summary)
	p.startCovers(gen, cards)
}

// parseResultSubject mirrors the legacy notification subject: the tweet
// title when present, otherwise the parsed URL.
func parseResultSubject(title, clean string) string {
	if s := strings.TrimSpace(title); s != "" {
		return s
	}
	return strings.TrimSpace(clean)
}

// notifyParseResult mirrors the legacy notify_result_notice for gif parse
// outcomes: headline, subject (title or URL) and optional detail (summary or
// error), with detail truncated to 200 runes by the caller like the legacy
// toast. app.Notify applies the toast_notification switch and the desktop
// focus gate; clicking the notification routes back to the gif page
// (legacy TOAST_TARGET_GIF).
func (p *Page) notifyParseResult(headline, subject, detail string) {
	if p.app == nil {
		return
	}
	subject = strings.TrimSpace(subject)
	detail = strings.TrimSpace(detail)
	body := subject
	if detail != "" {
		if body != "" {
			body += "\n"
		}
		body += detail
	}
	p.app.Notify(headline, body, func() { p.app.ShowPage("gif") })
}

func (p *Page) setStatus(text string) {
	p.status.Set(text)
}

// startCovers downloads the cards' covers serially in entry order (one
// connection at a time, like the legacy loader). Stale generations are
// dropped in the posted callbacks, and the decode runs on the UI thread.
func (p *Page) startCovers(gen uint64, cards []*gifCard) {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelMu.Lock()
	if p.coverCancel != nil {
		p.coverCancel()
	}
	p.coverCancel = cancel
	p.cancelMu.Unlock()

	cover := p.CoverFunc
	if cover == nil {
		cover = defaultCoverDownload
	}
	c := p.uiContext()
	timeout := p.coverTimeout()
	go func() {
		for _, card := range cards {
			if ctx.Err() != nil {
				return
			}
			url := strings.TrimSpace(card.item.CoverURL)
			if url == "" {
				continue
			}
			reqCtx, reqCancel := context.WithTimeout(ctx, timeout)
			data, err := cover(reqCtx, url)
			reqCancel()
			if ctx.Err() != nil || c == nil {
				return
			}
			card := card
			c.Post(func() {
				if p.stopped.Load() || p.gen.Load() != gen {
					return
				}
				if err != nil || len(data) == 0 {
					card.coverText.Set("封面加载失败")
					p.appendLog(fmt.Sprintf("封面加载失败: %s", card.title()))
					return
				}
				bm, decErr := ui.DecodeBitmap(data)
				if decErr != nil {
					card.coverText.Set("封面无法解码")
					p.appendLog(fmt.Sprintf("封面无法解码: %s", card.title()))
					return
				}
				p.coverBytes[card.item.Index] = data
				card.coverText.Set("")
				card.cover.Set(bm)
				p.appendLog(fmt.Sprintf("封面已加载: %s", card.title()))
			})
		}
	}()
}

// --- selection -------------------------------------------------------------

func (p *Page) refreshSelection() {
	cards := p.cards.Peek()
	n := len(cards)
	if n == 0 {
		p.hasCards.Set(false)
		p.canDownload.Set(false)
		p.toggleLabel.Set("全选动图")
		p.selHint.Set("")
		return
	}
	nGif, nVideo, selected := 0, 0, 0
	hasGif := false
	for _, c := range cards {
		if c.item.Kind == "video" {
			nVideo++
		} else {
			nGif++
			hasGif = true
		}
		if c.checked.Peek() {
			selected++
		}
	}
	allOn := true
	for _, c := range cards {
		if hasGif && c.item.Kind == "video" {
			continue
		}
		if !c.checked.Peek() {
			allOn = false
			break
		}
	}
	p.hasCards.Set(true)
	p.canDownload.Set(selected > 0)
	switch {
	case allOn:
		p.toggleLabel.Set("全不选")
	case hasGif:
		p.toggleLabel.Set("全选动图")
	default:
		p.toggleLabel.Set("全选")
	}
	head := fmt.Sprintf("共 %d 个动图", nGif)
	switch {
	case nGif > 0 && nVideo > 0:
		head = fmt.Sprintf("共 %d 个动图、%d 个视频", nGif, nVideo)
	case nVideo > 0:
		head = fmt.Sprintf("共 %d 个视频", nVideo)
	}
	p.selHint.Set(fmt.Sprintf("%s · 已选 %d 个", head, selected))
}

func (p *Page) toggleCard(c *gifCard) {
	c.checked.Set(!c.checked.Peek())
	p.refreshSelection()
}

// toggleAll follows decision 44: with GIFs present the scope is the GIFs only;
// checking never selects regular videos, while clearing empties everything
// (including manually selected videos). A pure-video tweet falls back to all.
func (p *Page) toggleAll() {
	cards := p.cards.Peek()
	if len(cards) == 0 {
		return
	}
	hasGif := false
	for _, c := range cards {
		if c.item.Kind != "video" {
			hasGif = true
			break
		}
	}
	allOn := true
	for _, c := range cards {
		if hasGif && c.item.Kind == "video" {
			continue
		}
		if !c.checked.Peek() {
			allOn = false
			break
		}
	}
	for _, c := range cards {
		if allOn {
			c.checked.Set(false)
			continue
		}
		if hasGif && c.item.Kind == "video" {
			continue
		}
		c.checked.Set(true)
	}
	p.refreshSelection()
}

func (p *Page) selectedCards() []*gifCard {
	cards := p.cards.Peek()
	out := make([]*gifCard, 0, len(cards))
	for _, c := range cards {
		if c.checked.Peek() {
			out = append(out, c)
		}
	}
	return out
}

// --- download & queue ------------------------------------------------------

func (p *Page) startDownload() {
	if p.submitting.Peek() {
		return
	}
	rawURL := strings.TrimSpace(p.url.Peek())
	if rawURL == "" {
		p.warn("请输入链接")
		return
	}
	if !xStatusRe.MatchString(rawURL) {
		p.warn("请输入 X/Twitter 状态链接（含 /status/<id>）")
		return
	}
	cards := p.cards.Peek()
	if len(cards) == 0 {
		p.warn("请先解析链接并选择要下载的条目")
		return
	}
	clean := p.cleanURL(rawURL)
	if clean != p.parsedURL {
		p.warn("链接已更改，请重新解析后再下载")
		return
	}
	selected := p.selectedCards()
	if len(selected) == 0 {
		p.warn("请至少勾选一个动图或视频")
		return
	}
	qLabel := p.quality.Peek()
	quality := gifconv.QualityHigh
	var custom *gifconv.CustomParams
	if qLabel == labelCustom {
		quality = gifconv.QualityCustom
		cp := p.customParams.Peek()
		if cp == nil {
			p.warn("请先点「调整参数」确认自定义参数")
			return
		}
		copy := *cp
		custom = &copy
	} else if q, ok := gifconv.ParseQuality(qLabel); ok {
		quality = q
	}

	pd := &pendingDownload{
		url:     rawURL,
		quality: quality,
		custom:  custom,
		title:   p.lastTitle,
		channel: p.lastChannel,
	}
	for _, c := range selected {
		pd.selected = append(pd.selected, c.item.Index)
		pd.selectedItems = append(pd.selectedItems, c.item)
		switch c.item.Kind {
		case "video":
			pd.nVideo++
		default:
			pd.nGif++
		}
	}
	if m := xStatusIDRe.FindStringSubmatch(rawURL); len(m) > 1 {
		pd.statusID = m[1]
	} else {
		pd.statusID = rawURL
	}
	if pd.nVideo > 0 {
		p.pending = pd
		p.confirmOpen.Set(true)
		return
	}
	p.enqueue(pd)
}

func videoConfirmMessage(nSelected, nGif, nVideo int) string {
	detail := fmt.Sprintf("其中 %d 个为普通视频", nVideo)
	if nGif == 0 {
		detail = fmt.Sprintf("选中的 %d 个均为普通视频", nVideo)
	}
	return fmt.Sprintf("共选中 %d 个条目，%s。\n\n视频转 GIF 会明显增大体积并耗时较长，\n分辨率越高、时长越长越耗时。\n\n仍要转为 GIF，还是返回取消勾选视频？", nSelected, detail)
}

func (p *Page) confirmPending() {
	pd := p.pending
	p.pending = nil
	if pd == nil {
		return
	}
	p.enqueue(pd)
}

func (p *Page) cancelPending() {
	p.pending = nil
	p.appendLog("已取消视频转 GIF")
}

func (p *Page) enqueue(pd *pendingDownload) {
	if pd == nil {
		return
	}
	outDir := cleanOutDir(p.outDir.Peek())
	if outDir == "" {
		outDir = p.defaultOutDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		p.setAlert("无法创建输出目录："+err.Error(), kit.ToneError)
		p.setStatus("")
		p.appendLog("无法创建输出目录: " + err.Error())
		return
	}
	title := strings.TrimSpace(pd.title)
	if title == "" {
		title = "动图下载 - " + pd.statusID
	}
	first := sniff.GifItem{}
	if len(pd.selectedItems) > 0 {
		first = pd.selectedItems[0]
	}
	meta := map[string]any{
		"url":              pd.url,
		"out_dir":          outDir,
		"quality":          string(pd.quality),
		"filename":         pd.statusID,
		"title":            title,
		"channel":          pd.channel,
		"duration":         first.Duration,
		"cover_url":        first.CoverURL,
		"selected_indexes": append([]int(nil), pd.selected...),
	}
	if pd.custom != nil {
		meta["custom_params"] = *pd.custom
	}
	if data, ok := p.coverBytes[first.Index]; ok && len(data) > 0 {
		meta["cover_data"] = append([]byte(nil), data...)
	}
	cfg := p.downloadConfig()
	pdCopy := *pd
	exec := p.gifExecutor(pdCopy, outDir, cfg)
	spec := queue.TaskSpec{
		TaskType:  queue.TaskTypeGIF,
		Title:     title,
		Metadata:  meta,
		OutputDir: outDir,
		Executor:  exec,
	}

	p.submitting.Set(true)
	var snap queue.TaskSnapshot
	var err error
	switch {
	case p.EnqueueFunc != nil:
		snap, err = p.EnqueueFunc(spec)
	case p.app != nil && p.app.Queue != nil:
		snap, err = p.app.Queue.AddTask(spec)
	default:
		err = errors.New("任务队列不可用")
	}
	p.submitting.Set(false)
	if err != nil {
		p.setAlert("加入下载队列失败："+err.Error(), kit.ToneError)
		p.setStatus("")
		p.appendLog("加入下载队列失败: " + err.Error())
		return
	}
	if snap.TaskID != "" {
		p.ownedMu.Lock()
		if p.owned == nil {
			p.owned = map[string]bool{}
		}
		p.owned[snap.TaskID] = true
		p.ownedMu.Unlock()
	}
	p.clearAlert()
	p.setStatus(fmt.Sprintf("已加入队列 · 共 %d 个条目，下载完成后自动转码为 GIF", len(pd.selected)))
	p.appendLog("已加入队列: " + title)
}

// gifExecutor wires a queue.TaskContext to gifconv. The GIF task does not use a
// queue workspace: gifconv downloads into its own temporary directory and
// writes the finished GIFs directly into outDir, then reports them as outputs.
func (p *Page) gifExecutor(pd pendingDownload, outDir string, cfg config.DownloadConfig) queue.Executor {
	return func(tctx *queue.TaskContext) error {
		runCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-tctx.Done():
				cancel()
			case <-runCtx.Done():
			}
		}()
		convert := p.ConvertFunc
		if convert == nil {
			convert = p.defaultConvert
		}
		paths, err := convert(runCtx, ConvertRequest{
			URL:             pd.url,
			OutDir:          outDir,
			Quality:         pd.quality,
			Custom:          pd.custom,
			SelectedIndexes: append([]int(nil), pd.selected...),
			Config:          cfg,
			Log:             tctx.Log,
			OnProgress:      func(pct float64) { tctx.SetProgress(pct, "") },
			OnProcess:       tctx.SetProcess,
		})
		if err != nil {
			return err
		}
		if len(paths) == 0 {
			return errors.New("GIF 转换未产出输出文件")
		}
		tctx.SetOutputs(paths)
		return nil
	}
}

// --- queue events ----------------------------------------------------------

func (p *Page) ensureSubscribed(c *ui.Context) {
	if p.app == nil || p.app.Queue == nil || c == nil {
		return
	}
	p.subOnce.Do(func() {
		p.unsub = p.app.Queue.Subscribe(func(ev queue.Event) { p.onQueueEvent(c, ev) })
	})
}

func (p *Page) onQueueEvent(c *ui.Context, ev queue.Event) {
	if ev.Type != queue.EventTaskCompleted && ev.Type != queue.EventTaskFailed {
		return
	}
	if ev.Task.TaskType != queue.TaskTypeGIF {
		return
	}
	p.ownedMu.Lock()
	owned := p.owned[ev.TaskID]
	p.ownedMu.Unlock()
	if !owned {
		return
	}
	c.Post(func() { p.finishTask(ev) })
}

func (p *Page) finishTask(ev queue.Event) {
	if p.stopped.Load() {
		return
	}
	p.ownedMu.Lock()
	delete(p.owned, ev.TaskID)
	p.ownedMu.Unlock()
	title := strings.TrimSpace(ev.Task.Title)
	if title == "" {
		title = "动图下载任务"
	}
	if ev.Type == queue.EventTaskCompleted {
		p.clearAlert()
		p.setStatus("GIF 转换完成 · " + title)
		p.appendLog("GIF 任务完成: " + title)
		if p.app != nil {
			p.app.Notify("GIF 转换完成", title, func() { p.app.ShowPage("gif") })
		}
		return
	}
	msg := strings.TrimSpace(ev.Task.Error)
	if msg == "" {
		msg = "任务执行失败，请重试"
	}
	p.setStatus("")
	p.setAlert(title+"："+truncateRunes(msg, 200), kit.ToneError)
	p.appendLog("GIF 任务失败: " + title + ": " + msg)
}

var _ = sniff.GifItems{}
