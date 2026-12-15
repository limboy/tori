//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// detach runs a command in a process group of its own, so that stopping it
// stops what it started too, such as the commands an agent's tools run.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
}
