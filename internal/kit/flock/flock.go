// Package flock is an exclusive lock on a file that the kernel drops when its holder dies.
//
// Two shells running the same tool at once both read a record, change it and write it back, and
// the second write loses the first: a state file, the update lock, a phase record. A lock file
// judged stale after some minutes lets two holders break it at once and breaks into a slow
// holder; a kernel lock (flock(2)) belongs to the open file, so it is released when the
// process exits, crash and kill -9 included, and it is never stale and never needs breaking.
//
// The lock file is left in place on release: removing it would let a third process lock a new
// file at the same path while a second still holds the old one. A file left behind by a holder
// that died is just a file, and the next Lock takes it at once.
//
// The kit targets macOS and Linux. Elsewhere the lock is advisory only and always granted,
// which keeps the code building.
//
//	unlock, err := flock.TryLock(filepath.Join(dir, "state.lock"))
//	if errors.Is(err, flock.ErrLocked) {
//		return fmt.Errorf("another run is in progress")
//	}
//	defer unlock()
package flock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ErrLocked is a lock another process holds. TryLock returns it as is; LockContext wraps it
// together with the context's error when the wait ends.
var ErrLocked = errors.New("locked by another process")

// The interval LockContext polls at starts small, so a short hold costs little latency, and
// grows to a ceiling, so a long hold costs little CPU.
const (
	pollMin = 5 * time.Millisecond
	pollMax = 100 * time.Millisecond
)

// TryLock takes the lock on path without waiting, creating the file 0600 and its directory
// 0700 when missing. A lock held elsewhere is ErrLocked. The returned unlock releases it and is
// safe to call more than once.
func TryLock(path string) (unlock func(), err error) {
	return take(path, false)
}

// Lock takes the lock on path, waiting for as long as another process holds it.
func Lock(path string) (unlock func(), err error) {
	return take(path, true)
}

// LockContext takes the lock on path, waiting until ctx is done. Use context.WithTimeout for a
// bounded wait. A lock that is free is taken even when ctx is already done. When the wait ends
// without the lock the error matches both ErrLocked and ctx.Err() under errors.Is. A context
// that can never be done waits in the kernel, as Lock does.
func LockContext(ctx context.Context, path string) (unlock func(), err error) {
	if ctx.Done() == nil {
		return Lock(path)
	}
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	wait := pollMin
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		err := lockFile(f, false)
		if err == nil {
			return release(f), nil
		}
		if !errors.Is(err, ErrLocked) {
			_ = f.Close()
			return nil, err
		}
		// Since Go 1.23 Reset drops a value the timer sent that nobody read, so no drain.
		timer.Reset(wait)
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("%w: %w", ErrLocked, ctx.Err())
		case <-timer.C:
		}
		wait = min(wait*2, pollMax)
	}
}

// Held reports whether another process holds the lock on path now, without keeping it. A
// missing file is not held, and Held never creates one.
func Held(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	if err := lockFile(f, false); err != nil {
		return errors.Is(err, ErrLocked)
	}
	_ = unlockFile(f)
	return false
}

func take(path string, wait bool) (func(), error) {
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f, wait); err != nil {
		_ = f.Close()
		return nil, err
	}
	return release(f), nil
}

func open(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

func release(f *os.File) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = unlockFile(f)
			_ = f.Close()
		})
	}
}
