package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func demoNodes() []Node {
	return []Node{
		{Label: "platform", Desc: "os, arch, binary", State: NodePassed, Bar: 0.1, Duration: 12 * time.Millisecond},
		{Label: "configuration", Desc: "config file, core keys and certificates", State: NodePassed, Bar: 0.3, Duration: 40 * time.Millisecond},
		{Label: "internet", Desc: "the public probe, to tell no-network from no-VPN", State: NodeRunning, Bar: -1},
		{Label: "server", Desc: "the widget server, each node in turn", State: NodePending, Bar: -1},
		{Label: "database", Desc: "widgets.inventory, one estimated count over mTLS", State: NodePending, Bar: -1},
	}
}

// Every row is at most width cells, at every width, including the failure detail row and
// including when colour is on. A row that wraps turns a live block into a smear.
func TestPipelineRowsNeverExceedWidth(t *testing.T) {
	for _, colour := range []bool{false, true} {
		if colour {
			t.Setenv("TCHESS_FORCE_COLOR", "1")
			t.Setenv(EnvColorProfile, "truecolor")
		}
		InitColor(false)
		t.Cleanup(func() { InitColor(false) })

		failed := demoNodes()
		failed[2].State = NodeFailed
		failed[2].Bar = 1
		failed[2].Duration = 20 * time.Second
		failed[2].Detail = "no public internet: probe of https://example.invalid timed out after twenty seconds of waiting"
		failed[3].State = NodeUnreached
		failed[4].State = NodeUnreached

		for _, width := range []int{20, 40, 60, 80, 110, 150} {
			for name, nodes := range map[string][]Node{"running": demoNodes(), "failed": failed} {
				for _, line := range Pipeline(nodes, width, 700*time.Millisecond) {
					if w := ansi.StringWidth(line); w > width {
						t.Errorf("colour=%v %s width %d: row is %d cells:\n%s", colour, name, width, w, line)
					}
				}
			}
		}
	}
}

func TestPipelineFailureDetailAndUnreached(t *testing.T) {
	InitColor(true)
	t.Cleanup(func() { InitColor(false) })
	nodes := demoNodes()
	nodes[2].State = NodeFailed
	nodes[2].Detail = "no public internet"
	nodes[3].State = NodeUnreached
	nodes[4].State = NodeUnreached

	lines := Pipeline(nodes, 100, 0)
	if len(lines) != len(nodes)+1 {
		t.Fatalf("want %d rows (one per node plus the failure detail), got %d:\n%s",
			len(nodes)+1, len(lines), strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[3], "no public internet") {
		t.Errorf("the failure detail is not on the connector row under the failed node:\n%s", lines[3])
	}
	for _, l := range lines[4:] {
		if !strings.Contains(l, "○") {
			t.Errorf("an unreached node is not drawn hollow:\n%s", l)
		}
	}
	if !strings.Contains(lines[0], "✔") || !strings.Contains(lines[2], "✘") {
		t.Errorf("pass and fail glyphs missing:\n%s", strings.Join(lines, "\n"))
	}
}

// The label column is sized to the longest label, so the bars line up.
func TestPipelineBarsLineUp(t *testing.T) {
	InitColor(true)
	t.Cleanup(func() { InitColor(false) })
	nodes := demoNodes()
	for i := range nodes {
		nodes[i].State = NodePassed
		nodes[i].Bar = 0.5
	}
	var col = -1
	for _, l := range Pipeline(nodes, 100, 0) {
		i := strings.Index(l, "█")
		if col == -1 {
			col = i
		} else if i != col {
			t.Errorf("bars start at columns %d and %d:\n%s", col, i, l)
		}
	}
}

// Two renders at the same elapsed are byte-identical: frames are a function of time.
func TestPipelineIsPureInElapsed(t *testing.T) {
	t.Setenv("TCHESS_FORCE_COLOR", "1")
	InitColor(false)
	t.Cleanup(func() { InitColor(false) })
	a := strings.Join(Pipeline(demoNodes(), 90, 333*time.Millisecond), "\n")
	b := strings.Join(Pipeline(demoNodes(), 90, 333*time.Millisecond), "\n")
	if a != b {
		t.Error("the same nodes at the same elapsed rendered differently")
	}
}
