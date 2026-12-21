package queuepage

import "testing"

func TestSelectTabSetsRequestedTab(t *testing.T) {
	p := New(nil)
	p.SelectTab(true)
	if got := p.tab.Peek(); got != tabCompleted {
		t.Fatalf("SelectTab(true) tab=%d, want %d", got, tabCompleted)
	}
	p.SelectTab(false)
	if got := p.tab.Peek(); got != tabActive {
		t.Fatalf("SelectTab(false) tab=%d, want %d", got, tabActive)
	}
}
