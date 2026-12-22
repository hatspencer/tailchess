// Package fsx is the kit's file primitives that must survive a crash and a second process: a
// whole-file write that leaves either the old file or the new one, never a torn or empty one,
// a copy that replaces a running binary instead of overwriting it, a symlink swap with no
// moment where the link is missing, and (re-exported from flock) an exclusive lock the kernel
// drops when its holder dies.
//
// Rules it encodes:
//
//   - Write to a unique temp file in the same directory (a fixed temp name lets two writers
//     interleave; another directory may be another filesystem, where rename is not atomic).
//   - fsync the file, rename it over the target, then fsync the directory, so the rename itself
//     survives a power loss.
//   - On any failure remove the temp file and leave the target as it was.
//
// Anything a later run reads back (install records, caches, state files) and that two shells
// may write at once goes through here:
//
//	if err := fsx.WriteFile(path, data, 0o600); err != nil { ... }
package fsx

import (
	"os"
	"path/filepath"

	"tailchess/internal/kit/flock"
)

// WriteFile writes data to path whole: through a unique temp file in the same directory, synced,
// given perm, renamed over path, and the directory synced so the rename itself survives a power
// loss. A failure at any step removes the temp file and leaves path as it was.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	done = true
	SyncDir(dir)
	return nil
}

// CopyFile copies src to dst whole, as WriteFile does, streaming rather than reading src into
// memory. dst is replaced by a rename, so a binary that is running is replaced, not overwritten.
func CopyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.ReadFrom(in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		return err
	}
	if err := os.Rename(name, dst); err != nil {
		return err
	}
	done = true
	SyncDir(dir)
	return nil
}

// Symlink points link at target, replacing whatever link was, without a moment in which link
// does not exist: the new link is made under a temp name and renamed over the old one.
func Symlink(target, link string) error {
	dir := filepath.Dir(link)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(link)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	if err := os.Symlink(target, name); err != nil {
		return err
	}
	if err := os.Rename(name, link); err != nil {
		_ = os.Remove(name)
		return err
	}
	SyncDir(dir)
	return nil
}

// SyncDir syncs a directory, so a rename into it is on disk. Best effort: some filesystems
// refuse to sync a directory, and the rename has already happened.
func SyncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// ErrLocked is flock.ErrLocked, so errors.Is matches either name.
var ErrLocked = flock.ErrLocked

// Lock is flock.TryLock: it does not wait, and a lock held elsewhere is ErrLocked.
func Lock(path string) (release func(), err error) { return flock.TryLock(path) }

// LockWait is flock.Lock, which waits for the lock instead of refusing.
func LockWait(path string) (release func(), err error) { return flock.Lock(path) }

// Held is flock.Held.
func Held(path string) bool { return flock.Held(path) }
