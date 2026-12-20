//go:build e2e

package main

// The automation plugin is linked only when building with -tags e2e. Release
// builds never include this file, so they never listen for automation clients.
import _ "github.com/egoist/mygo/plugins/automation"
