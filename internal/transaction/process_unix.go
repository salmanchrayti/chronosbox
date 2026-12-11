//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd

package transaction

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

const processTerminationGrace = 2 * time.Second

// runSupervised starts the command in a fresh process group. Cancellation first
// asks the whole group to exit, then force-kills the group after a grace period.
func runSupervised(ctx context.Context, cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil { return err }
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		return err
	case <-ctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		timer := time.NewTimer(processTerminationGrace)
		defer timer.Stop()
		select {
		case <-wait:
		case <-timer.C:
		}
		// Keep the grace period for descendants even if the group leader exits.
		if !timer.Stop() {
			select { case <-timer.C: default: }
		}
		time.Sleep(processTerminationGrace)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select { case <-wait: default: }
		return ctx.Err()
	}
}
