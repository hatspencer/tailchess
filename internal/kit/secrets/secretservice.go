package secrets

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SecretService is the freedesktop Secret Service (GNOME Keyring, KeePassXC and other providers) used
// through two helper programs, so the kit needs no D-Bus library and builds static:
//
//   - secret-tool (libsecret) reads, stores and clears items. It reads the value to store
//     from stdin, so the value is never in the process table.
//   - busctl (systemd), or gdbus (GLib) where busctl is missing, reads the default
//     collection's Locked property before every call. secret-tool, like every libsecret
//     client, unlocks a locked collection before it reads, and unlocking is the desktop
//     password dialog this store must never raise. Reading a property never prompts.
//
// Items carry the attributes service=<Service> account=<name>, so
// `secret-tool lookup service tchess account API_TOKEN` finds one by hand.
type SecretService struct {
	// Service is the keyring service name: the tool's name.
	Service string
	Run     Runner
	Look    LookPath
	// Getenv reads the environment; os.Getenv when nil.
	Getenv func(string) string
}

const (
	ssDest       = "org.freedesktop.secrets"
	ssDefault    = "/org/freedesktop/secrets/aliases/default"
	ssCollection = "org.freedesktop.Secret.Collection"
)

// Name is BackendSecretService.
func (s *SecretService) Name() string { return BackendSecretService }

func (s *SecretService) getenv(k string) string {
	if s.Getenv != nil {
		return s.Getenv(k)
	}
	return os.Getenv(k)
}

// SessionBus reports whether there is a session bus to ask. Checked before anything dials,
// because with no address a D-Bus client may autolaunch a bus: slow, and a daemon nobody
// asked for.
func (s *SecretService) SessionBus() bool {
	if s.getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	if dir := s.getenv("XDG_RUNTIME_DIR"); dir != "" {
		if st, err := os.Stat(filepath.Join(dir, "bus")); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// Probe answers nil when the session bus is there, secret-tool is installed and the default
// collection exists and is unlocked.
func (s *SecretService) Probe(ctx context.Context) error {
	if !s.SessionBus() {
		return fmt.Errorf("%w: no D-Bus session bus (SSH login, container or headless session)", ErrUnavailable)
	}
	if _, err := s.Look("secret-tool"); err != nil {
		return fmt.Errorf("%w: secret-tool is not installed (package libsecret-tools or libsecret)", ErrUnavailable)
	}
	return s.checkUnlocked(ctx)
}

// checkUnlocked reads the default collection's Locked property. No default collection, a
// locked one, or no way to tell are all ErrUnavailable: each would be a prompt.
func (s *SecretService) checkUnlocked(ctx context.Context) error {
	var r Result
	var err error
	var prog string
	switch {
	case s.has("busctl"):
		prog = "busctl"
		r, err = s.Run(ctx, nil, "busctl", "--user", "--allow-interactive-authorization=no",
			"get-property", ssDest, ssDefault, ssCollection, "Locked")
	case s.has("gdbus"):
		prog = "gdbus"
		r, err = s.Run(ctx, nil, "gdbus", "call", "--session", "--dest", ssDest,
			"--object-path", ssDefault, "--method", "org.freedesktop.DBus.Properties.Get",
			ssCollection, "Locked")
	default:
		return fmt.Errorf("%w: neither busctl nor gdbus is installed to check, without prompting, that it is unlocked", ErrUnavailable)
	}
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return fmt.Errorf("%w: no default Secret Service collection (%v)", ErrUnavailable, helperErr(prog, r))
	}
	out := strings.ToLower(string(r.Stdout))
	switch {
	case strings.Contains(out, "true"):
		return ErrLocked
	case strings.Contains(out, "false"):
		return nil
	}
	return fmt.Errorf("%w: %s gave an unexpected answer for the lock state", ErrUnavailable, prog)
}

func (s *SecretService) has(prog string) bool {
	_, err := s.Look(prog)
	return err == nil
}

func (s *SecretService) attrs(name string) []string {
	return []string{"service", s.Service, "account", name}
}

// Get reads name with secret-tool lookup, after the lock check.
func (s *SecretService) Get(ctx context.Context, name string) (string, error) {
	if err := s.checkUnlocked(ctx); err != nil {
		return "", err
	}
	r, err := s.Run(ctx, nil, "secret-tool", append([]string{"lookup"}, s.attrs(name)...)...)
	if err != nil {
		return "", err
	}
	switch {
	case r.Code == 0 && len(r.Stdout) > 0:
		return string(r.Stdout), nil
	case r.Code == 0, r.Code == 1 && len(strings.TrimSpace(string(r.Stderr))) == 0:
		// secret-tool says "not found" by exiting 1 with nothing on stderr.
		return "", ErrNotFound
	}
	return "", helperErr("secret-tool", r)
}

// Set stores value under name with secret-tool store, the value on stdin.
func (s *SecretService) Set(ctx context.Context, name, value string) error {
	if err := s.checkUnlocked(ctx); err != nil {
		return err
	}
	args := append([]string{"store", "--label=" + s.Service + ": " + name}, s.attrs(name)...)
	r, err := s.Run(ctx, []byte(value), "secret-tool", args...)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return helperErr("secret-tool", r)
	}
	return nil
}

// Delete removes name with secret-tool clear.
func (s *SecretService) Delete(ctx context.Context, name string) error {
	if err := s.checkUnlocked(ctx); err != nil {
		return err
	}
	r, err := s.Run(ctx, nil, "secret-tool", append([]string{"clear"}, s.attrs(name)...)...)
	if err != nil {
		return err
	}
	switch {
	case r.Code == 0:
		return nil
	case r.Code == 1 && len(strings.TrimSpace(string(r.Stderr))) == 0:
		return ErrNotFound
	}
	return helperErr("secret-tool", r)
}
