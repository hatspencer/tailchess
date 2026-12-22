package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"tailchess/internal/kit/tool"
)

// The backends a value can live in, as Backend and Entry name them.
const (
	BackendKeychain      = "keychain"       // the macOS login keychain
	BackendSecretService = "secret-service" // the Linux Secret Service (GNOME Keyring, KeePassXC and other providers)
	BackendFile          = "file"           // mode-0600 files
	BackendNone          = "none"           // no store: policy off, or nothing usable
)

var (
	// ErrNotFound is a name the store does not hold.
	ErrNotFound = errors.New("secret not found")
	// ErrUnavailable is a keyring that cannot be used without prompting: none on this
	// platform, no session bus, a missing helper program, a locked collection, a timeout.
	ErrUnavailable = errors.New("keyring not available")
	// ErrLocked is a keyring that is present but locked. It matches ErrUnavailable.
	ErrLocked = fmt.Errorf("%w: it is locked, and unlocking it would raise a prompt", ErrUnavailable)
	// ErrTimeout is a keyring that did not answer in time. It matches ErrUnavailable.
	ErrTimeout = fmt.Errorf("%w: it did not answer in time", ErrUnavailable)
	// ErrDisabled is a write under PolicyOff.
	ErrDisabled = errors.New("the secret store is turned off")
	// ErrInsecure is a fallback file or directory other users could read.
	ErrInsecure = errors.New("insecure permissions")
	// ErrInvalidName is a name that is not a safe secret name.
	ErrInvalidName = errors.New("invalid secret name")
)

// Store is a set of named secrets. Every method is safe for concurrent use and none of them
// prompts.
type Store interface {
	// Get reads name. ErrNotFound when no backend holds it.
	Get(name string) (string, error)
	// Set stores value under name, replacing any previous value. An empty value is refused;
	// use Delete.
	Set(name, value string) error
	// Delete removes name from every backend. Absent everywhere is not an error.
	Delete(name string) error
	// List names the stored secrets, sorted, never with their values.
	List() ([]Entry, error)
	// Backend is where a Set would write now: BackendKeychain, BackendSecretService,
	// BackendFile or BackendNone.
	Backend() string
}

// Entry is one stored secret in a listing.
type Entry struct {
	Name    string
	Backend string
}

// Policy is which backends the store may use.
type Policy string

// The policies <PREFIX>_SECRETS accepts.
const (
	PolicyAuto    Policy = "auto"
	PolicyKeyring Policy = "keyring"
	PolicyFile    Policy = "file"
	PolicyOff     Policy = "off"
)

// DefaultTimeout bounds every keyring call. Long enough for a helper process to start on a
// loaded machine, short enough that a hung keyring is a pause and not a hang.
var DefaultTimeout = 2 * time.Second

// lockWait bounds the wait for another process's write to the fallback directory.
var lockWait = 10 * time.Second

// Config builds a Keystore. The zero value is a file-less, keyring-less store; Open fills it
// from the tool identity and environment.
type Config struct {
	// Policy defaults to PolicyAuto.
	Policy Policy
	// Keyring is the native store, nil for none.
	Keyring Keyring
	// Dir is the fallback directory, "" for none.
	Dir string
	// Timeout bounds each keyring call; DefaultTimeout when zero.
	Timeout time.Duration
}

// Keystore is the Store over a keyring with a directory of files behind it.
type Keystore struct {
	policy  Policy
	ring    Keyring
	file    *FileStore
	timeout time.Duration

	mu     sync.Mutex
	probed bool
	ringOK bool
	why    error // why the keyring is not used, once known
}

var _ Store = (*Keystore)(nil)

// Open is the store for the running tool: the policy from <PREFIX>_SECRETS, the platform's
// keyring under the service name tool.Name(), the files in DefaultDir and the timeout from
// <PREFIX>_SECRETS_TIMEOUT.
func Open() *Keystore {
	p, _ := PolicyFromEnv()
	cfg := Config{Policy: p, Dir: DefaultDir(), Timeout: TimeoutFromEnv()}
	if p == PolicyAuto || p == PolicyKeyring {
		cfg.Keyring = nativeKeyring(tool.Name())
	}
	return New(cfg)
}

// New is a Keystore over cfg.
func New(cfg Config) *Keystore {
	s := &Keystore{policy: cfg.Policy, ring: cfg.Keyring, timeout: cfg.Timeout}
	if s.policy == "" {
		s.policy = PolicyAuto
	}
	if s.timeout <= 0 {
		s.timeout = DefaultTimeout
	}
	switch s.policy {
	case PolicyFile, PolicyOff:
		s.ring = nil
	}
	if cfg.Dir != "" && s.policy != PolicyOff {
		s.file = &FileStore{Dir: cfg.Dir}
	}
	return s
}

// PolicyFromEnv reads <PREFIX>_SECRETS. An unknown value is PolicyAuto and an error naming
// it, which a doctor reports; a command just carries on with auto.
func PolicyFromEnv() (Policy, error) {
	raw := tool.Getenv("SECRETS")
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return PolicyAuto, nil
	case "keyring", "keychain", "native":
		return PolicyKeyring, nil
	case "file", "files":
		return PolicyFile, nil
	case "off", "none", "0", "false":
		return PolicyOff, nil
	}
	return PolicyAuto, fmt.Errorf("%s=%q is not one of auto, keyring, file, off", tool.Env("SECRETS"), raw)
}

// TimeoutFromEnv reads <PREFIX>_SECRETS_TIMEOUT as a Go duration ("500ms", "3s"), or
// DefaultTimeout.
func TimeoutFromEnv() time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(tool.Getenv("SECRETS_TIMEOUT"))); err == nil && d > 0 {
		return d
	}
	return DefaultTimeout
}

// DefaultDir is the fallback directory: <PREFIX>_SECRETS_DIR, else <config dir>/secrets,
// else $XDG_STATE_HOME/<name>/secrets for a tool that keeps no configuration directory.
func DefaultDir() string {
	if v := tool.Getenv("SECRETS_DIR"); v != "" {
		return v
	}
	if d := tool.ConfigDir(); d != "" {
		return filepath.Join(d, "secrets")
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" || !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, tool.Name(), "secrets")
}

// Policy is the store's policy.
func (s *Keystore) Policy() Policy { return s.policy }

// Dir is the fallback directory, "" when there is none.
func (s *Keystore) Dir() string {
	if s.file == nil {
		return ""
	}
	return s.file.Dir
}

// Backend is where a Set would write now. It probes the keyring once, without prompting and
// within the timeout.
func (s *Keystore) Backend() string {
	if s.ringUsable() {
		return s.ring.Name()
	}
	if s.file != nil && s.policy != PolicyKeyring {
		return BackendFile
	}
	return BackendNone
}

// bounded runs fn with a deadline, and returns at the deadline even if fn ignores it.
func (s *Keystore) bounded(fn func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(ctx) }()
	select {
	case err := <-done:
		if err != nil && ctx.Err() != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w (%s)", ErrTimeout, s.timeout)
		}
		return err
	case <-ctx.Done():
		return fmt.Errorf("%w (%s)", ErrTimeout, s.timeout)
	}
}

// ringUsable probes the keyring the first time it is asked, and remembers the answer.
func (s *Keystore) ringUsable() bool {
	if s.ring == nil {
		return false
	}
	s.mu.Lock()
	probed, ok := s.probed, s.ringOK
	s.mu.Unlock()
	if probed {
		return ok
	}
	err := s.bounded(s.ring.Probe)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.probed {
		s.probed, s.ringOK, s.why = true, err == nil, err
	}
	return s.ringOK
}

// markDown stops this Keystore asking a keyring that has failed.
func (s *Keystore) markDown(err error) {
	s.mu.Lock()
	s.probed, s.ringOK, s.why = true, false, err
	s.mu.Unlock()
}

func (s *Keystore) unavailable() error {
	s.mu.Lock()
	why := s.why
	s.mu.Unlock()
	if s.ring == nil {
		return fmt.Errorf("%w: there is no keyring on this platform", ErrUnavailable)
	}
	if why == nil {
		return ErrUnavailable
	}
	return why
}

// Get reads name: the keyring first, then the files.
func (s *Keystore) Get(name string) (string, error) {
	if err := ValidName(name); err != nil {
		return "", err
	}
	if s.policy == PolicyOff {
		return "", ErrNotFound
	}
	if s.ringUsable() {
		var v string
		err := s.bounded(func(ctx context.Context) error {
			var e error
			v, e = s.ring.Get(ctx, name)
			return e
		})
		switch {
		case err == nil:
			return v, nil
		case errors.Is(err, ErrNotFound):
		default:
			s.markDown(err)
			if s.policy == PolicyKeyring {
				return "", err
			}
		}
	} else if s.policy == PolicyKeyring {
		return "", s.unavailable()
	}
	if s.file == nil {
		return "", ErrNotFound
	}
	return s.file.Get(name)
}

// Set stores value under name: in the keyring when it answers, in the files when it is not
// available and the policy allows. Backend afterwards says where it went.
func (s *Keystore) Set(name, value string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if value == "" {
		return fmt.Errorf("%s: an empty value is not stored, delete it instead", name)
	}
	if s.policy == PolicyOff {
		return fmt.Errorf("%w (%s=off)", ErrDisabled, tool.Env("SECRETS"))
	}
	if s.ringUsable() {
		err := s.bounded(func(ctx context.Context) error { return s.ring.Set(ctx, name, value) })
		if err == nil {
			if s.file != nil {
				// A stale file copy would otherwise be found the day the keyring is not.
				_ = s.file.Delete(name)
				_ = s.file.index(name, true)
			}
			return nil
		}
		if !errors.Is(err, ErrUnavailable) {
			return fmt.Errorf("%s could not be stored in the %s: %w", name, s.ring.Name(), err)
		}
		s.markDown(err)
		if s.policy == PolicyKeyring {
			return err
		}
	} else if s.policy == PolicyKeyring {
		return s.unavailable()
	}
	if s.file == nil {
		return fmt.Errorf("%w, and there is no file fallback", s.unavailable())
	}
	return s.file.Set(name, value)
}

// Delete removes name from every backend that holds it.
func (s *Keystore) Delete(name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if s.policy == PolicyOff {
		return nil
	}
	if s.ringUsable() {
		err := s.bounded(func(ctx context.Context) error { return s.ring.Delete(ctx, name) })
		if err != nil && !errors.Is(err, ErrNotFound) {
			if !errors.Is(err, ErrUnavailable) {
				return fmt.Errorf("%s could not be removed from the %s: %w", name, s.ring.Name(), err)
			}
			s.markDown(err)
			if s.policy == PolicyKeyring {
				return err
			}
		} else if s.file != nil {
			_ = s.file.index(name, false)
		}
	}
	if s.file != nil {
		return s.file.Delete(name)
	}
	return nil
}

// List names the secrets this store wrote to the keyring (from its index) and those in the
// fallback files. It does not ask the keyring, so it is cheap and never prompts.
func (s *Keystore) List() ([]Entry, error) {
	if s.file == nil {
		return nil, nil
	}
	ringName := BackendSecretService
	if s.ring != nil {
		ringName = s.ring.Name()
	}
	seen := map[string]string{}
	if s.policy != PolicyFile {
		names, err := s.file.indexed()
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			seen[n] = ringName
		}
	}
	if s.policy != PolicyKeyring {
		names, err := s.file.Names()
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			seen[n] = BackendFile
		}
	}
	out := make([]Entry, 0, len(seen))
	for n, b := range seen {
		out = append(out, Entry{Name: n, Backend: b})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ValidName accepts letters, digits, '.', '_' and '-', not starting with '.', at most 128
// characters: a name that is also a safe file name and a safe keyring attribute.
func ValidName(name string) error {
	if name == "" || len(name) > 128 || name[0] == '.' {
		return fmt.Errorf("%w %q: 1 to 128 of A-Z a-z 0-9 . _ -, not starting with '.'", ErrInvalidName, name)
	}
	for _, r := range name {
		ok := r == '_' || r == '-' || r == '.' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if !ok {
			return fmt.Errorf("%w %q: 1 to 128 of A-Z a-z 0-9 . _ -, not starting with '.'", ErrInvalidName, name)
		}
	}
	return nil
}
