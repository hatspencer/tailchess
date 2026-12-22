package flock

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tests re-execute their own binary as the second process: a lock taken by this process
// proves nothing about another one, and another process is what the lock is for.
const helperEnv = "KIT_FLOCK_HELPER"

func TestMain(m *testing.M) {
	if spec := os.Getenv(helperEnv); spec != "" {
		os.Exit(helper(spec))
	}
	os.Exit(m.Run())
}

// helper is the child's side. "hold <path>" takes the lock, says "held" and keeps it until its
// stdin closes. "count <path> <counter> <n>" adds one to the counter file n times, each a
// read-modify-write under the lock.
func helper(spec string) int {
	f := strings.Fields(spec)
	switch f[0] {
	case "hold":
		unlock, err := TryLock(f[1])
		if err != nil {
			fmt.Println("error", err)
			return 2
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		unlock()
		return 0
	case "count":
		n, _ := strconv.Atoi(f[3])
		for range n {
			unlock, err := Lock(f[1])
			if err != nil {
				fmt.Println("error", err)
				return 2
			}
			b, _ := os.ReadFile(f[2])
			v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			time.Sleep(200 * time.Microsecond)
			if err := os.WriteFile(f[2], []byte(strconv.Itoa(v+1)), 0o600); err != nil {
				unlock()
				return 2
			}
			unlock()
		}
		return 0
	}
	return 3
}

func needFlock(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("the lock is advisory only here")
	}
}

type holder struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

// hold starts a child that takes the lock on path and returns once it says it holds it.
func hold(t *testing.T, path string) *holder {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=hold "+path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &holder{cmd: cmd, stdin: stdin}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "held" {
		t.Fatalf("the child did not take the lock: %q %v", line, err)
	}
	return h
}

func TestAnotherProcessHoldingRefusesTryLockAndTimesOutLockContext(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	hold(t, p)

	if _, err := TryLock(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("TryLock while another process holds it: %v", err)
	}
	if !Held(p) {
		t.Fatal("Held says free while another process holds it")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := LockContext(ctx, p)
	if !errors.Is(err, ErrLocked) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("LockContext past its deadline: %v", err)
	}
	if waited := time.Since(start); waited < 100*time.Millisecond || waited > 5*time.Second {
		t.Fatalf("LockContext waited %v for a 150ms deadline", waited)
	}
}

func TestLockContextTakesTheLockWhenTheOtherProcessReleases(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	h := hold(t, p)

	got := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		unlock, err := LockContext(ctx, p)
		if err == nil {
			unlock()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("took the lock while the child held it: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	_ = h.stdin.Close()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("after the child released: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting after the child released")
	}
	if err := h.cmd.Wait(); err != nil {
		t.Fatalf("child: %v", err)
	}
}

func TestLockWaitsForTheOtherProcess(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	h := hold(t, p)
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = h.stdin.Close()
	}()
	start := time.Now()
	unlock, err := Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if time.Since(start) < 50*time.Millisecond {
		t.Fatal("Lock returned before the child released")
	}
}

func TestProcessesContendingNeverInterleave(t *testing.T) {
	needFlock(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "x.lock")
	counter := filepath.Join(dir, "counter")
	const procs, each = 4, 25
	var wg sync.WaitGroup
	errs := make(chan error, procs)
	for range procs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^$")
			cmd.Env = append(os.Environ(), fmt.Sprintf("%s=count %s %s %d", helperEnv, p, counter, each))
			if out, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Errorf("%v: %s", err, out)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	b, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != strconv.Itoa(procs*each) {
		t.Fatalf("counter %s, want %d: two processes were inside the lock at once", got, procs*each)
	}
}

func TestAHolderThatDiesLeavesNothingStale(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	h := hold(t, p)
	if err := h.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = h.cmd.Wait()

	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the lock file should outlive its holder: %v", err)
	}
	if Held(p) {
		t.Fatal("Held says held after the holder was killed")
	}
	unlock, err := TryLock(p)
	if err != nil {
		t.Fatalf("TryLock after the holder was killed: %v", err)
	}
	unlock()
}

func TestAnOldLockFileWithContentIsTakenAtOnce(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	if err := os.WriteFile(p, []byte("12345\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	unlock, err := TryLock(p)
	if err != nil {
		t.Fatalf("a file nobody holds: %v", err)
	}
	unlock()
	if b, _ := os.ReadFile(p); string(b) != "12345\n" {
		t.Fatalf("the lock rewrote the file: %q", b)
	}
}

func TestTwoOpensInOneProcessExclude(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := TryLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TryLock(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("second TryLock: %v", err)
	}
	unlock()
	unlock()
	again, err := TryLock(p)
	if err != nil {
		t.Fatalf("after a double unlock: %v", err)
	}
	again()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("release removed the lock file: %v", err)
	}
}

func TestLockContextTakesAFreeLockEvenWhenDone(t *testing.T) {
	needFlock(t)
	p := filepath.Join(t.TempDir(), "x.lock")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	unlock, err := LockContext(ctx, p)
	if err != nil {
		t.Fatalf("a free lock with a done context: %v", err)
	}
	if _, err := LockContext(ctx, p); !errors.Is(err, ErrLocked) || !errors.Is(err, context.Canceled) {
		t.Fatalf("a held lock with a done context: %v", err)
	}
	unlock()
	unlock, err = LockContext(context.Background(), p)
	if err != nil {
		t.Fatalf("a context that is never done: %v", err)
	}
	unlock()
}

func TestNewFileAndDirectoryArePrivate(t *testing.T) {
	needFlock(t)
	dir := filepath.Join(t.TempDir(), "made")
	p := filepath.Join(dir, "x.lock")
	unlock, err := TryLock(p)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if fi, _ := os.Stat(dir); fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("directory %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("lock file %v", fi.Mode().Perm())
	}
	if Held(filepath.Join(dir, "missing")) {
		t.Error("a missing file is held")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
		t.Error("Held created the file")
	}
}
