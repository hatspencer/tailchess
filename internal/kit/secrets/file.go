package secrets

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"tailchess/internal/kit/flock"
	"tailchess/internal/kit/fsx"
)

// FileStore is one file per secret in Dir: the directory 0700, every file 0600. Names
// starting with '.' are the store's own: the lock, the keyring index and temporary files.
type FileStore struct {
	Dir string
}

const (
	lockName  = ".lock"
	indexName = ".index"
)

// checkPerms is false where Unix permission bits mean nothing.
var checkPerms = runtime.GOOS != "windows"

// Get reads name. ErrNotFound when there is no file; ErrInsecure when the file is not a
// regular file or other users could read it.
func (f *FileStore) Get(name string) (string, error) {
	if err := ValidName(name); err != nil {
		return "", err
	}
	path := filepath.Join(f.Dir, name)
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s is not a regular file", ErrInsecure, path)
	}
	if checkPerms && fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%w: %s has mode %04o, other users may read it; run chmod 600 %s",
			ErrInsecure, path, fi.Mode().Perm(), path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(b) == 0 {
		return "", ErrNotFound
	}
	return string(b), nil
}

// Set writes name whole, through a temporary file and a rename, under the directory lock.
func (f *FileStore) Set(name, value string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	return f.locked(func() error {
		return fsx.WriteFile(filepath.Join(f.Dir, name), []byte(value), 0o600)
	})
}

// Delete removes name. Absent is not an error.
func (f *FileStore) Delete(name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	path := filepath.Join(f.Dir, name)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return f.locked(func() error {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	})
}

// Names lists the secrets held as files, sorted.
func (f *FileStore) Names() ([]string, error) {
	ents, err := os.ReadDir(f.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() && ValidName(e.Name()) == nil {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// CheckDir reports a fallback directory, or a file in it, that other users could read. A
// missing directory is fine: it is created 0700 on the first write.
func (f *FileStore) CheckDir() error {
	if !checkPerms {
		return nil
	}
	fi, err := os.Stat(f.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o, want 0700", ErrInsecure, f.Dir, fi.Mode().Perm())
	}
	names, err := f.Names()
	if err != nil {
		return err
	}
	for _, n := range names {
		if fi, err := os.Lstat(filepath.Join(f.Dir, n)); err == nil && fi.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("%w: %s has mode %04o, want 0600", ErrInsecure, filepath.Join(f.Dir, n), fi.Mode().Perm())
		}
	}
	return nil
}

// locked runs fn holding the directory's lock, with the directory created and tightened to
// 0700 first: MkdirAll obeys the umask, and a directory made by something else may be wider.
func (f *FileStore) locked(fn func() error) error {
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return err
	}
	if checkPerms {
		if err := os.Chmod(f.Dir, 0o700); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), lockWait)
	defer cancel()
	unlock, err := flock.LockContext(ctx, filepath.Join(f.Dir, lockName))
	if err != nil {
		return fmt.Errorf("secret store %s is busy: %w", f.Dir, err)
	}
	defer unlock()
	return fn()
}

// indexed is the names recorded as stored in the keyring.
func (f *FileStore) indexed() ([]string, error) {
	b, err := os.ReadFile(filepath.Join(f.Dir, indexName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if n := strings.TrimSpace(sc.Text()); ValidName(n) == nil {
			out = append(out, n)
		}
	}
	return out, nil
}

// index records name as stored in the keyring (add) or no longer stored (!add).
func (f *FileStore) index(name string, add bool) error {
	return f.locked(func() error {
		names, err := f.indexed()
		if err != nil {
			return err
		}
		set := map[string]bool{}
		for _, n := range names {
			set[n] = true
		}
		if set[name] == add {
			return nil
		}
		if add {
			set[name] = true
		} else {
			delete(set, name)
		}
		out := make([]string, 0, len(set))
		for n := range set {
			out = append(out, n)
		}
		sort.Strings(out)
		data := strings.Join(out, "\n")
		if data != "" {
			data += "\n"
		}
		return fsx.WriteFile(filepath.Join(f.Dir, indexName), []byte(data), 0o600)
	})
}
