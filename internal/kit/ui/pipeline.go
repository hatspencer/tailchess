package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// A pipeline: a chain of nodes drawn as a flow chart, one row per node.
//
// Position beats a list: when a chain is slow or stuck, the question is always "where", and
// a picture answers it without making the reader count back from the bottom of a
// transcript. A health check can draw its checks as the dependency chain they are, and a
// trace can draw the hops a request took, in the same visual language — the same glyphs,
// the same rail, the same bar widths — so a person who has read one reads the other without
// learning anything new.
//
// Everything here obeys the four rules at the top of anim.go. In particular every row is
// at most width cells, measured in cells, so a frame redrawn in place never wraps — a
// wrapped row is what turns a live block into a smear of scrolled copies.

// NodeState is what a node has done so far.
type NodeState int

const (
	// NodePending has not started.
	NodePending NodeState = iota
	// NodeRunning is in flight.
	NodeRunning
	// NodePassed finished cleanly.
	NodePassed
	// NodeFailed finished and something is wrong.
	NodeFailed
	// NodeUnreached never ran because a node before it failed. Distinct from pending on
	// purpose: after a failure, everything below it drawn as "not yet" reads as a run
	// still going, and a run that has stopped should look stopped.
	NodeUnreached
	// NodeInfo ran and has something to say that is neither a pass nor a failure: a
	// skipped check, a fact.
	NodeInfo
	// NodeWarn finished with something worth knowing that does not stop the chain.
	NodeWarn
)

// Node is one stage of a pipeline.
type Node struct {
	// Label is the node's name, the column the eye scans down. Kept short by the caller;
	// the column is sized to the longest one and a long label pushes every bar right.
	Label string
	// Desc says what the node does or reads, in the terms an investigation uses. Static
	// text about the node, never something observed, so it cannot disagree with the
	// state beside it.
	Desc  string
	State NodeState
	// Bar is how much of the track to fill, 0..1, for a finished node; negative draws
	// no bar at all. A running node ignores it and draws a sweep, because a running
	// node has no total to report.
	Bar float64
	// Duration is printed beside the bar when it is positive.
	Duration time.Duration
	// Detail is the failure, or whatever else is worth a second row. It is drawn on the
	// connector row under the node rather than on the node row, because it is usually
	// long and pushing the node row out would move every column the moment something
	// went wrong.
	Detail string
	// Tint, when set, colours the label instead of the state: the service a row belongs
	// to, in a view that merges several (identity.go). The glyph and the bar keep the
	// state's colour, so the status vocabulary means what it always means.
	Tint *lipgloss.Style
}

// Pipeline renders nodes as rows of at most width cells. Failed nodes get a second row
// carrying their Detail; nothing else does, so the height is len(nodes) plus one per
// failure with a detail.
//
// elapsed drives the running node's sweep and spinner and nothing else, so two renders at
// the same elapsed produce the same bytes.
func Pipeline(nodes []Node, width int, elapsed time.Duration) []string {
	if width < 20 {
		width = 20
	}
	labelW := 0
	for _, n := range nodes {
		labelW = max(labelW, ansi.StringWidth(n.Label))
	}
	labelW = min(labelW, 18)

	// Everything after a failure rides a red rail: the rail is the chain, and a chain
	// broken at one node is broken below it.
	broken := false
	var lines []string
	for _, n := range nodes {
		rail := StyleDim.Render("│")
		if broken {
			rail = StyleRed.Render("│")
		}
		lines = append(lines, pipelineRow(n, rail, labelW, width, elapsed))
		if n.State == NodeFailed {
			broken = true
			if n.Detail != "" {
				line := "  " + StyleRed.Render("│") + "   " + StyleRed.Render(n.Detail)
				lines = append(lines, clipRow(line, width))
			}
		}
	}
	return lines
}

// pipelineBarWidth is the cells a node's bar gets, the flow view's railWidth.
const pipelineBarWidth = 14

func pipelineRow(n Node, rail string, labelW, width int, elapsed time.Duration) string {
	var glyph, bar, timing string
	labelStyle := StyleDim
	descStyle := StyleDim

	track := StyleDim.Render(strings.Repeat("·", pipelineBarWidth))
	switch n.State {
	case NodePending:
		glyph = StyleDim.Render("·")
		bar = track
	case NodeRunning:
		glyph = Pulse(elapsed).Render(Spinner(elapsed))
		bar = SweepBar(pipelineBarWidth, elapsed)
		labelStyle = StyleAccent
	case NodePassed:
		glyph = StyleGreen.Render("✔")
		bar = meterOrTrack(n, StyleGreen, track)
		labelStyle = StyleGreen
	case NodeFailed:
		glyph = StyleRed.Render("✘")
		bar = meterOrTrack(n, StyleRed, track)
		labelStyle = StyleRed
	case NodeWarn:
		glyph = StyleYellow.Render("●")
		bar = meterOrTrack(n, StyleYellow, track)
		labelStyle = StyleYellow
	case NodeInfo:
		glyph = StyleDim.Render("○")
		bar = meterOrTrack(n, StyleDim, track)
	case NodeUnreached:
		glyph = StyleDim.Render("○")
		bar = track
		descStyle = StyleDim
	}
	if n.Duration > 0 && n.State != NodePending && n.State != NodeUnreached {
		timing = StyleDim.Render(shortDuration(n.Duration))
	}
	if n.Tint != nil {
		labelStyle = *n.Tint
	}

	// Fixed cells are padded before styling: lipgloss counts escape sequences in a styled
	// string, so padding afterwards lands in the wrong column and the columns walk.
	head := fmt.Sprintf("  %s %s %s %s %s",
		glyph, rail, labelStyle.Render(padCells(n.Label, labelW)), bar, padCells(timing, 6))

	rest := width - ansi.StringWidth(head) - 2
	if rest > 8 && n.Desc != "" {
		head += "  " + descStyle.Render(clipRow(n.Desc, rest))
	}
	return clipRow(head, width)
}

func meterOrTrack(n Node, fill lipgloss.Style, track string) string {
	if n.Bar < 0 {
		return track
	}
	return Meter(pipelineBarWidth, n.Bar, fill)
}

// shortDuration renders a duration at the precision a person compares stages at:
// milliseconds under a second, tenths above it.
func shortDuration(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return Elapsed(d)
}

// padCells widens s to n cells, never truncates.
func padCells(s string, n int) string {
	if gap := n - ansi.StringWidth(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

// clipRow shortens s to n cells with an ellipsis, measured in cells so a wide rune cannot
// push a row past the column and cutting between escape sequences rather than inside one.
func clipRow(s string, n int) string {
	if n <= 1 || ansi.StringWidth(s) <= n {
		return s
	}
	return ansi.Truncate(s, n, "…")
}

// ── A block redrawn in place ─────────────────────────────────────────────────
//
// The progress line in progress.go rewrites one line with a carriage return so it composes
// with the ordinary output above and below it. A pipeline is several lines, so this is the
// same idea taller: the block is printed once, and every redraw moves the cursor back up
// to its first row and rewrites each row, erasing to the end of the line so a shorter row
// leaves no tail of a longer one behind it.
//
// It is not Bubble Tea and not the alternate screen for the same reason the progress line
// is not: when it ends the final block stays in scrollback like any other output, and the
// transcript printed after it is the transcript it always was.
//
// Two things keep it from smearing. Every row is clipped to the terminal width, because a
// row that wraps is two rows and the cursor arithmetic is then off by one for the rest of
// the run. And the height is fixed at the first draw: a block that grew a row would push
// the rows below its original extent and the next move-up would land in the wrong place.

// LiveBlock is a region of the terminal redrawn in place.
//
// The cursor is hidden from the first draw to Done: left visible it is dragged through
// every row of every frame, which reads as a flickering block. ResetTerminal shows it again
// if the program ends between the two, by a signal or a panic.
//
// A resize is not tracked: the width is read once, when the block is made, and a window
// narrowed while the block is live rewraps rows that were drawn at the old width. Callers
// that run for long and care should rebuild the block between phases.
type LiveBlock struct {
	w      io.Writer
	height int
	drawn  bool
	width  int
}

// liveCursorHidden is whether a LiveBlock has the cursor hidden right now, for the
// hand-back in ResetTerminal.
var liveCursorHidden atomic.Bool

// LiveBlockEnabled reports whether a block can be redrawn where the caller is about to
// print: a real terminal with colour; not under --json, where stdout is a document, not
// while a caller in this process is collecting the output (captured.go), and not in a pane
// of the tool's own shell, which strips cursor movement (anim.go rule 2).
func LiveBlockEnabled() bool {
	if !platform.IsTTY() || !ColorEnabled() || JSONMode() || Captured() {
		return false
	}
	return !InShellPane()
}

// NewLiveBlock prepares a block of height rows on stdout. Draw it with Draw as often as
// wanted and finish with Done, which leaves the last frame in place.
func NewLiveBlock(height int) *LiveBlock { return newLiveBlock(os.Stdout, height) }

// newLiveBlock is NewLiveBlock with the destination explicit, so a test can catch the bytes
// without a terminal.
//
// Rows are clipped one column short of the width: a row that fills the last column leaves
// the cursor in the pending-wrap state, and terminals disagree about whether the next "\n"
// then moves one row or two, which would put every later move-up one row off.
func newLiveBlock(w io.Writer, height int) *LiveBlock {
	return &LiveBlock{w: w, height: height, width: termWidthOr(120) - 1}
}

// Draw replaces the block with rows. Fewer rows than the height are padded with blank
// rows; more are dropped, because growing would break the cursor arithmetic described
// above.
func (b *LiveBlock) Draw(rows []string) {
	fitted := make([]string, b.height)
	for i := 0; i < b.height && i < len(rows); i++ {
		fitted[i] = clipRow(rows[i], b.width)
	}
	var out strings.Builder
	if b.drawn {
		fmt.Fprintf(&out, "\x1b[%dA", b.height)
	} else {
		out.WriteString("\x1b[?25l")
		liveCursorHidden.Store(true)
	}
	for _, row := range fitted {
		fmt.Fprintf(&out, "\r%s\x1b[0m\x1b[K\n", row)
	}
	// One write per frame, so a frame is never seen half drawn.
	_, _ = io.WriteString(b.w, out.String())
	b.drawn = true
}

// Done ends the block. The final frame stays where it is; nothing is erased, because the
// picture is the output. The cursor comes back.
func (b *LiveBlock) Done() {
	if b.drawn {
		_, _ = io.WriteString(b.w, "\x1b[?25h")
		liveCursorHidden.Store(false)
	}
}
