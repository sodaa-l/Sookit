//go:build !windows

package autostart

import "errors"

var errUnsupported = errors.New("autostart is only implemented on Windows")

func Enable(string) error     { return errUnsupported }
func Disable() error          { return errUnsupported }
func Enabled() (bool, string) { return false, "" }
