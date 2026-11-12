//go:build !windows

package localcodex

import "os/exec"

func hideCommandWindow(cmd *exec.Cmd) {}
