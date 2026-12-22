package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tailchess/internal/kit/tool"
)

// Every value here is an obvious fake. No test reads or writes a real keychain or Secret
// Service: the keyring is always fakeRing or a backend over a fake Runner.

// fakeRing is an in-memory Keyring. down makes every call answer ErrUnavailable, refuse makes
// writes fail with an error that is not "unavailable", slow makes every call hang, as a
// keyring waiting on an unlock dialog would.
type fakeRing struct {
	mu     sync.Mutex
	vals   map[string]string
	down   bool
	refuse bool
	slow   time.Duration
	calls  atomic.Int32
}

func newFake() *fakeRing { return &fakeRing{vals: map[string]string{}} }

func (f *fakeRing) Name() string { return BackendSecretService }

func (f *fakeRing) wait(ctx context.Context) {
	f.calls.Add(1)
	if f.slow > 0 {
		select {
		case <-time.After(f.slow):
		case <-ctx.Done():
		}
	}
}

func (f *fakeRing) Probe(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return ErrLocked
	}
	return nil
}

func (f *fakeRing) Get(ctx context.Context, key string) (string, error) {
	f.wait(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return "", ErrUnavailable
	}
	v, ok := f.vals[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (f *fakeRing) Set(ctx context.Context, key, value string) error {
	f.wait(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return ErrUnavailable
	}
	if f.refuse {
		return errors.New("value rejected")
	}
	f.vals[key] = value
	return nil
}

func (f *fakeRing) Delete(ctx context.Context, key string) error {
	f.wait(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return ErrUnavailable
	}
	if _, ok := f.vals[key]; !ok {
		return ErrNotFound
	}
	delete(f.vals, key)
	return nil
}

func unixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are Unix-only")
	}
}

func TestFilePermissions(t *testing.T) {
	unixOnly(t)
	dir := filepath.Join(t.TempDir(), "secrets")
	st := New(Config{Policy: PolicyFile, Dir: dir})
	if st.Backend() != BackendFile {
		t.Fatalf("backend %s, want file", st.Backend())
	}
	if err := st.Set("API_TOKEN", "fake-token-value"); err != nil {
		t.Fatal(err)
	}
	if di, _ := os.Stat(dir); di.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %o, want 700", di.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Join(dir, "API_TOKEN")); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %o, want 600", fi.Mode().Perm())
	}
	if v, err := st.Get("API_TOKEN"); err != nil || v != "fake-token-value" {
		t.Errorf("read back %q: %v", v, err)
	}
	if err := st.Delete("API_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get("API_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
	if err := st.Delete("API_TOKEN"); err != nil {
		t.Errorf("deleting an absent secret: %v", err)
	}
}

func TestFileTightensAWideDirectory(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := New(Config{Policy: PolicyFile, Dir: dir})
	if s := st.Status(); s.DirProblem == "" || s.OK() {
		t.Errorf("a 0755 directory was not reported: %+v", s)
	}
	if err := st.Set("API_TOKEN", "fake"); err != nil {
		t.Fatal(err)
	}
	if di, _ := os.Stat(dir); di.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %o after a write, want 700", di.Mode().Perm())
	}
	if s := st.Status(); s.DirProblem != "" || !s.OK() {
		t.Errorf("after tightening: %+v", s)
	}
}

func TestFileRefusesLoosePermissionsAndLinks(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	st := New(Config{Policy: PolicyFile, Dir: dir})
	if err := st.Set("API_TOKEN", "fake-token-value"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "API_TOKEN")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := st.Get("API_TOKEN")
	if !errors.Is(err, ErrInsecure) {
		t.Fatalf("a 0644 secret was read: %v", err)
	}
	if strings.Contains(err.Error(), "fake-token-value") {
		t.Error("the error carries the value")
	}
	if !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("the error does not say how to fix it: %v", err)
	}

	other := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(other, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "LINKED")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get("LINKED"); !errors.Is(err, ErrInsecure) {
		t.Errorf("a symlinked secret was followed: %v", err)
	}
}

func TestInvalidNames(t *testing.T) {
	st := New(Config{Policy: PolicyFile, Dir: t.TempDir()})
	for _, n := range []string{"", "../x", "a/b", ".index", ".lock", "has space", strings.Repeat("a", 129)} {
		if err := st.Set(n, "fake"); !errors.Is(err, ErrInvalidName) {
			t.Errorf("%q accepted as a name: %v", n, err)
		}
	}
	for _, n := range []string{"API_TOKEN", "api-token", "service.token", "A"} {
		if err := ValidName(n); err != nil {
			t.Errorf("%q refused: %v", n, err)
		}
	}
}

func TestKeyringFirstThenFileFallback(t *testing.T) {
	ring := newFake()
	dir := t.TempDir()
	st := New(Config{Keyring: ring, Dir: dir})
	if st.Backend() != BackendSecretService {
		t.Fatalf("backend %s, want the keyring", st.Backend())
	}
	if err := st.Set("API_USER", "fake-user"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "API_USER")); err == nil {
		t.Error("a keyring write also left a file")
	}

	ring.mu.Lock()
	ring.down = true
	ring.mu.Unlock()
	if err := st.Set("API_PASS", "fake-pass"); err != nil {
		t.Fatalf("with the keyring down: %v", err)
	}
	if st.Backend() != BackendFile {
		t.Errorf("Backend() %s once the keyring failed, want file", st.Backend())
	}
	if v, err := st.Get("API_PASS"); err != nil || v != "fake-pass" {
		t.Errorf("fallback read %q: %v", v, err)
	}

	ents, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprint([]Entry{{"API_PASS", BackendFile}, {"API_USER", BackendSecretService}})
	if fmt.Sprint(ents) != want {
		t.Errorf("List %v, want %v", ents, want)
	}
}

func TestKeyringWriteRemovesAStaleFile(t *testing.T) {
	dir := t.TempDir()
	if err := (&FileStore{Dir: dir}).Set("API_TOKEN", "fake-old"); err != nil {
		t.Fatal(err)
	}
	ring := newFake()
	st := New(Config{Keyring: ring, Dir: dir})
	if err := st.Set("API_TOKEN", "fake-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "API_TOKEN")); !os.IsNotExist(err) {
		t.Error("the stale file copy survived a keyring write")
	}
	if err := st.Delete("API_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if ents, _ := st.List(); len(ents) != 0 {
		t.Errorf("listed after delete: %v", ents)
	}
}

func TestARefusingKeyringIsNotPaperedOver(t *testing.T) {
	ring := newFake()
	ring.refuse = true
	dir := t.TempDir()
	st := New(Config{Keyring: ring, Dir: dir})
	err := st.Set("API_TOKEN", "fake-token-value")
	if err == nil {
		t.Fatal("a refused keyring write succeeded")
	}
	if strings.Contains(err.Error(), "fake-token-value") {
		t.Error("the error carries the value")
	}
	if _, err := os.Stat(filepath.Join(dir, "API_TOKEN")); err == nil {
		t.Error("a refused keyring write fell back to a file")
	}
}

func TestASlowKeyringCostsOneTimeout(t *testing.T) {
	ring := newFake()
	ring.vals["API_TOKEN"] = "fake-from-ring"
	ring.slow = 5 * time.Second
	dir := t.TempDir()
	if err := (&FileStore{Dir: dir}).Set("API_TOKEN", "fake-from-file"); err != nil {
		t.Fatal(err)
	}
	st := New(Config{Keyring: ring, Dir: dir, Timeout: 50 * time.Millisecond})
	start := time.Now()
	for i := 0; i < 5; i++ {
		v, err := st.Get("API_TOKEN")
		if err != nil || v != "fake-from-file" {
			t.Fatalf("read %q: %v", v, err)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("five reads took %s on a hung keyring", d)
	}
	if n := ring.calls.Load(); n != 1 {
		t.Errorf("the hung keyring was asked %d times, want once", n)
	}
	s := st.Status()
	if s.Backend != BackendFile || s.KeyringOK || !strings.Contains(s.Reason, "did not answer") {
		t.Errorf("status after a timeout: %+v", s)
	}
}

func TestBoundedReturnsEvenIfTheKeyringIgnoresTheDeadline(t *testing.T) {
	st := New(Config{Timeout: 30 * time.Millisecond})
	release := make(chan struct{})
	defer close(release)
	start := time.Now()
	err := st.bounded(func(context.Context) error { <-release; return nil })
	if !errors.Is(err, ErrTimeout) || !errors.Is(err, ErrUnavailable) {
		t.Errorf("got %v, want a timeout that is also unavailable", err)
	}
	if time.Since(start) > time.Second {
		t.Error("bounded waited for a call that ignored its context")
	}
}

func TestPolicyKeyringNeverWritesAFile(t *testing.T) {
	ring := newFake()
	ring.down = true
	dir := t.TempDir()
	st := New(Config{Policy: PolicyKeyring, Keyring: ring, Dir: dir})
	if err := st.Set("API_TOKEN", "fake"); !errors.Is(err, ErrLocked) {
		t.Errorf("got %v, want ErrLocked", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "API_TOKEN")); err == nil {
		t.Error("keyring-only policy wrote a file")
	}
	if _, err := st.Get("API_TOKEN"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("get: %v", err)
	}
	s := st.Status()
	if s.Backend != BackendNone || s.OK() || s.Hint == "" {
		t.Errorf("status: %+v", s)
	}
}

func TestPolicyFileNeverTouchesTheKeyring(t *testing.T) {
	ring := newFake()
	st := New(Config{Policy: PolicyFile, Keyring: ring, Dir: t.TempDir()})
	if err := st.Set("API_TOKEN", "fake"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get("API_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if ring.calls.Load() != 0 || len(ring.vals) != 0 {
		t.Error("file policy used the keyring")
	}
}

func TestPolicyOff(t *testing.T) {
	st := New(Config{Policy: PolicyOff, Keyring: newFake(), Dir: t.TempDir()})
	if err := st.Set("API_TOKEN", "fake"); !errors.Is(err, ErrDisabled) {
		t.Errorf("set: %v", err)
	}
	if _, err := st.Get("API_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if st.Backend() != BackendNone || !st.Status().OK() {
		t.Errorf("backend %s, status %+v", st.Backend(), st.Status())
	}
}

func TestEmptyValueRefused(t *testing.T) {
	st := New(Config{Policy: PolicyFile, Dir: t.TempDir()})
	if err := st.Set("API_TOKEN", ""); err == nil {
		t.Error("an empty value was stored")
	}
}

func TestConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	ring := newFake()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Separate Keystores, as separate processes would have: only the directory
			// lock keeps them from losing each other's index updates.
			files := New(Config{Policy: PolicyFile, Dir: dir})
			ringed := New(Config{Keyring: ring, Dir: dir})
			for j := 0; j < 5; j++ {
				if err := files.Set(fmt.Sprintf("FILE_%02d", i), fmt.Sprintf("fake-%d-%d", i, j)); err != nil {
					t.Error(err)
				}
				if err := ringed.Set(fmt.Sprintf("RING_%02d", i), "fake"); err != nil {
					t.Error(err)
				}
				if err := files.Set("SHARED", strings.Repeat(fmt.Sprint(i%10), 64)); err != nil {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()
	ents, err := New(Config{Keyring: ring, Dir: dir}).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 33 {
		t.Errorf("listed %d entries, want 33: %v", len(ents), ents)
	}
	v, err := (&FileStore{Dir: dir}).Get("SHARED")
	if err != nil || len(v) != 64 || strings.Count(v, v[:1]) != 64 {
		t.Errorf("SHARED is torn: %q %v", v, err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".*.*"))
	if len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestOpenHonoursEnvironment(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s")
	t.Setenv(tool.Env("SECRETS"), "file")
	t.Setenv(tool.Env("SECRETS_DIR"), dir)
	t.Setenv(tool.Env("SECRETS_TIMEOUT"), "250ms")
	st := Open()
	if st.Backend() != BackendFile || st.Dir() != dir || st.timeout != 250*time.Millisecond {
		t.Errorf("backend %s dir %s timeout %s", st.Backend(), st.Dir(), st.timeout)
	}
	if !strings.Contains(st.Status().Summary(), dir) {
		t.Errorf("summary %q does not name the directory", st.Status().Summary())
	}

	t.Setenv(tool.Env("SECRETS"), "bogus")
	if p, err := PolicyFromEnv(); p != PolicyAuto || err == nil {
		t.Errorf("bogus policy: %s %v", p, err)
	}
}

func TestDefaultDirFollowsTheConfigDir(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv(tool.Env("SECRETS_DIR"), "")
	t.Setenv(tool.Env("CONFIG_DIR"), cfg)
	if got := DefaultDir(); got != filepath.Join(cfg, "secrets") {
		t.Errorf("DefaultDir %s", got)
	}
}
