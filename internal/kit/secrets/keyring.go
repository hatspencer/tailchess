package secrets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Keyring is a native secret store. An interface so a test drives a fake and never the real
// keychain or Secret Service. Every method must return without prompting: a keyring that
// would have to ask the user answers ErrUnavailable (or ErrLocked) instead. ctx carries the
// store's deadline.
type Keyring interface {
	// Name is the backend, BackendKeychain or BackendSecretService.
	Name() string
	// Probe answers nil when the keyring can be used now without a prompt.
	Probe(ctx context.Context) error
	// Get reads a value: ErrNotFound when absent, ErrUnavailable when the keyring cannot
	// answer without prompting.
	Get(ctx context.Context, name string) (string, error)
	Set(ctx context.Context, name, value string) error
	Delete(ctx context.Context, name string) error
}

// Result is what a helper program did.
type Result struct {
	Stdout, Stderr []byte
	// Code is the exit status; meaningful when Run returned no error.
	Code int
}

// Runner runs a helper program with stdin, under ctx. The error is for a program that could
// not be run or was killed; a non-zero exit is Result.Code. Tests replace it.
type Runner func(ctx context.Context, stdin []byte, name string, args ...string) (Result, error)

// LookPath finds a helper program. Tests replace it.
type LookPath func(name string) (string, error)

// ExecRunner runs the program for real. It is killed when ctx ends, and its output pipes are
// abandoned shortly after, so a helper that forked a child holding them cannot outlive ctx.
func ExecRunner(ctx context.Context, stdin []byte, name string, args ...string) (Result, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.WaitDelay = 200 * time.Millisecond
	err := cmd.Run()
	res := Result{Stdout: out.Bytes(), Stderr: errb.Bytes()}
	if ctx.Err() != nil {
		return res, ErrTimeout
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		res.Code = exit.ExitCode()
		return res, nil
	}
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return res, nil
}

// helperErr is a failed helper as an unavailable keyring, with the helper's first stderr
// line. Helpers do not echo the value they were given, so stderr carries no secret.
func helperErr(prog string, r Result) error {
	msg := strings.TrimSpace(string(r.Stderr))
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if msg == "" {
		msg = fmt.Sprintf("exit status %d", r.Code)
	}
	return fmt.Errorf("%w: %s: %s", ErrUnavailable, prog, msg)
}
