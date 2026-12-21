package sniffpage

import (
	"testing"

	"sookit/internal/app"
)

func TestSniffNotificationsRouteToSniffPage(t *testing.T) {
	a := &app.App{}
	var click func()
	var routed []string
	a.Hooks.Notify = func(title, body string, onClick func()) { click = onClick }
	a.Hooks.ShowPage = func(id string) { routed = append(routed, id) }
	p := New(a)
	p.notify("嗅探成功", "标题")
	if click == nil {
		t.Fatal("sniff notification has no click handler")
	}
	click()
	if len(routed) != 1 || routed[0] != "sniff" {
		t.Fatalf("sniff notification routed to %v, want [sniff]", routed)
	}
}
