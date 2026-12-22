package phaselog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tailchess/internal/kit/fsx"
)

// Store keeps one run in progress as a JSON file, Dir/Name.json, written whole through a
// temporary file, a sync and a rename, so a crash or a power loss mid-write leaves the old file
// and never half a one.
// A finished run is archived beside it as Name-<stamp>.json and the in-progress file removed.
// The document is the tool's own type, so its fields stay its contract.
type Store struct {
	Dir  string
	Name string
}

func (s Store) path() string { return filepath.Join(s.Dir, s.Name+".json") }

// Path is the in-progress file.
func (s Store) Path() string { return s.path() }

// Load reads the run in progress into v. found is false, with no error, when there is none.
//
// A file that does not parse, the empty file a power loss can leave, falls back to the copy the
// write before last kept as Name.json.bak, so a run continues one step back rather than not at
// all. Only when neither parses is it an error.
func (s Store) Load(v any) (found bool, err error) {
	found, err = s.loadFrom(s.path(), v)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return found, nil
	}
	if bfound, berr := s.loadFrom(s.backup(), v); berr == nil && bfound {
		return true, nil
	}
	return false, err
}

func (s Store) loadFrom(p string, v any) (bool, error) {
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		if p == s.path() {
			return false, nil
		}
		return false, err
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return false, fmt.Errorf("%s is not a %s record: %w", p, s.Name, err)
	}
	return true, nil
}

func (s Store) backup() string { return s.path() + ".bak" }

// Lock takes the store's lock, Dir/Name.lock, and returns its release. A tool holds it from its
// Load to its Save, so two shells running phases of one run cannot each add a step to their own
// copy and have the second write drop the first one's step. It does not wait: a held lock is
// ErrBusy. The kernel drops it when the holder exits, so it is never stale.
func (s Store) Lock() (release func(), err error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	release, err = fsx.Lock(filepath.Join(s.Dir, s.Name+".lock"))
	if errors.Is(err, fsx.ErrLocked) {
		return nil, ErrBusy
	}
	return release, err
}

// ErrBusy is another process holding the store's lock: a phase of the same run in another shell.
var ErrBusy = errors.New("another process is running a phase of this run")

// Update is Load, fn and Save under the lock, for a change that is quick. fn gets found as Load
// reports it, and its error stops the save.
func (s Store) Update(v any, fn func(found bool) error) error {
	release, err := s.Lock()
	if err != nil {
		return err
	}
	defer release()
	found, err := s.Load(v)
	if err != nil {
		return err
	}
	if err := fn(found); err != nil {
		return err
	}
	return s.Save(v)
}

// Save writes the run in progress, keeping the file it replaces as Name.json.bak.
func (s Store) Save(v any) error {
	if raw, err := os.ReadFile(s.path()); err == nil && json.Valid(raw) {
		_ = os.MkdirAll(s.Dir, 0o700)
		_ = fsx.WriteFile(s.backup(), raw, 0o600)
	}
	return writeAtomic(s.path(), v)
}

// Archive writes the finished run as Name-<stamp>.json, then removes the in-progress file.
// stamp names the run, its start time for instance, and must be safe in a file name.
func (s Store) Archive(v any, stamp string) (string, error) {
	if strings.ContainsAny(stamp, `/\`) || stamp == "" {
		return "", fmt.Errorf("archive stamp %q is not a file name part", stamp)
	}
	p := filepath.Join(s.Dir, s.Name+"-"+stamp+".json")
	if err := writeAtomic(p, v); err != nil {
		return "", err
	}
	if err := os.Remove(s.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	_ = os.Remove(s.backup())
	return p, nil
}

// Archived is every archived run's file, oldest stamp first.
func (s Store) Archived() ([]string, error) {
	m, err := filepath.Glob(filepath.Join(s.Dir, s.Name+"-*.json"))
	sort.Strings(m)
	return m, err
}

func writeAtomic(p string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return fsx.WriteFile(p, append(raw, '\n'), 0o600)
}
