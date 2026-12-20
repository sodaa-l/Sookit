// Command sookit-native-host is the Chrome Native Messaging host executable.
// It wires the config-backed master switch and theme colour into the browser
// package; the library itself never imports internal/config.
package main

import (
	"os"

	"sookit/internal/browser"
	"sookit/internal/config"
	"sookit/internal/paths"
)

func main() {
	store := config.New(paths.DataDir())
	options := browser.HostOptions{
		Enabled:    store.BrowserExtensionEnabled,
		ThemeColor: func() (string, error) { return store.LoadThemeColor(), nil },
		AppCommand: browser.DefaultAppCommand,
		Spawn:      browser.SpawnDetached,
	}
	os.Exit(browser.RunHost(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, options))
}
