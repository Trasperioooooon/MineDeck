//go:build !darwin

package procutil

import "os/exec"

func WatchdogMode() bool          { return false }
func StartWatchdog(string) func() { return func() {} }
func TrackChild(*exec.Cmd) func() { return func() {} }
