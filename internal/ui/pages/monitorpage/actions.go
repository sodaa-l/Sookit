package monitorpage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/transfer"

	"sookit/internal/sniff"
	"sookit/internal/ui/kit"
)

const maxLogLines = 200

func (p *Page) setAlert(text, tone string) {
	if tone == "" {
		tone = kit.ToneInfo
	}
	p.alertText.Set(text)
	p.alertTone.Set(tone)
}

// appendLog keeps a bounded internal diagnostics ring. The page deliberately
// does not render logs; the UI keeps status, progress and alert feedback.
func (p *Page) appendLog(line string) {
	if p == nil {
		return
	}
	line = p.nowTime().Format("15:04:05") + " " + line
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if len(p.logLines) >= maxLogLines {
		p.logLines = append(p.logLines[:0], p.logLines[len(p.logLines)-maxLogLines+1:]...)
	}
	p.logLines = append(p.logLines, line)
}

// Logs returns a copy of the internal diagnostics ring. It is not shown in
// the UI; tests should assert status, alerts and results instead.
func (p *Page) Logs() []string {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	return append([]string(nil), p.logLines...)
}

// post schedules fn on the UI goroutine only while the view generation that
// started the work is still attached.
func (p *Page) post(gen uint64, fn func()) {
	if fn == nil {
		return
	}
	p.mu.Lock()
	if !p.attached || p.viewCtx == nil || p.viewGen != gen {
		p.mu.Unlock()
		return
	}
	c := p.viewCtx
	p.mu.Unlock()
	c.Post(func() {
		p.mu.Lock()
		alive := p.attached && p.viewGen == gen
		p.mu.Unlock()
		if !alive {
			return
		}
		fn()
	})
}

func (p *Page) currentGen() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.viewGen
}

// hasCard and cardByID read the cards signal. Call them on the UI goroutine.
func (p *Page) hasCard(card *CardModel) bool {
	if card == nil {
		return false
	}
	for _, c := range p.cards.Peek() {
		if c == card {
			return true
		}
	}
	return false
}

func (p *Page) cardByID(id string) *CardModel {
	for _, c := range p.cards.Peek() {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Cards returns a copy of the current card list in display order.
func (p *Page) Cards() []*CardModel {
	return append([]*CardModel(nil), p.cards.Peek()...)
}

// settings returns the thread-safe mirror of the settings controls.
func (p *Page) settings() (outDir string, remote bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.settingsOutDir, p.settingsRemote
}

func (p *Page) pollSeconds() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pollSec == 60 {
		return 60
	}
	return 30
}

func (p *Page) setQueueOwner(taskID, cardID string) {
	if taskID == "" {
		return
	}
	p.mu.Lock()
	p.queueOwner[taskID] = cardID
	p.mu.Unlock()
}

// handleAdd is the click / submit handler for the URL field.
func (p *Page) handleAdd() {
	rawURL := strings.TrimSpace(p.url.Peek())
	if rawURL == "" {
		p.setAlert("请输入链接", kit.ToneWarn)
		return
	}
	if p.sniffing.Peek() {
		return
	}
	p.url.Set("")
	p.setAlert("", kit.ToneInfo)
	gen := p.currentGen()
	if isChannelURL(rawURL) {
		p.startChannelSniff(gen, rawURL)
		return
	}
	p.addSingleCard(gen, rawURL, rawURL)
}

// MonitorFromBrowser handles the browser-extension "monitor" request on the
// UI goroutine. It mirrors the legacy monitor_from_browser: a video already on
// the list by YouTube ID returns duplicate with its existing card ID, missing
// yt-dlp is an error, and success adds a card (with the extension's display
// title/channel until the first check refreshes them) and starts its first
// live check through the normal card worker.
func (p *Page) MonitorFromBrowser(rawURL, title, channel string) (cardID string, duplicate bool, err error) {
	rawURL = strings.TrimSpace(rawURL)
	videoID := sniff.ExtractYouTubeID(rawURL)
	for _, c := range p.cards.Peek() {
		if c != nil && videoID != "" && sniff.ExtractYouTubeID(c.URL) == videoID {
			return c.ID, true, nil
		}
	}
	if p.a == nil || p.a.ToolStatus().Source == "" {
		return "", false, errors.New("yt-dlp 不可用，请先在设置页配置")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = rawURL
	}
	card := p.addCardWithMetadata(p.currentGen(), rawURL, title, strings.TrimSpace(channel))
	if card == nil {
		return "", false, errors.New("无法添加监控")
	}
	p.appendLog(fmt.Sprintf("[%s] 已从浏览器添加直播 / Premiere 监控", card.ID))
	return card.ID, false, nil
}

// addSingleCard appends one card and starts its dedicated poller. UI goroutine
// only.
func (p *Page) addSingleCard(gen uint64, rawURL, title string) {
	p.addCardWithMetadata(gen, rawURL, title, "")
}

// addCardWithMetadata appends one card, optionally pre-filling its channel
// from browser metadata, and starts its dedicated poller. UI goroutine only.
func (p *Page) addCardWithMetadata(gen uint64, rawURL, title, channel string) *CardModel {
	if strings.TrimSpace(rawURL) == "" {
		return nil
	}
	if strings.TrimSpace(title) == "" {
		title = rawURL
	}
	p.nextID++
	card := newCardModel(fmt.Sprintf("任务%d", p.nextID), rawURL, title)
	if channel = strings.TrimSpace(channel); channel != "" {
		card.apply(func(s *CardState) { s.Channel = channel })
	}
	cur := p.cards.Peek()
	next := make([]*CardModel, 0, len(cur)+1)
	next = append(next, cur...)
	next = append(next, card)
	p.cards.Set(next)
	p.startCardWorker(card, gen)
	p.startCardCover(card, gen)
	return card
}

func (p *Page) sniffChannelOnce(ctx context.Context, rawURL string) (*sniff.Channel, error) {
	if p.SniffChannel != nil {
		return p.SniffChannel(ctx, rawURL)
	}
	opts := p.sniffOptions()
	return sniff.SniffChannel(ctx, rawURL, &opts)
}

func (p *Page) startChannelSniff(gen uint64, rawURL string) {
	ctx, cancel := context.WithTimeout(context.Background(), p.channelTimeout())
	done := make(chan struct{})
	p.mu.Lock()
	p.sniffCancel, p.sniffDone = cancel, done
	p.mu.Unlock()
	p.sniffing.Set(true)
	p.appendLog("检测到频道链接，正在嗅探视频列表...")

	go func() {
		defer close(done)
		defer cancel()
		ch, err := p.sniffChannelOnce(ctx, rawURL)
		if ctx.Err() != nil && err == nil {
			err = ctx.Err()
		}
		p.post(gen, func() { p.finishChannelSniff(rawURL, ch, err) })
	}()
}

// finishChannelSniff runs on the UI goroutine.
func (p *Page) finishChannelSniff(rawURL string, ch *sniff.Channel, err error) {
	p.mu.Lock()
	p.sniffCancel, p.sniffDone = nil, nil
	p.mu.Unlock()
	p.sniffing.Set(false)

	if err != nil {
		msg := strings.TrimSpace(err.Error())
		if msg == "" {
			msg = "未知错误"
		}
		p.setAlert("频道嗅探失败: "+msg, kit.ToneError)
		p.appendLog("频道嗅探失败: " + msg)
		p.notify("频道嗅探失败", msg)
		return
	}
	added := 0
	if ch != nil {
		for _, v := range ch.Videos {
			raw := strings.TrimSpace(v.URL)
			if raw == "" {
				continue
			}
			title := strings.TrimSpace(v.Title)
			if title == "" {
				title = raw
			}
			p.addSingleCard(p.currentGen(), raw, title)
			added++
		}
	}
	if added == 0 {
		p.setAlert("频道中未找到任何视频", kit.ToneWarn)
		p.appendLog("频道中未找到任何视频")
		p.notify("频道嗅探完成", "该频道中没有找到可添加的视频")
		return
	}
	msg := fmt.Sprintf("已从频道添加 %d 个视频到监控列表", added)
	p.setAlert(msg, kit.ToneSuccess)
	p.appendLog(msg)
	p.notify("频道嗅探完成", fmt.Sprintf("已添加 %d 个视频到监控列表", added))
}

func (p *Page) notify(title, body string) {
	if p.a != nil {
		p.a.Notify(title, body, func() { p.a.ShowPage("monitor") })
	}
}

// removeCard stops one card's worker, removes it from the list and cancels an
// active queue task it owns. UI goroutine handler.
func (p *Page) removeCard(id string) {
	cur := p.cards.Peek()
	idx := -1
	var target *CardModel
	for i, c := range cur {
		if c.ID == id {
			idx, target = i, c
			break
		}
	}
	if target == nil {
		return
	}
	next := make([]*CardModel, 0, len(cur)-1)
	next = append(next, cur[:idx]...)
	next = append(next, cur[idx+1:]...)
	p.cards.Set(next)
	p.cancelCardCovers(id)

	qid := target.State().QueueTaskID
	p.mu.Lock()
	w := p.workers[id]
	if w != nil {
		delete(p.workers, id)
	}
	if qid != "" {
		delete(p.queueOwner, qid)
	}
	p.mu.Unlock()
	if w != nil {
		w.cancel()
		<-w.done
	}
	if qid != "" {
		p.cancelQueueTask(qid)
	}
	p.appendLog(fmt.Sprintf("[%s] 已移除", id))
}

// startNow handles "立即开始": it clears the waiting flag and wakes the
// countdown so the next CheckLive runs immediately.
func (p *Page) startNow(card *CardModel) {
	if card == nil {
		return
	}
	st := card.State()
	if !st.Waiting || st.Downloading {
		return
	}
	card.apply(func(s *CardState) { s.Waiting = false })
	p.mu.Lock()
	w := p.workers[card.ID]
	p.mu.Unlock()
	if w != nil {
		w.triggerNow()
	}
}

func (p *Page) openURL(rawURL string) {
	if p.a != nil {
		p.a.OpenURL(rawURL)
	}
}

// handleDroppedFiles explains that monitor links are entered as text/URLs;
// local files are not accepted by the URL field.
func (p *Page) handleDroppedFiles(files []string) {
	_ = files
	p.setAlert("仅支持拖入链接文本，不支持本地文件", kit.ToneWarn)
}

// handleDroppedText fills the monitor URL field with a dragged link or
// single-line link text, mirroring the legacy focused-LineEdit drop.
func (p *Page) handleDroppedText(drop transfer.Drop) {
	link := kit.DroppedText(drop)
	if link == "" {
		p.setAlert("拖入的内容不是有效链接，请拖入网页链接文本", kit.ToneWarn)
		return
	}
	p.url.Set(link)
	p.setAlert("", kit.ToneInfo)
}
