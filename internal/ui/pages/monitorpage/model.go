package monitorpage

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// CardState is an immutable snapshot of one monitor card. CardModel.State
// returns a copy, so readers never hold the live model fields.
type CardState struct {
	ID           string
	URL          string
	Title        string
	Channel      string
	Duration     float64 // seconds; 0 means unknown
	Status       string  // badge text: 检测中 / 等待中 / 直播中 / 下载中 / 已完成 / 失败 ...
	StatusText   string  // full text: countdown for upcoming, or the raw live_status
	Scheduled    float64 // unix seconds; 0 means unknown
	Error        string
	Progress     float64 // 0..100
	Speed        string
	ETA          string
	ProgressText string
	QueueTaskID  string
	Downloading  bool
	Waiting      bool // upcoming with a future scheduled start (shows "立即开始")
}

// CardModel is one live monitor task. Display fields are guarded by mu and
// published through rev. Every field update happens on the UI goroutine
// (handlers and Context.Post callbacks); background workers only read State().
type CardModel struct {
	ID  string
	URL string

	rev        *ui.Signal[int]
	mu         sync.Mutex
	state      CardState
	cover      *ui.Signal[*ui.Bitmap] // nil until a decodable cover arrives
	coverState *ui.Signal[string]     // "封面加载中…" / "暂无封面" / "" with bitmap
}

func newCardModel(id, rawURL, title string) *CardModel {
	if strings.TrimSpace(title) == "" {
		title = rawURL
	}
	return &CardModel{
		ID:         id,
		URL:        rawURL,
		rev:        ui.NewSignal(0),
		cover:      ui.NewSignal[*ui.Bitmap](nil),
		coverState: ui.NewSignal("封面加载中…"),
		state: CardState{
			ID: id, URL: rawURL, Title: title,
			Status: "检测中", StatusText: "检测中",
		},
	}
}

// apply mutates the card state and publishes the new revision. Call it on the
// UI goroutine only.
func (c *CardModel) apply(fn func(*CardState)) {
	if c == nil || fn == nil {
		return
	}
	c.mu.Lock()
	fn(&c.state)
	c.mu.Unlock()
	if c.rev != nil {
		c.rev.Update(func(n int) int { return n + 1 })
	}
}

// State returns a copy of the current display state. Safe from any goroutine.
func (c *CardModel) State() CardState {
	if c == nil {
		return CardState{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// track reads the revision signal so bindings rebuild after apply. It must be
// called inside a binding, never in the view body.
func (c *CardModel) track() CardState {
	if c == nil {
		return CardState{}
	}
	if c.rev != nil {
		_ = c.rev.Get()
	}
	return c.State()
}

func (c *CardModel) binding(fn func(CardState) string) func() string {
	return func() string {
		if c == nil {
			return ""
		}
		return fn(c.track())
	}
}
