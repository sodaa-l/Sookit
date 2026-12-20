package app

import (
	"reflect"
	"testing"
)

func TestAddCleanupRunsOnceInReverseOrderOnClose(t *testing.T) {
	a := &App{}
	var order []string
	a.AddCleanup(func() { order = append(order, "first") })
	a.AddCleanup(nil)
	a.AddCleanup(func() { order = append(order, "second") })
	a.Close()
	a.Close()
	want := []string{"second", "first"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("cleanup order = %v, want %v", order, want)
	}
}

func TestAddCleanupOnNilAppIsIgnored(t *testing.T) {
	var a *App
	a.AddCleanup(func() { t.Fatal("callback must not run for nil app") })
	a.AddCleanup(nil)
}
