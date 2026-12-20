package kit

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestFontFloor13DIP guards the product rule that every region of the UI uses
// text of at least 13 DIP. It scans non-test UI sources for static FontSize
// literals and checks the theme's base font size (used by unstyled controls
// such as buttons, tabs and inputs).
func TestFontFloor13DIP(t *testing.T) {
	for name, theme := range map[string]float32{"light": LightTheme().FontSize, "dark": DarkTheme().FontSize} {
		if theme < 13 {
			t.Errorf("%s theme base FontSize = %v DIP, want >= 13", name, theme)
		}
	}
	re := regexp.MustCompile(`FontSize\(\s*([0-9]+)\s*\)`)
	root := filepath.Join("..", "..", "ui")
	scanned := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		scanned++
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			n, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			if n < 13 {
				t.Errorf("%s uses FontSize(%d) DIP; minimum is 13 DIP", path, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned == 0 {
		t.Fatal("no UI source files scanned")
	}
}
