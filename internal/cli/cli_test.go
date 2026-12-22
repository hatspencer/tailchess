// Dispatcher tests, over fixture commands registered here rather than the real ones, so they
// pin the dispatcher's own behaviour: global flags anywhere, exit codes, "did you mean", the
// --json refusal and the confirmation gate. No network, no real terminal.
package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"tailchess/internal/app"
)

// ran records which fixture ran and with what, so a test can tell "refused" from "ran and
// failed".
var ran struct {
	name string
	args []string
	ctx  *app.Context
}

func record(name string, code int) func(*app.Context, []string) int {
	return func(ctx *app.Context, args []string) int {
		ran.name, ran.args, ran.ctx = name, args, ctx
		return code
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "cli-test-")
	if err != nil {
		panic(err)
	}
	// Settings and state go to a scratch directory, never the developer's own.
	_ = os.Setenv("TCHESS_CONFIG_DIR", dir)
	_ = os.Setenv("TCHESS_STATE_DIR", dir)
	_ = os.Setenv("NO_COLOR", "1")

	Register(Command{Name: "greet", Summary: "Greet", Group: GroupPlay, JSON: true, Run: func(ctx *app.Context, args []string) int {
		ran.name, ran.args, ran.ctx = "greet", args, ctx
		if ctx.JSON() {
			return ctx.EmitJSON(map[string]any{"args": args, "link": "a?b=1&c=<2>"})
		}
		ctx.Out.Plain("hello")
		return 0
	}})
	Register(Command{Name: "plain", Summary: "Prose only", Group: GroupPlay, Run: record("plain", 0)})
	Register(Command{Name: "broken", Summary: "Always fails", Group: GroupPlay, Run: record("broken", 1)})
	Register(Command{Name: "wipe", Summary: "Remove everything", Group: GroupMaintenance, Writes: true, JSON: true, Run: record("wipe", 0)})
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	code           int
	stdout, stderr string
}

func run(t *testing.T, terminal bool, stdin string, args ...string) result {
	t.Helper()
	ran.name, ran.args, ran.ctx = "", nil, nil
	var out, errb bytes.Buffer
	code := Run(args, app.IO{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb, Terminal: terminal})
	return result{code, out.String(), errb.String()}
}

func errorCode(t *testing.T, stdout string) string {
	t.Helper()
	var doc struct {
		SchemaVersion int    `json:"schemaVersion"`
		Command       string `json:"command"`
		Error         struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if doc.SchemaVersion != app.SchemaVersion {
		t.Errorf("schemaVersion = %d", doc.SchemaVersion)
	}
	return doc.Error.Code
}

func TestGlobalFlagsAreAcceptedAnywhere(t *testing.T) {
	for _, args := range [][]string{
		{"--json", "greet", "x"},
		{"greet", "--json", "x"},
		{"greet", "x", "--json"},
		{"-q", "greet", "--json", "x", "-y"},
	} {
		r := run(t, false, "", args...)
		if r.code != 0 || ran.name != "greet" {
			t.Fatalf("%v: code %d, ran %q; stderr %s", args, r.code, ran.name, r.stderr)
		}
		if strings.Join(ran.args, " ") != "x" {
			t.Errorf("%v: the command saw %q; globals must not reach it", args, ran.args)
		}
		if !ran.ctx.JSON() {
			t.Errorf("%v: --json not in force", args)
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(r.stdout), &v); err != nil {
			t.Errorf("%v: stdout is not JSON: %v", args, err)
		}
	}
	run(t, false, "", "greet", "--quiet", "--yes")
	if !ran.ctx.Flags.Quiet || !ran.ctx.Flags.Yes {
		t.Errorf("trailing --quiet --yes not applied: %+v", ran.ctx.Flags)
	}
}

func TestWordsAfterDoubleDashAreTheCommands(t *testing.T) {
	run(t, false, "", "greet", "--", "--json")
	if ran.ctx.JSON() || strings.Join(ran.args, " ") != "-- --json" {
		t.Errorf("after --, --json must reach the command: json=%v args=%q", ran.ctx.JSON(), ran.args)
	}
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		args []string
		want int
	}{
		{[]string{"greet"}, 0},
		{[]string{"broken"}, 1},
		{[]string{"nosuch"}, 2},
		{[]string{"--bogus", "greet"}, 2},
		{[]string{"--theme"}, 2},
		{[]string{}, 0},
		{[]string{"--help"}, 0},
		{[]string{"--help", "nosuch"}, 2},
		{[]string{"greet", "--help"}, 0},
	}
	for _, c := range cases {
		if r := run(t, false, "", c.args...); r.code != c.want {
			t.Errorf("%v: exit %d, want %d\nstderr: %s", c.args, r.code, c.want, r.stderr)
		}
	}
}

func TestHelpFlagNeverReachesTheCommand(t *testing.T) {
	r := run(t, false, "", "greet", "-h")
	if ran.name != "" || !strings.Contains(r.stdout, "tchess greet") {
		t.Errorf("-h ran %q; stdout:\n%s", ran.name, r.stdout)
	}
}

func TestDidYouMean(t *testing.T) {
	r := run(t, false, "", "gret")
	if r.code != 2 || !strings.Contains(r.stderr, "did you mean: tchess greet?") {
		t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
	}
	r = run(t, false, "", "qqqqqqqq")
	if strings.Contains(r.stderr, "did you mean") {
		t.Errorf("nothing is close, yet: %s", r.stderr)
	}
	r = run(t, false, "", "--json", "gret")
	if errorCode(t, r.stdout) != app.CodeUnknownCommand {
		t.Errorf("unknown command under --json: %s", r.stdout)
	}
}

func TestNearest(t *testing.T) {
	for typed, want := range map[string]string{
		"gree":    "greet", // prefix
		"greeet":  "greet", // one edit
		"wpie":    "wipe",  // transposition, two edits
		"zzzzzz":  "",
		"":        "",
		"plian":   "plain",
		"brokenx": "broken",
	} {
		if got := nearest(typed); got != want {
			t.Errorf("nearest(%q) = %q, want %q", typed, got, want)
		}
	}
}

func TestJSONOnACommandWithoutJSONIsRefused(t *testing.T) {
	r := run(t, false, "", "plain", "--json")
	if r.code != 2 || ran.name != "" {
		t.Fatalf("exit %d, ran %q", r.code, ran.name)
	}
	if got := errorCode(t, r.stdout); got != app.CodeNoJSON {
		t.Errorf("error code %q, want %q", got, app.CodeNoJSON)
	}
}

func TestJSONIsDeterministicAndNotHTMLEscaped(t *testing.T) {
	a := run(t, false, "", "--json", "greet", "1", "2")
	b := run(t, false, "", "--json", "greet", "1", "2")
	if a.stdout != b.stdout {
		t.Errorf("two runs differ:\n%s\n%s", a.stdout, b.stdout)
	}
	if !strings.Contains(a.stdout, "a?b=1&c=<2>") {
		t.Errorf("HTML-escaped: %s", a.stdout)
	}
	if !strings.HasPrefix(a.stdout, "{\n  \"schemaVersion\": 1,\n  \"command\": \"greet\",") {
		t.Errorf("envelope not first:\n%s", a.stdout)
	}
}

func TestConfirmationGate(t *testing.T) {
	// Off a terminal: refused, never run, exit 2.
	if r := run(t, false, "y\n", "wipe"); r.code != 2 || ran.name != "" || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("no terminal: exit %d ran %q\n%s", r.code, ran.name, r.stderr)
	}
	// --yes anywhere passes.
	if r := run(t, false, "", "wipe", "--yes"); r.code != 0 || ran.name != "wipe" {
		t.Errorf("--yes: exit %d ran %q", r.code, ran.name)
	}
	// On a terminal it asks; yes runs, no does not.
	if r := run(t, true, "y\n", "wipe"); r.code != 0 || ran.name != "wipe" {
		t.Errorf("answered yes: exit %d ran %q\n%s", r.code, ran.name, r.stderr)
	}
	if r := run(t, true, "n\n", "wipe"); r.code != 1 || ran.name != "" {
		t.Errorf("answered no: exit %d ran %q", r.code, ran.name)
	}
	// Under --json it never asks, even on a terminal, and the refusal is a document.
	r := run(t, true, "y\n", "--json", "wipe")
	if r.code != 2 || ran.name != "" {
		t.Errorf("--json: exit %d ran %q", r.code, ran.name)
	}
	if got := errorCode(t, r.stdout); got != app.CodeConfirm {
		t.Errorf("--json refusal code %q", got)
	}
}

func TestBareInvocation(t *testing.T) {
	ClaimBare("greet")
	defer ClaimBare(app.Layout.Bare)
	if r := run(t, false, ""); ran.name != "" || !strings.Contains(r.stdout, "Usage:") {
		t.Errorf("off a terminal a bare run prints usage; ran %q", ran.name)
	}
	if run(t, true, ""); ran.name != "greet" {
		t.Errorf("on a terminal a bare run takes the claimed command; ran %q", ran.name)
	}
	if r := run(t, true, "", "--json"); r.code != 2 || ran.name != "" {
		t.Errorf("bare --json: exit %d ran %q", r.code, ran.name)
	}
}

func TestUsageListsGroupsAndGlobals(t *testing.T) {
	r := run(t, false, "", "--help")
	for _, want := range []string{"Playing", "greet", "Global flags", "--json", "-y, --yes"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("usage lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "\x1b[") {
		t.Error("usage has escapes off a terminal")
	}
}
