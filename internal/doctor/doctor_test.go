// Tests for the report: the verdict, --quiet, the exit-code rule and the JSON document. The
// checks themselves are exercised by the root contract test, which runs `doctor --json`.
package doctor

import (
	"strings"
	"testing"
	"time"

	"tailchess/internal/kit/ui"
)

func sample() Report {
	return Report{Took: 1500 * time.Millisecond, Sections: []Section{
		{Title: "Fine", Results: []Result{pass("alpha", "ok"), skip("beta", "not run")}},
		{Title: "Mixed", Results: []Result{
			warn("gamma", "meh").WithHint("a hint"),
			fail("delta", "broken").WithFix("tchess fix"),
			pass("epsilon", "ok").WithHint("never shown"),
		}},
	}}
}

func render(r Report, quiet bool) string {
	ui.InitColor(true)
	var b strings.Builder
	Render(ui.New(&b), r, quiet)
	return b.String()
}

func TestOnlyFailSetsTheExitCode(t *testing.T) {
	r := sample()
	if r.ExitCode() != 1 {
		t.Errorf("a failure must exit 1")
	}
	r.Sections[1].Results = r.Sections[1].Results[:1]
	if r.ExitCode() != 0 {
		t.Errorf("warnings alone must exit 0")
	}
}

func TestRender(t *testing.T) {
	out := render(sample(), false)
	for _, want := range []string{"alpha", "○ beta", "a hint", "fix: tchess fix", "1 problem to fix, and 1 warning", "checked in 2s"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "never shown") {
		t.Error("a passing check printed its hint")
	}
}

func TestQuietLeavesOutWhatNeedsNoAttention(t *testing.T) {
	out := render(sample(), true)
	for _, gone := range []string{"Fine", "alpha", "epsilon"} {
		if strings.Contains(out, gone) {
			t.Errorf("--quiet printed %q:\n%s", gone, out)
		}
	}
	if !strings.Contains(out, "delta") || !strings.Contains(out, "gamma") {
		t.Errorf("--quiet dropped a problem:\n%s", out)
	}
}

func TestVerdicts(t *testing.T) {
	clean := Report{Sections: []Section{{Title: "A", Results: []Result{pass("a", "ok")}}}}
	if out := render(clean, false); !strings.Contains(out, "all clear") || !strings.Contains(out, "0ms") {
		t.Errorf("clean verdict:\n%s", out)
	}
	warned := Report{Sections: []Section{{Title: "A", Results: []Result{warn("a", "x"), warn("b", "y")}}}}
	if out := render(warned, false); !strings.Contains(out, "2 warnings, nothing broken") {
		t.Errorf("warning verdict:\n%s", out)
	}
}

func TestDocumentIsTheSameFindings(t *testing.T) {
	d := Doc(sample())
	if d.OK || d.Failures != 1 || d.Warnings != 1 || len(d.Sections) != 2 {
		t.Fatalf("doc = %+v", d)
	}
	got := d.Sections[1].Results[1]
	if got.Status != "fail" || got.Label != "delta" || got.Fix != "tchess fix" {
		t.Errorf("result = %+v", got)
	}
}

func TestWritableNeverCreates(t *testing.T) {
	dir := t.TempDir()
	if r := writable("x", dir+"/a/b"); r.Level != Pass || !strings.Contains(r.Value, "created on first use") {
		t.Errorf("missing dir under a writable parent: %+v", r)
	}
	if r := writable("x", dir); r.Level != Pass {
		t.Errorf("writable dir: %+v", r)
	}
}

func TestPlaceholderOrigins(t *testing.T) {
	// A slice, not a map: gofmt aligns map values, and a renamed tool changes the key widths.
	for _, c := range []struct {
		repo string
		want bool
	}{
		{"https://github.com/hatspencer/tailchess.git", false},
		{"https://example.com/you/tchess.git", true},
		{"https://git.example.net/you/tchess.git", true},
		{"git@git.example.org:you/tchess.git", true},
		{"ssh://git@code.internal.test/tchess", true},
		{"https://git.home.arpa/team/tchess.git", false},
		{"git@git.home.arpa:team/tchess.git", false},
		{"/srv/git/tchess.git", false},
	} {
		if got := Placeholder(c.repo); got != c.want {
			t.Errorf("Placeholder(%q) = %v, want %v", c.repo, got, c.want)
		}
	}
}
