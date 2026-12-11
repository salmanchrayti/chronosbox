//go:build windows

package transaction

import (
	"context"
	"os/exec"
)

// Windows currently guarantees cancellation of the direct child only.
// Job-object based descendant containment is a separate implementation task.
func runSupervised(ctx context.Context, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil { return err }
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		return err
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-wait
		return ctx.Err()
	}
}
