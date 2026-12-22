package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailchess/internal/kit/install"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/tool"
)

func TestMain(m *testing.M) {
	tool.Set(tool.Identity{Name: "tchess"})
	os.Exit(m.Run())
}

func TestANilUpdaterNeverChecks(t *testing.T) {
	if CheckCmd(nil) != nil || StartCmd(nil) != nil {
		t.Fatal("a nil updater produced a command, so a test model would reach the network")
	}
}

// Behind main with autoupdate on: the check says so, hands back the start command, and the
// start command reports the new version.
func TestBehindMainRunsTheUpdateThroughTheCommands(t *testing.T) {
	prefix := t.TempDir()
	if err := os.WriteFile(filepath.Join(prefix, ".version"), []byte("1111111\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u := &install.AutoUpdater{
		Dir: t.TempDir(), Prefix: prefix, Install: true, Now: time.Now,
		Check: func(context.Context, string, string, string) selfcheck.Status {
			return selfcheck.Status{Version: "1111111", Remote: "2222222abc", State: selfcheck.Behind}
		},
		Start: func(string) error {
			return os.WriteFile(filepath.Join(prefix, ".version"), []byte("2222222\n"), 0o644)
		},
	}
	msg, ok := CheckCmd(u)().(SelfCheckedMsg)
	if !ok || msg.Start == nil || len(msg.Notices) != 1 || !strings.Contains(msg.Notices[0].Text, "updating tchess") {
		t.Fatalf("check = %+v", msg)
	}
	done, ok := msg.Start().(SelfUpdatedMsg)
	if !ok || done.Err != nil || done.After != "2222222" || done.Notice.Level != install.LevelOK {
		t.Fatalf("update = %+v", done)
	}
}
