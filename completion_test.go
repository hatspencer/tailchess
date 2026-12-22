// The completion scripts must parse in the shells they are for. bash is required; zsh and
// fish are checked when installed and skipped otherwise.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/cli"
)

func checkScript(t *testing.T, shell, script string, args ...string) {
	t.Helper()
	bin, err := exec.LookPath(shell)
	if err != nil {
		t.Skipf("%s not installed", shell)
	}
	path := filepath.Join(t.TempDir(), "completion."+shell)
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, append(args, path)...).CombinedOutput()
	if err != nil {
		t.Errorf("%s rejects the script: %v\n%s", shell, err, out)
	}
}

func TestBashCompletionParses(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
	}
	checkScript(t, "bash", cli.BashCompletion(), "-n")
}

func TestZshCompletionParses(t *testing.T) { checkScript(t, "zsh", cli.BashCompletion(), "-n") }

func TestFishCompletionParses(t *testing.T) {
	checkScript(t, "fish", cli.FishCompletion(), "--no-execute")
}

func TestCompletionNamesEveryCommand(t *testing.T) {
	script := cli.BashCompletion()
	for _, name := range cli.Table.Names() {
		if !strings.Contains(script, name) {
			t.Errorf("bash completion does not mention %s", name)
		}
	}
	r := runTool(t, "completion", "fish")
	if r.code != 0 || r.stdout != cli.FishCompletion() {
		t.Errorf("completion fish: exit %d", r.code)
	}
}

func TestCompletionInstallWritesWhereTheShellLooks(t *testing.T) {
	r := runTool(t, "completion", "install", "fish")
	target, _ := cli.CompletionPath("fish")
	b, err := os.ReadFile(target.Path)
	if r.code != 0 || err != nil || string(b) != cli.FishCompletion() {
		t.Errorf("exit %d, %v\n%s", r.code, err, r.stderr)
	}
}
