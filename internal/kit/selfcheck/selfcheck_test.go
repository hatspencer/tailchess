package selfcheck

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tailchess/internal/kit/tool"
)

func TestSameIgnoresAbbreviationAndDirty(t *testing.T) {
	if !Same("abcdef1", "abcdef1234567") || !Same("ABCDEF1-dirty", "abcdef1") {
		t.Error("one commit read as two")
	}
	if Same("abcdef1", "abcdef2") || Same("", "abcdef1") || Same("abc", "abc") {
		t.Error("different or unknowable commits read as one")
	}
}

func TestCheckReadsEachState(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "1")
	one := git("rev-parse", "--short=7", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "2")
	two := git("rev-parse", "--short=7", "HEAD")
	for _, c := range []struct {
		installed, branch string
		want              State
	}{{two, "", Current}, {one, "", Behind}, {one, "gone", BranchGone}} {
		if s := Check(context.Background(), repo, c.installed, c.branch); s.State != c.want {
			t.Errorf("%+v: got %s", c, s.State)
		}
	}
}

func TestAnUnreachableRemoteIsUnknown(t *testing.T) {
	s := Check(context.Background(), filepath.Join(t.TempDir(), "nope"), "abcdef1", "")
	if s.State != Unknown || s.Error == "" {
		t.Fatalf("got %+v", s)
	}
	if s := Check(context.Background(), "", "abcdef1", ""); s.State != Unknown {
		t.Fatalf("no repo: got %+v", s)
	}
}

func TestSnapshotRoundTripsAndAges(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Second)
	if err := Save(dir, Snapshot{CheckedAt: now, Status: Status{State: Behind}}); err != nil {
		t.Fatal(err)
	}
	s := Load(dir)
	if s.Status.State != Behind || !s.Fresh(time.Hour, now.Add(time.Minute)) || s.Fresh(time.Hour, now.Add(2*time.Hour)) {
		t.Fatalf("got %+v", s)
	}
	if err := os.WriteFile(filepath.Join(dir, SnapshotFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Load(dir).Fresh(time.Hour, now) {
		t.Error("a corrupt snapshot read as fresh")
	}
}

func TestLockIsExclusiveUntilReleased(t *testing.T) {
	dir := t.TempDir()
	release, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Lock(dir)
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("second lock: %v", err)
	}
	if !strings.Contains(err.Error(), tool.Name()) {
		t.Errorf("the locked error does not name the tool: %v", err)
	}
	if !Locked(dir) {
		t.Fatal("Locked says free while held")
	}
	release()
	if Locked(dir) {
		t.Fatal("Locked says held after release")
	}
	again, err := Lock(dir)
	if err != nil {
		t.Fatalf("relock after release: %v", err)
	}
	again()
}

// A lock file left behind by a holder that is gone is just a file: the kernel lock went with
// the process, and the next Lock takes it at once.
func TestALeftoverLockFileIsNotHeld(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LockFile), []byte("12345\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Locked(dir) {
		t.Fatal("a leftover file reads as held")
	}
	release, err := Lock(dir)
	if err != nil {
		t.Fatalf("a leftover file blocked the lock: %v", err)
	}
	release()
}

// The update lock creates the cache directory 0700 and its files 0600, and leaves an existing
// directory's mode alone.
func TestLockKeepsTheCacheDirectoryPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions")
	}
	fresh := filepath.Join(t.TempDir(), "fresh")
	release, err := Lock(fresh)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if info, err := os.Stat(fresh); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("a new cache directory: %v, %v", info.Mode().Perm(), err)
	}
	if fi, err := os.Stat(filepath.Join(fresh, LockFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("lock file: %v %v", fi, err)
	}
	if err := Save(fresh, Snapshot{CheckedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(fresh, SnapshotFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("snapshot: %v %v", fi, err)
	}

	chosen := filepath.Join(t.TempDir(), "chosen")
	if err := os.Mkdir(chosen, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(chosen, 0o755); err != nil {
		t.Fatal(err)
	}
	release, err = Lock(chosen)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if info, _ := os.Stat(chosen); info.Mode().Perm() != 0o755 {
		t.Errorf("an existing directory was changed to %v", info.Mode().Perm())
	}
}

func TestAReleasedToolIsComparedWithItsLatestRelease(t *testing.T) {
	commit := "0123456789abcdef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/COMMIT" || commit == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(commit + "\n"))
	}))
	defer srv.Close()
	t.Setenv("TCHESS_RELEASES", srv.URL)
	// No repository and, as far as this check goes, no git: the release answers.
	if s := Check(context.Background(), "", "0123456", ""); s.State != Current {
		t.Errorf("installed is the release: got %+v", s)
	}
	if s := Check(context.Background(), "", "fedcba9", ""); s.State != Behind || s.Remote != commit {
		t.Errorf("installed is older: got %+v", s)
	}
	// A followed branch is source: the release has nothing to say about it.
	if s := Check(context.Background(), "", "0123456", "feature/x"); s.State != Unknown {
		t.Errorf("a branch was answered by the release: got %+v", s)
	}
	commit = ""
	if s := Check(context.Background(), "", "0123456", ""); s.State != Unknown || s.Error == "" {
		t.Errorf("a release that does not answer: got %+v", s)
	}
}
