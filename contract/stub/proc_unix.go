//go:build !windows

//purity:shell

package stub

import (
	"os/exec"
	"syscall"
	"time"
)

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return signalGroup(cmd, syscall.SIGTERM) }
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, sig)
}

func terminate(c *exec.Cmd, grace time.Duration) {
	if c.Process == nil {
		return
	}
	_ = signalGroup(c, syscall.SIGTERM)
	exited := waitAtMost(c, grace)
	if !exited {
		_ = signalGroup(c, syscall.SIGKILL)
	}
}
