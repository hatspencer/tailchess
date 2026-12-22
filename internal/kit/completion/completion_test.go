package completion_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"tailchess/internal/kit/completion"
	"tailchess/internal/kit/registry"
)

type ctx struct{}

func noop(*ctx, []string) int { return 0 }

// fixture is a typical table: commands with structured Pos and Flags, one with a Complete
// function, one taking a path, one with subcommands, one whose argument repeats, an alias and
// a hidden command.
func fixture() completion.Spec[*ctx] {
	t := registry.New[*ctx]()
	t.Register(registry.Command[*ctx]{Name: "widgets", Summary: "List or show widgets", Run: noop,
		Pos:         []registry.Arg{{Name: "widget", Values: registry.Static("alpha", "beta"), Optional: true}},
		Flags:       []registry.Flag{{Long: "all", Help: "Include retired widgets"}, {Long: "limit", Short: "n", Arg: "n", Help: "At most n"}},
		Subcommands: map[string]string{"remove": "widgets-remove"}})
	t.Register(registry.Command[*ctx]{Name: "widgets-remove", Summary: "Remove widgets", Hidden: true, Run: noop,
		Pos: []registry.Arg{{Name: "widget", Values: registry.Static("alpha", "beta"), Repeats: true}}})
	t.Register(registry.Command[*ctx]{Name: "config", Summary: "Show or edit the configuration", Run: noop,
		Pos: []registry.Arg{
			{Name: "verb", Values: registry.Static("show", "get", "set"), Optional: true},
			{Name: "key", Values: registry.Static("theme", "greeting"), Optional: true},
		}})
	t.Register(registry.Command[*ctx]{Name: "legacy", Summary: "Completes from a function", Run: noop,
		Complete: func([]string) []string { return []string{"one", "two", "--loud"} }})
	t.Register(registry.Command[*ctx]{Name: "import", Summary: "Import widgets from a directory", Run: noop,
		Pos: []registry.Arg{{Name: "dir", Directory: true}}})
	t.Register(registry.Command[*ctx]{Name: "setup", Summary: "The user's first run", Run: noop,
		Flags: []registry.Flag{{Long: "reset-all", Help: "Start over from nothing", NoComplete: true}, {Long: "quick", Help: "Fewer questions"}}})
	t.Register(registry.Command[*ctx]{Name: "demo", Summary: "Fixture views", Hidden: true, Run: noop})
	t.SetAliases(map[string]string{"settings": "config"})
	return completion.Spec[*ctx]{
		Name:  "tchess",
		Table: t,
		Globals: []completion.Global{
			{Long: "profile", Short: "p", Help: "Configuration profile", Values: registry.Static("home", "work", "demo")},
			{Long: "workspace", Short: "w", Help: "Workspace", Directory: true},
			{Long: "json", Help: "Machine-readable output"},
		},
	}
}

// complete sources the bash script and completes line, where the last word (possibly empty)
// is the one under the cursor. It returns the sorted candidates.
func complete(t *testing.T, script, line string) []string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	path := filepath.Join(t.TempDir(), "completion.bash")
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(line)
	if strings.HasSuffix(line, " ") {
		words = append(words, "")
	}
	var quoted []string
	for _, w := range words {
		quoted = append(quoted, "'"+w+"'")
	}
	prog := "source " + path + "\n" +
		"COMP_WORDS=(" + strings.Join(quoted, " ") + ")\n" +
		"COMP_CWORD=" + itoa(len(words)-1) + "\n" +
		"_tchess_completions\n" +
		`printf '%s\n' "${COMPREPLY[@]}"`
	out, err := exec.Command(bash, "-c", prog).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	var got []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			got = append(got, l)
		}
	}
	sort.Strings(got)
	return got
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func same(got []string, want ...string) bool {
	sort.Strings(want)
	return strings.Join(got, " ") == strings.Join(want, " ")
}

// Completion is positional: each word is offered what its own position declares, never the
// values of every position merged.
func TestBashCompletesByPosition(t *testing.T) {
	script := completion.Bash(fixture())
	cases := []struct {
		line string
		want []string
	}{
		{"tchess ", []string{"config", "import", "legacy", "setup", "widgets"}},
		{"tchess --profile work ", []string{"config", "import", "legacy", "setup", "widgets"}},
		{"tchess --profile ", []string{"demo", "home", "work"}},
		{"tchess config ", []string{"get", "set", "show"}},
		{"tchess config set ", []string{"greeting", "theme"}},
		{"tchess config set theme ", nil},
		{"tchess settings ", []string{"get", "set", "show"}},
		{"tchess --json config set th", []string{"theme"}},
		{"tchess widgets ", []string{"alpha", "beta", "remove"}},
		{"tchess widgets --limit ", nil},
		{"tchess widgets --limit 5 ", []string{"alpha", "beta", "remove"}},
		{"tchess widgets remove ", []string{"alpha", "beta"}},
		{"tchess widgets remove alpha ", []string{"alpha", "beta"}},
		{"tchess legacy ", []string{"one", "two"}},
		{"tchess legacy one ", []string{"one", "two"}},
		{"tchess setup --", []string{"--json", "--no-color", "--help", "--profile", "--quick", "--version", "--workspace"}},
	}
	for _, c := range cases {
		if got := complete(t, script, c.line); !same(got, c.want...) {
			t.Errorf("%q: got %v, want %v", c.line, got, c.want)
		}
	}
}

func TestBashNeverOffersHiddenOrNoCompleteThings(t *testing.T) {
	script := completion.Bash(fixture())
	if got := complete(t, script, "tchess de"); len(got) != 0 {
		t.Errorf("a hidden command is offered: %v", got)
	}
	for _, w := range complete(t, script, "tchess setup --re") {
		t.Errorf("a NoComplete flag is offered: %s", w)
	}
}

func TestBashCompletesPathsForADirectoryArgument(t *testing.T) {
	script := completion.Bash(fixture())
	if !strings.Contains(script, "import:0) COMPREPLY=($(compgen -f") {
		t.Errorf("a path argument does not complete from the filesystem:\n%s", script)
	}
}

func TestBashCompletionShape(t *testing.T) {
	script := completion.Bash(fixture())
	if strings.Count(script, "case ") != strings.Count(script, "esac") {
		t.Errorf("unbalanced case/esac: %d case, %d esac", strings.Count(script, "case "), strings.Count(script, "esac"))
	}
	if !strings.HasSuffix(strings.TrimSpace(script), "complete -F _tchess_completions tchess") {
		t.Error("the script does not end by registering the completion function")
	}
	if !strings.Contains(script, "bashcompinit") {
		t.Error("the script does not set up zsh's bashcompinit, so zsh gets no completion")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}

// A dash in a binary name is not valid in a bash function name.
func TestBashFunctionNameHasNoDash(t *testing.T) {
	spec := fixture()
	spec.Name = "tool-x"
	if !strings.Contains(completion.Bash(spec), "complete -F _tool_x_completions tool-x") {
		t.Error("the function name keeps the dash")
	}
}

func TestFishCompletionIsPositional(t *testing.T) {
	spec := fixture()
	script := completion.Fish(spec)
	for _, want := range []string{
		`complete -c tchess -n '__tchess_complete_at \'\'' -a 'config' -d 'Show or edit the configuration'`,
		"complete -c tchess -n '__tchess_complete_at config 0' -a 'show get set'",
		"complete -c tchess -n '__tchess_complete_at config 1' -a 'theme greeting'",
		"complete -c tchess -n '__tchess_complete_at widgets-remove 1+' -a 'alpha beta'",
		"complete -c tchess -n '__tchess_complete_at widgets' -s n -l limit -x -d 'At most n'",
		"complete -c tchess -s p -l profile -d 'Configuration profile' -x -a 'home work demo'",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the fish script lacks:\n  %s\n%s", want, script)
		}
	}
	if strings.Contains(script, "-a 'demo' -d") {
		t.Error("a hidden command is offered")
	}
	if fish, err := exec.LookPath("fish"); err == nil {
		cmd := exec.Command(fish, "--no-execute")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fish --no-execute: %v\n%s", err, out)
		}
	}
}
