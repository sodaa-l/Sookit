//go:build windows

package update

import "testing"

func TestIsSelfUpdateHelper(t *testing.T) {
	if !IsSelfUpdateHelper([]string{SelfUpdateHelperArg}) {
		t.Fatal("helper flag not recognized")
	}
	if IsSelfUpdateHelper([]string{"--silent"}) || IsSelfUpdateHelper(nil) {
		t.Fatal("ordinary args classified as helper")
	}
}
