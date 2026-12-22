//go:build unix

package install

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/ui"
)

func TestSweepScratchRemovesOnlyThisToolsStaleTrees(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	base := filepath.Join(home, ".cache")
	now := time.Now()
	old := now.Add(-StaleScratch - time.Minute)

	stale := readOnlyTree(t, filepath.Join(base, "tchess-update-111"))
	fresh := filepath.Join(base, "tchess-update-222")
	other := filepath.Join(base, "othertool-update-333")
	file := filepath.Join(base, "tchess-update-444")
	for _, d := range []string{fresh, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{stale, other, file} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := SweepScratch(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != stale {
		t.Errorf("SweepScratch removed %v, want only %s", removed, stale)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the stale tree is still there: %v", err)
	}
	for _, kept := range []string{fresh, other, file} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
}

func TestSweepScratchWithNoCacheDirectoryIsFine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if removed, err := SweepScratch(time.Now()); err != nil || len(removed) != 0 {
		t.Errorf("SweepScratch = %v, %v; want nothing", removed, err)
	}
}

func TestInterruptibleSendsSIGINTBeforeKilling(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "trapped")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := interruptible(ctx, "sh", "-c", `trap 'echo yes > "$0"; exit 130' INT; while :; do sleep 0.05; done`, mark)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	cancel()
	start := time.Now()
	_ = cmd.Wait()
	if time.Since(start) >= CancelGrace {
		t.Errorf("the child was only stopped by the kill after %v", time.Since(start))
	}
	if b, err := os.ReadFile(mark); err != nil || strings.TrimSpace(string(b)) != "yes" {
		t.Errorf("the child's INT trap did not run: %q, %v", b, err)
	}
}

func TestInterruptibleKillsAChildThatIgnoresSIGINT(t *testing.T) {
	defer func(g time.Duration) { CancelGrace = g }(CancelGrace)
	CancelGrace = 300 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	cmd := interruptible(ctx, "sh", "-c", `trap '' INT; while :; do sleep 0.05; done`)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a child ignoring SIGINT was never killed")
	}
}

// A build step runs in a process group of its own and the interrupt goes to the whole group,
// once: sh and the engine client it waits on both see it, and neither sees it twice.
func TestInterruptibleGroupSignalsTheWholeGroupOnce(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "trapped")
	ctx, cancel := context.WithCancel(context.Background())
	inner := `trap 'echo inner >> "$0"; exit 130' INT; while :; do sleep 0.05; done`
	cmd := interruptibleGroup(ctx, "sh", "-c", `sh -c "$1" "$0"`, mark, inner)
	done := make(chan error, 1)
	go func() { done <- runGroup(ctx, cmd) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(CancelGrace + 5*time.Second):
		t.Fatal("the group was never stopped")
	}
	b, err := os.ReadFile(mark)
	if err != nil || strings.Count(string(b), "inner") != 1 {
		t.Errorf("the grandchild saw the interrupt %d times, want once: %q, %v", strings.Count(string(b), "inner"), b, err)
	}
}

// Whatever the step started and left running is killed once the step has been waited for.
func TestRunGroupKillsWhatTheStepLeftRunning(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := interruptibleGroup(ctx, "sh", "-c", `sleep 60 & echo $! > "$0"; trap 'exit 130' INT; while :; do sleep 0.05; done`, pidFile)
	done := make(chan error, 1)
	go func() { done <- runGroup(ctx, cmd) }()
	var pid int
	for deadline := time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("the step never started its background child")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(CancelGrace + 5*time.Second):
		t.Fatal("the step was never stopped")
	}
	for deadline := time.Now().Add(3 * time.Second); running(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the background child %d outlived its step", pid)
		}
	}
}

// running reports whether pid is a live process, a zombie nobody has reaped yet counting as
// gone: inside a container the reaper may be slow or missing.
func running(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return true
	}
	s := string(b)
	if i := strings.LastIndexByte(s, ')'); i >= 0 && i+2 < len(s) {
		return s[i+2] != 'Z'
	}
	return true
}

func TestUpdateThatFailsLeavesNothingBehind(t *testing.T) {
	env := updateFixture(t, "exit 1")
	stale := readOnlyTree(t, filepath.Join(env.home, ".cache", "tchess-update-old"))
	old := time.Now().Add(-StaleScratch - time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	if code := Update(ui.New(&strings.Builder{}), UpdateOptions{Force: true}); code != 1 {
		t.Fatalf("Update = %d, want 1 for a failed build", code)
	}
	env.assertClean(t)
}

func TestUpdateInterruptedLeavesNothingBehind(t *testing.T) {
	env := updateFixture(t, `trap 'kill "$!" 2>/dev/null; echo yes > "$KIT_TEST_MARK.trap"; exit 130' INT
echo started > "$KIT_TEST_MARK"
sleep 30 >/dev/null 2>&1 &
wait`)

	result := make(chan int, 1)
	go func() { result <- Update(ui.New(&strings.Builder{}), UpdateOptions{Force: true}) }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(env.mark); err == nil {
			break
		}
		select {
		case code := <-result:
			t.Fatalf("Update returned %d before the build started", code)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the build never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-result:
		if code != 130 {
			t.Errorf("an interrupted Update = %d, want 130", code)
		}
	case <-time.After(CancelGrace + 10*time.Second):
		t.Fatal("Update did not return after SIGINT")
	}
	if _, err := os.Stat(env.mark + ".trap"); err != nil {
		t.Errorf("build.sh never got SIGINT, so its trap could not remove a container: %v", err)
	}
	env.assertClean(t)
}

type updateEnv struct {
	home, cache, mark string
}

func (e updateEnv) assertClean(t *testing.T) {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(e.home, ".cache", "tchess-update-*"))
	if len(left) > 0 {
		t.Errorf("scratch trees left behind: %v", left)
	}
	if selfcheck.Locked(e.cache) {
		t.Error("the update lock is still held")
	}
}

// updateFixture is a machine where `tchess update` can run end to end with no network and no
// container engine: a local repository as the origin, a fake engine on PATH, and a build.sh
// whose body is given. The build runs the clone's build.sh, so the body is what is tested.
func updateFixture(t *testing.T, buildBody string) updateEnv {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	cache := filepath.Join(home, ".cache", "tchess")
	t.Setenv("TCHESS_CACHE_DIR", cache)
	t.Setenv("TCHESS_PREFIX", filepath.Join(home, ".tchess"))
	t.Setenv("TCHESS_BIN_DIR", filepath.Join(home, "bin"))

	bin := filepath.Join(home, "fakebin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "fake-engine"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TCHESS_CONTAINER_ENGINE", "fake-engine")

	repo := filepath.Join(home, "origin")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "build.sh"), []byte("#!/bin/sh\n"+buildBody+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", "build.sh")
	git("commit", "-q", "-m", "build")
	t.Setenv("TCHESS_REPO", repo)

	mark := filepath.Join(home, "build-started")
	t.Setenv("KIT_TEST_MARK", mark)
	return updateEnv{home: home, cache: cache, mark: mark}
}

// readOnlyTree is a scratch tree with a Go module cache in it, read-only as Go writes one.
func readOnlyTree(t *testing.T, dir string) string {
	t.Helper()
	mod := filepath.Join(dir, ".gocache", "mod", "example.com", "pkg@v1.0.0")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module example.com/pkg\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mod, 0o555); err != nil {
		t.Fatal(err)
	}
	return dir
}
