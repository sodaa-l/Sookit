package main

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"

	"sookit/internal/app"
)

// appVersion is the version reported in the window title and Settings page.
// mygo.json keeps the packaging version (0.1.0) in step with it.
const appVersion = "0.1.0-mygo"

func main() {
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
