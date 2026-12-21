//go:build !windows

package audio

import "os/exec"

// hideConsole does nothing outside Windows.
func hideConsole(*exec.Cmd) {}
