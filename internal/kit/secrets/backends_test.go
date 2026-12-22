package secrets

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// call is one helper run a fake Runner saw.
type call struct {
	name  string
	args  []string
	stdin string
}

// fakeRunner answers each program with a scripted Result and records the calls.
type fakeRunner struct {
	calls   []call
	answers map[string]Result // by program name, or "secret-tool lookup" for a subcommand
}

func (f *fakeRunner) run(_ context.Context, stdin []byte, name string, args ...string) (Result, error) {
	f.calls = append(f.calls, call{name, args, string(stdin)})
	key := name
	if len(args) > 0 {
		if r, ok := f.answers[name+" "+args[0]]; ok {
			return r, nil
		}
	}
	return f.answers[key], nil
}

func (f *fakeRunner) ran(name string) bool {
	for _, c := range f.calls {
		if c.name == name {
			return true
		}
	}
	return false
}

func look(have ...string) LookPath {
	return func(name string) (string, error) {
		for _, h := range have {
			if h == name {
				return "/usr/bin/" + name, nil
			}
		}
		return "", errors.New("not found")
	}
}

func busEnv(k string) string {
	if k == "DBUS_SESSION_BUS_ADDRESS" {
		return "unix:path=/fake/bus"
	}
	return ""
}

func newSS(fr *fakeRunner, have ...string) *SecretService {
	return &SecretService{Service: "tchess", Run: fr.run, Look: look(have...), Getenv: busEnv}
}

func TestSecretServiceNeedsASessionBus(t *testing.T) {
	fr := &fakeRunner{}
	ss := newSS(fr, "secret-tool", "busctl")
	ss.Getenv = func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return t.TempDir()
		}
		return ""
	}
	if err := ss.Probe(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("probe without a bus: %v", err)
	}
	if len(fr.calls) != 0 {
		t.Error("a helper ran with no session bus")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bus"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ss.Getenv = func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return dir
		}
		return ""
	}
	if !ss.SessionBus() {
		t.Error("$XDG_RUNTIME_DIR/bus not recognised")
	}
}

func TestSecretServiceNeedsSecretTool(t *testing.T) {
	ss := newSS(&fakeRunner{}, "busctl")
	err := ss.Probe(context.Background())
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "secret-tool") {
		t.Errorf("probe without secret-tool: %v", err)
	}
}

func TestSecretServiceLockedNeverRunsSecretTool(t *testing.T) {
	fr := &fakeRunner{answers: map[string]Result{"busctl": {Stdout: []byte("b true\n")}}}
	ss := newSS(fr, "secret-tool", "busctl")
	if err := ss.Probe(context.Background()); !errors.Is(err, ErrLocked) {
		t.Errorf("probe: %v", err)
	}
	if _, err := ss.Get(context.Background(), "API_TOKEN"); !errors.Is(err, ErrLocked) {
		t.Errorf("get: %v", err)
	}
	if err := ss.Set(context.Background(), "API_TOKEN", "fake"); !errors.Is(err, ErrLocked) {
		t.Errorf("set: %v", err)
	}
	if fr.ran("secret-tool") {
		t.Error("secret-tool ran against a locked collection, which is an unlock prompt")
	}
	for _, c := range fr.calls {
		if !strings.Contains(strings.Join(c.args, " "), "--allow-interactive-authorization=no") {
			t.Errorf("busctl may prompt: %v", c.args)
		}
	}
}

func TestSecretServiceWithoutADefaultCollection(t *testing.T) {
	fr := &fakeRunner{answers: map[string]Result{"busctl": {Code: 1, Stderr: []byte("Unknown object '/org/freedesktop/secrets/aliases/default'.\n")}}}
	ss := newSS(fr, "secret-tool", "busctl")
	if err := ss.Probe(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("probe: %v", err)
	}
}

func TestSecretServiceNoWayToCheckTheLock(t *testing.T) {
	fr := &fakeRunner{}
	ss := newSS(fr, "secret-tool")
	if err := ss.Probe(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("probe with neither busctl nor gdbus: %v", err)
	}
	if fr.ran("secret-tool") {
		t.Error("secret-tool ran without a lock check")
	}
}

func TestSecretServiceUnlocked(t *testing.T) {
	fr := &fakeRunner{answers: map[string]Result{
		"gdbus":              {Stdout: []byte("(<false>,)\n")},
		"secret-tool lookup": {Stdout: []byte("fake-token-value")},
	}}
	ss := newSS(fr, "secret-tool", "gdbus")
	ctx := context.Background()
	if err := ss.Probe(ctx); err != nil {
		t.Fatalf("probe: %v", err)
	}
	v, err := ss.Get(ctx, "API_TOKEN")
	if err != nil || v != "fake-token-value" {
		t.Fatalf("get %q: %v", v, err)
	}
	if err := ss.Set(ctx, "API_TOKEN", "fake-new-value"); err != nil {
		t.Fatal(err)
	}
	last := fr.calls[len(fr.calls)-1]
	if last.stdin != "fake-new-value" {
		t.Errorf("value not on stdin: %q", last.stdin)
	}
	if strings.Contains(strings.Join(last.args, " "), "fake-new-value") {
		t.Error("the value is on the command line")
	}
	if got := strings.Join(last.args, " "); !strings.Contains(got, "service tchess account API_TOKEN") {
		t.Errorf("attributes: %s", got)
	}
}

func TestSecretServiceNotFound(t *testing.T) {
	fr := &fakeRunner{answers: map[string]Result{
		"busctl":             {Stdout: []byte("b false\n")},
		"secret-tool lookup": {Code: 1},
		"secret-tool clear":  {Code: 1},
		"secret-tool store":  {Code: 1, Stderr: []byte("secret-tool: Cannot create an item in a locked collection\n")},
	}}
	ss := newSS(fr, "secret-tool", "busctl")
	ctx := context.Background()
	if _, err := ss.Get(ctx, "API_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if err := ss.Delete(ctx, "API_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
	if err := ss.Set(ctx, "API_TOKEN", "fake"); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "locked collection") {
		t.Errorf("set: %v", err)
	}
}

func newKC(fr *fakeRunner) *Keychain {
	return &Keychain{Service: "tchess", Run: fr.run, Look: look(securityBin)}
}

func TestKeychainRoundTrip(t *testing.T) {
	fr := &fakeRunner{answers: map[string]Result{securityBin: {}}}
	kc := newKC(fr)
	ctx := context.Background()
	value := "fake 'quoted'\nmulti-line value"
	if err := kc.Set(ctx, "API_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	c := fr.calls[len(fr.calls)-1]
	if strings.Join(c.args, " ") != "-i" {
		t.Errorf("set did not use interactive mode: %v", c.args)
	}
	if strings.Contains(c.stdin, "fake") || strings.Contains(strings.Join(c.args, " "), "fake") {
		t.Error("the value is in the clear in the command")
	}
	i := strings.Index(c.stdin, keychainEncoded)
	if i < 0 {
		t.Fatalf("no encoded value in %q", c.stdin)
	}
	stored := strings.TrimSuffix(strings.TrimSpace(c.stdin[i:]), "'")

	fr.answers[securityBin+" find-generic-password"] = Result{Stdout: []byte(stored + "\n")}
	got, err := kc.Get(ctx, "API_TOKEN")
	if err != nil || got != value {
		t.Errorf("read back %q: %v", got, err)
	}

	// A value something else stored is read as is.
	fr.answers[securityBin+" find-generic-password"] = Result{Stdout: []byte("fake-plain\n")}
	if got, _ := kc.Get(ctx, "API_TOKEN"); got != "fake-plain" {
		t.Errorf("plain value read as %q", got)
	}
}

func TestKeychainErrors(t *testing.T) {
	fr := &fakeRunner{answers: map[string]Result{
		securityBin + " find-generic-password":   {Code: errSecItemNotFound},
		securityBin + " delete-generic-password": {Code: errSecItemNotFound},
		securityBin + " -i":                      {Stderr: []byte("User interaction is not allowed.\n")},
	}}
	kc := newKC(fr)
	ctx := context.Background()
	if _, err := kc.Get(ctx, "API_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if err := kc.Delete(ctx, "API_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
	if err := kc.Set(ctx, "API_TOKEN", "fake"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("set over a locked keychain: %v", err)
	}
	fr.answers[securityBin+" find-generic-password"] = Result{Code: 36, Stderr: []byte("security: SecKeychainSearchCopyNext: User interaction is not allowed.\n")}
	if _, err := kc.Get(ctx, "API_TOKEN"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("get from a locked keychain: %v", err)
	}
	kc.Look = look()
	if err := kc.Probe(ctx); !errors.Is(err, ErrUnavailable) {
		t.Errorf("probe without security: %v", err)
	}
}

func TestExecRunnerKillsAHungHelper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sleep(1)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := ExecRunner(ctx, nil, "sleep", "10")
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("got %v, want ErrTimeout", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("a hung helper held the caller for %s", time.Since(start))
	}
}

func TestExecRunnerReportsExitAndStdin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	r, err := ExecRunner(context.Background(), []byte("fake-in"), "sh", "-c", "cat; echo oops >&2; exit 3")
	if err != nil {
		t.Fatal(err)
	}
	if r.Code != 3 || string(r.Stdout) != "fake-in" || !bytes.Contains(r.Stderr, []byte("oops")) {
		t.Errorf("result %+v", r)
	}
	if _, err := ExecRunner(context.Background(), nil, "/nonexistent/helper"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("missing helper: %v", err)
	}
}
