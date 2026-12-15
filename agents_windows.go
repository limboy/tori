package main

import (
	"os/exec"
	"time"
)

// detach lets a stopped command's output end a moment later.
func detach(cmd *exec.Cmd) {
	cmd.WaitDelay = 5 * time.Second
}
