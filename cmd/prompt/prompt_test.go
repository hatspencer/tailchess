package promptcmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/version"
)

func segmentFor(t *testing.T, state selfcheck.State, args ...string) string {
	t.Helper()
	prefix, cache := t.TempDir(), t.TempDir()
	t.Setenv(tool.Env("PREFIX"), prefix)
	t.Setenv(tool.Env("CACHE_DIR"), cache)
	t.Setenv("NO_COLOR", "")
	if err := os.WriteFile(filepath.Join(prefix, version.RecordFile), []byte("abc1234\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if state != "" {
		snap := selfcheck.Snapshot{CheckedAt: time.Now(), Status: selfcheck.Status{Version: "abc1234", State: state}}
		if err := selfcheck.Save(cache, snap); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	ctx := app.New(context.Background(), app.IO{Stdout: &out, Stderr: &out}, app.Flags{}, config.Load(filepath.Join(t.TempDir(), "config"), nil))
	if code := run(ctx, args); code != 0 {
		t.Fatalf("exit %d", code)
	}
	return out.String()
}

func TestTheSegment(t *testing.T) {
	if got := segmentFor(t, ""); got != "" {
		t.Errorf("nothing cached, yet printed %q", got)
	}
	if got := segmentFor(t, selfcheck.Current); got != "" {
		t.Errorf("up to date, yet printed %q", got)
	}
	if got := segmentFor(t, selfcheck.Behind); got != "tchess ↑ " {
		t.Errorf("behind: %q", got)
	}
	if got := segmentFor(t, selfcheck.Behind, "--shell", "bash"); got != "\x01\x1b[33m\x02tchess ↑\x01\x1b[0m\x02 " {
		t.Errorf("bash colour: %q", got)
	}
	if got := segmentFor(t, selfcheck.Behind, "--shell", "zsh"); got != "%{\x1b[33m%}tchess ↑%{\x1b[0m%} " {
		t.Errorf("zsh colour: %q", got)
	}
	if got := segmentFor(t, selfcheck.Behind, "--bogus"); got != "" {
		t.Errorf("an error printed %q", got)
	}
}
