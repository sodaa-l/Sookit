package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"

	"sookit/internal/app"
	"sookit/internal/update"
)

// appVersion is the version reported in the window title and Settings page.
// It follows the legacy PyQt6 rule build.YYMMDD.rev (see docs/DEVELOPMENT.md).
// mygo.json keeps the packaging version (YYMMDD.rev, without the build. prefix)
// and internal/update.DefaultCurrentVersion keeps the full value in step.
const appVersion = "build.261220.13"

func main() {
	if update.IsToolsUpdateHelper(os.Args[1:]) {
		os.Exit(update.RunToolsUpdateHelper())
	}
	if update.IsSelfUpdateHelper(os.Args[1:]) {
		os.Exit(update.RunSelfUpdateHelper(strings.TrimPrefix(appVersion, "build.")))
	}
	silent := false
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--silent", "-silent":
			silent = true
		}
	}
	// One Sookit per user session. A second launch forwards its command line
	// to the running instance and exits; --silent second launches stay silent.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		for _, a := range args {
			if a == "--silent" || a == "-silent" {
				return
			}
		}
		if current != nil {
			current.showMain()
		}
	})

	a, err := app.New(appVersion)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Sookit 初始化失败:", err)
		os.Exit(1)
	}
	d := newDesktop(a, silent)
	current = d
	d.run()
}

// current is the single desktop controller, used by OnSecondInstance.
var current *desktop
