package monitorpage

import (
	"testing"

	"sookit/internal/app"
)

func TestMonitorNotificationsRouteToMonitorPage(t *testing.T) {
	a := &app.App{}
	var notes []struct {
		title, body string
		click       func()
	}
	var routed []string
	a.Hooks.Notify = func(title, body string, onClick func()) {
		notes = append(notes, struct {
			title, body string
			click       func()
		}{title, body, onClick})
	}
	a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }
	p := New(a)
	p.notify("频道嗅探完成", "已添加 2 个视频到监控列表")
	if len(notes) != 1 || notes[0].title != "频道嗅探完成" || notes[0].click == nil {
		t.Fatalf("notes = %+v", notes)
	}
	notes[0].click()
	if len(routed) != 1 || routed[0] != "monitor" {
		t.Fatalf("monitor notification routed to %v, want [monitor]", routed)
	}
}
