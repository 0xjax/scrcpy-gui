//go:build !windows

package scrcpy

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
