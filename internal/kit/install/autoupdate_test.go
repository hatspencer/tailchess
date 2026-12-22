package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailchess/internal/kit/selfcheck"
)

// testUpdater is an updater over a fake install whose update writes newVersion into the install
// record and counts its calls. It never reaches the network.
func testUpdater(t *testing.T, install bool, installed, newVersion string) (*AutoUpdater, *int) {
	t.Helper()
	prefix := t.TempDir()
	if err := os.WriteFile(filepath.Join(prefix, ".version"), []byte(installed+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	return &AutoUpdater{
		Dir:     t.TempDir(),
		Prefix:  prefix,
		Install: install,
		Now:     time.Now,
		Check: func(context.Context, string, string, string) selfcheck.Status {
			t.Fatal("the remote was asked")
			return selfcheck.Status{}
		},
		Start: func(string) error {
			calls++
			return os.WriteFile(filepath.Join(prefix, ".version"), []byte(newVersion+"\n"), 0o644)
		},
	}, &calls
}

func snap(st selfcheck.State, branch string, attempted time.Time) selfcheck.Snapshot {
	return selfcheck.Snapshot{
		CheckedAt:   time.Now(),
		AttemptedAt: attempted,
		Status:      selfcheck.Status{Version: "1111111", Branch: branch, Remote: "2222222abc", State: st},
	}
}

func texts(ns []Notice) string {
	var b strings.Builder
	for _, n := range ns {
		b.WriteString(n.Text + "\n" + n.Hint + "\n")
	}
	return b.String()
}

func TestCurrentSaysNothing(t *testing.T) {
	u, _ := testUpdater(t, true, "1111111", "2222222")
	if ns, start := u.Decide(snap(selfcheck.Current, "", time.Time{})); ns != nil || start {
		t.Fatalf("a current install said %q, start %v", texts(ns), start)
	}
	if ns, start := u.Decide(snap(selfcheck.Unknown, "", time.Time{})); ns != nil || start {
		t.Fatalf("an unreachable remote said %q, start %v", texts(ns), start)
	}
}

func TestBehindMainUpdatesInTheBackgroundAndSaysWhatMoved(t *testing.T) {
	u, calls := testUpdater(t, true, "1111111", "2222222")
	ns, start := u.Decide(snap(selfcheck.Behind, "", time.Time{}))
	if !start || !strings.Contains(texts(ns), "updating tchess 1111111 → 2222222 in the background") {
		t.Fatalf("start %v, said %q", start, texts(ns))
	}
	if selfcheck.Load(u.Dir).AttemptedAt.IsZero() {
		t.Error("the attempt was not recorded, so every session would start another")
	}
	before, after, err := u.Run()
	if err != nil || *calls != 1 {
		t.Fatalf("Run: %v, %d calls", err, *calls)
	}
	n := u.Report(before, after, err)
	if n.Level != LevelOK || !strings.Contains(n.Text, "updated tchess 1111111 → 2222222") || !strings.Contains(n.Hint, "exit and start again") {
		t.Errorf("report = %+v", n)
	}
}

func TestARecentAttemptIsNotRepeated(t *testing.T) {
	u, _ := testUpdater(t, true, "1111111", "2222222")
	ns, start := u.Decide(snap(selfcheck.Behind, "", time.Now().Add(-time.Hour)))
	if start {
		t.Fatal("an update started an hour after the last one")
	}
	if !strings.Contains(texts(ns), "tchess update") {
		t.Errorf("the waiting update was not named: %q", texts(ns))
	}
}

func TestAutoupdateOffOnlySaysAndNamesTheSwitch(t *testing.T) {
	Configure(Options{AutoupdateSwitch: "tchess config set autoupdate off"})
	defer Configure(Options{})
	u, _ := testUpdater(t, false, "1111111", "2222222")
	ns, start := u.Decide(snap(selfcheck.Behind, "", time.Time{}))
	if start || !strings.Contains(texts(ns), "autoupdate is off; tchess config set autoupdate on") {
		t.Fatalf("start %v, said %q", start, texts(ns))
	}

	Configure(Options{})
	ns, _ = u.Decide(snap(selfcheck.Behind, "", time.Time{}))
	if got := texts(ns); !strings.Contains(got, "autoupdate is off") || strings.Contains(got, "config") {
		t.Fatalf("with no switch configured: %q", got)
	}
}

// A pinned install is neither checked nor mentioned, even over a cached answer from before the
// pin that says it is behind.
func TestAPinnedInstallIsNeverCheckedNorUpdated(t *testing.T) {
	u, calls := testUpdater(t, true, "1111111", "2222222")
	if err := selfcheck.Save(u.Dir, snap(selfcheck.Behind, "", time.Time{})); err != nil {
		t.Fatal(err)
	}
	if err := (&Paths{Prefix: u.Prefix}).RecordPin(full40); err != nil {
		t.Fatal(err)
	}
	s := u.Snapshot()
	if s.Status.State != selfcheck.Pinned || s.Status.Pin != full40 {
		t.Fatalf("snapshot = %+v", s.Status)
	}
	if ns, start := u.Decide(s); ns != nil || start || *calls != 0 {
		t.Fatalf("a pinned install said %q, start %v, %d updates", texts(ns), start, *calls)
	}
	// Unpinned again, the pinned answer is not reused: the remote is asked.
	if err := (&Paths{Prefix: u.Prefix}).RecordPin(""); err != nil {
		t.Fatal(err)
	}
	asked := false
	u.Check = func(context.Context, string, string, string) selfcheck.Status {
		asked = true
		return selfcheck.Status{State: selfcheck.Current}
	}
	if u.Snapshot(); !asked {
		t.Error("after the pin went, the cached pinned answer stood in for a check")
	}
}

func TestABranchIsNamedAndNeverUpdated(t *testing.T) {
	for _, st := range []selfcheck.State{selfcheck.Behind, selfcheck.BranchGone} {
		u, _ := testUpdater(t, true, "1111111", "2222222")
		ns, start := u.Decide(snap(st, "f/x", time.Time{}))
		if start || !strings.Contains(texts(ns), "branch f/x") {
			t.Errorf("%s: start %v, said %q", st, start, texts(ns))
		}
	}
}

func TestAFailedOrEmptyUpdatePointsAtTheLog(t *testing.T) {
	u, _ := testUpdater(t, true, "1111111", "2222222")
	if n := u.Report("1111111", "1111111", errors.New("exit status 1")); n.Level != LevelError || !strings.Contains(n.Text, "self-update.log") {
		t.Errorf("failed: %+v", n)
	}
	if n := u.Report("1111111", "1111111", nil); n.Level != LevelWarn || !strings.Contains(n.Text, "installed nothing") {
		t.Errorf("nothing: %+v", n)
	}
}

// A fresh cached answer about the installed version is used without asking the remote; a stale
// one, or one about another version, is asked again.
func TestSnapshotUsesAFreshCache(t *testing.T) {
	u, _ := testUpdater(t, true, "1111111", "2222222")
	if err := selfcheck.Save(u.Dir, selfcheck.Snapshot{CheckedAt: time.Now(), Status: selfcheck.Status{Version: "1111111", State: selfcheck.Current}}); err != nil {
		t.Fatal(err)
	}
	if s := u.Snapshot(); s.Status.State != selfcheck.Current {
		t.Fatalf("snapshot = %+v", s)
	}
	asked := 0
	u.Check = func(context.Context, string, string, string) selfcheck.Status {
		asked++
		return selfcheck.Status{Version: "1111111", State: selfcheck.Behind, Remote: "2222222"}
	}
	if err := selfcheck.Save(u.Dir, selfcheck.Snapshot{CheckedAt: time.Now().Add(-2 * time.Hour), Status: selfcheck.Status{Version: "1111111", State: selfcheck.Current}}); err != nil {
		t.Fatal(err)
	}
	if s := u.Snapshot(); asked != 1 || s.Status.State != selfcheck.Behind {
		t.Fatalf("a stale cache was not refreshed: asked %d, %+v", asked, s)
	}
}

func TestNewAutoUpdaterIsNilWithoutAnInstall(t *testing.T) {
	t.Setenv("TCHESS_PREFIX", t.TempDir())
	if NewAutoUpdater(true) != nil {
		t.Fatal("an updater was made for a tool that is not installed")
	}
}
