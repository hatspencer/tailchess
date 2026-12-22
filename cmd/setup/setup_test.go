// The wizard driven by a scripted reader: answers are saved once at the end, Enter keeps the
// defaults, an invalid answer is asked again, and without a terminal it refuses.
package setupcmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/app"
	"tailchess/internal/config"
)

func wizard(t *testing.T, terminal bool, input string) (int, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	var out, errb bytes.Buffer
	ctx := app.New(context.Background(), app.IO{Stdin: strings.NewReader(input), Stdout: &out, Stderr: &errb, Terminal: terminal},
		app.Flags{}, config.Load(path, nil))
	code := run(ctx, nil)
	b, _ := os.ReadFile(path)
	return code, string(b), out.String() + errb.String()
}

func TestSetupSavesOnceAtTheEnd(t *testing.T) {
	// name, mode (invalid, then valid), time, theme, animations, save.
	input := "Ada\nhyper\nblitz\n3+2\n\nn\ny\n"
	saved := []string{"name=Ada", "mode=blitz", "time=3+2", "animations=off"}
	code, file, out := wizard(t, true, input)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, want := range saved {
		if !strings.Contains(file, want) {
			t.Errorf("file lacks %q:\n%s", want, file)
		}
	}
	if !strings.Contains(out, "doctor") {
		t.Errorf("setup does not point at doctor:\n%s", out)
	}
}

// Enter throughout is a valid run, and an empty name stays unset, so the name still follows
// the Tailscale or system user.
func TestSetupEnterThroughoutKeepsTheDefaults(t *testing.T) {
	code, file, out := wizard(t, true, strings.Repeat("\n", len(steps)+1))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if strings.Contains(file, "name=") || !strings.Contains(file, "mode=rapid") || !strings.Contains(file, "time=10+5") {
		t.Errorf("file:\n%s", file)
	}
}

func TestSetupDeclinedOrCutShortWritesNothing(t *testing.T) {
	if _, file, _ := wizard(t, true, "Ada\n"+strings.Repeat("\n", len(steps)-1)+"n\n"); file != "" {
		t.Errorf("declined save wrote:\n%s", file)
	}
	if _, file, _ := wizard(t, true, "Ada\n"); file != "" {
		t.Errorf("input ended halfway, yet wrote:\n%s", file)
	}
}

func TestSetupRefusesWithoutATerminal(t *testing.T) {
	code, file, out := wizard(t, false, "Ada\n")
	if code != app.ExitUsage || file != "" || !strings.Contains(out, "config set") {
		t.Errorf("exit %d, file %q\n%s", code, file, out)
	}
}
