//go:build unix

// The interrupt path, with a real signal sent to this process: the dispatcher's handler is
// installed for the length of a command, so the signal cancels rather than kills.
package cli

import (
	"syscall"
	"testing"
	"time"

	"tailchess/internal/app"
)

func TestFirstInterruptCancelsAndExits130(t *testing.T) {
	Register(Command{Name: "wait", Summary: "Wait for Ctrl-C", Group: GroupPlay, Hidden: true,
		Run: func(ctx *app.Context, args []string) int {
			_ = syscall.Kill(syscall.Getpid(), syscall.SIGINT)
			select {
			case <-ctx.Ctx.Done():
				return app.ExitFailure
			case <-time.After(5 * time.Second):
				return app.ExitOK
			}
		}})
	forced := false
	old := forceExit
	forceExit = func() { forced = true }
	defer func() { forceExit = old }()

	r := run(t, false, "", "wait")
	if r.code != app.ExitInterrupted {
		t.Errorf("exit %d, want 130\n%s", r.code, r.stderr)
	}
	if forced {
		t.Error("one interrupt forced an exit")
	}
}
