// Shared setup for the root contract tests: every test runs the real command table in-process
// through cli.Run, with buffers for the terminal and a scratch home, so nothing reads or
// writes the developer's own settings and nothing reaches the network.
//
// Adapting the template: nothing to change; new commands are picked up from the table.
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/tool"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "tchess-test-")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"NO_COLOR":        "1",
		"COLUMNS":         "100",
	} {
		_ = os.Setenv(k, v)
	}
	// Anything the tool reads from its own prefix is cleared, so a developer's exported
	// settings cannot change what a test sees.
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, tool.Env("")) {
			_ = os.Unsetenv(name)
		}
	}
	// Secrets go to files under the scratch home: a test must never reach the developer's
	// keyring, or wait on one.
	_ = os.Setenv(tool.Env("SECRETS"), "file")
	// The developer's tailscale would say who the player is, and name real machines to scan.
	_ = os.Setenv(tool.Env("TAILSCALE"), filepath.Join(home, "no-tailscale"))
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

type runResult struct {
	code           int
	stdout, stderr string
}

// runTool runs the tool in-process, never on a terminal.
func runTool(t *testing.T, args ...string) runResult {
	t.Helper()
	var out, errb bytes.Buffer
	code := cli.Run(args, app.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb})
	return runResult{code, out.String(), errb.String()}
}
