package gifpage

import (
	"testing"

	"sookit/internal/app"
	"sookit/internal/queue"
)

func TestGifConversionCompleteNotificationRoutesToGifPage(t *testing.T) {
	a := &app.App{}
	var title, body string
	var click func()
	var routed []string
	a.Hooks.Notify = func(t, b string, onClick func()) { title, body, click = t, b, onClick }
	a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }
	p := New(a)
	p.owned["task-1"] = true
	p.finishTask(queue.Event{Type: queue.EventTaskCompleted, TaskID: "task-1", Task: queue.TaskSnapshot{Title: "我的动图"}})
	if title != "GIF 转换完成" || body != "我的动图" || click == nil {
		t.Fatalf("conversion notification = %q / %q click=%v", title, body, click != nil)
	}
	click()
	if len(routed) != 1 || routed[0] != "gif" {
		t.Fatalf("conversion notification routed to %v, want [gif]", routed)
	}
}
