//go:build windows

package autostart

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The test only touches its own scratch value name under the same Run key and
// never reads, writes or removes the real "Sookit" entry.
func TestRunValueShape(t *testing.T) {
	if !strings.HasPrefix(commandFor(`C:\Program Files\Sookit\Sookit.exe`), `"C:\Program Files\Sookit\Sookit.exe" --silent`) {
		t.Fatal("command shape changed")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		t.Skipf("cannot open HKCU Run key: %v", err)
	}
	defer k.Close()
	const scratch = "Sookit_MyGo_Test_Scratch"
	defer k.DeleteValue(scratch)
	if err := k.SetStringValue(scratch, "x"); err != nil {
		t.Skipf("cannot write scratch value: %v", err)
	}
	if v, _, err := k.GetStringValue(scratch); err != nil || v != "x" {
		t.Fatalf("scratch roundtrip: %q %v", v, err)
	}
}
