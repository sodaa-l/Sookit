package main

import (
	"testing"

	"sookit/internal/app"
)

func TestToastGateOpen(t *testing.T) {
	cases := []struct {
		name                      string
		enabled, focused, visible bool
		want                      bool
	}{
		{"enabled background", true, false, true, true},
		{"enabled minimized", true, false, false, true},
		{"enabled hidden focused", true, true, false, true},
		{"disabled background", false, false, true, false},
		{"disabled foreground", false, true, true, false},
		{"enabled foreground visible", true, true, true, false},
	}
	for _, c := range cases {
		if got := toastGateOpen(c.enabled, c.focused, c.visible); got != c.want {
			t.Errorf("%s: toastGateOpen(%v,%v,%v)=%v, want %v", c.name, c.enabled, c.focused, c.visible, got, c.want)
		}
	}
}

func TestAppShowPageUsesRouterOrFallsBackToWindow(t *testing.T) {
	var calls []string
	a := &app.App{}
	a.Hooks.ShowWindow = func() { calls = append(calls, "window") }
	a.ShowPage("gif")
	if len(calls) != 1 || calls[0] != "window" {
		t.Fatalf("ShowPage without router = %v, want window fallback", calls)
	}
	calls = nil
	a.Hooks.ShowPage = func(id string) { calls = append(calls, "page:"+id) }
	a.ShowPage("gif")
	if len(calls) != 1 || calls[0] != "page:gif" {
		t.Fatalf("ShowPage with router = %v, want only page:gif", calls)
	}
}
