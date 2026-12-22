// The help golden test: every command's help, rendered, compared with testdata/help.golden.
// Help is the interface people read, so a change to it should be a reviewed diff rather than
// a side effect.
//
// After an intended change: go test . -run TestHelpGolden -update
package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/cli"
)

var update = flag.Bool("update", false, "rewrite testdata/help.golden")

func TestHelpGolden(t *testing.T) {
	var b strings.Builder
	for _, c := range cli.Table.Visible() {
		b.WriteString("==== " + c.Name + "\n")
		b.WriteString(cli.HelpText(c))
	}
	got := b.String()
	path := filepath.Join("testdata", "help.golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (create it with: go test . -run TestHelpGolden -update)", err)
	}
	if got != string(want) {
		t.Errorf("help changed; if intended, run: go test . -run TestHelpGolden -update\n%s", lineDiff(string(want), got))
	}
}

// lineDiff is the first few differing lines, enough to see what moved.
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out []string
	for i := 0; i < max(len(w), len(g)) && len(out) < 12; i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			out = append(out, "- "+wl, "+ "+gl)
		}
	}
	return strings.Join(out, "\n")
}

func TestUsageListsEveryVisibleCommand(t *testing.T) {
	r := runTool(t, "help")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	for _, c := range cli.Table.Visible() {
		if !strings.Contains(r.stdout, "  "+c.Name+" ") && !strings.Contains(r.stdout, "  "+c.Name+"\n") {
			t.Errorf("usage does not list %s", c.Name)
		}
	}
	if strings.Contains(r.stdout, "\x1b[") {
		t.Error("usage has escapes when not on a terminal")
	}
}
