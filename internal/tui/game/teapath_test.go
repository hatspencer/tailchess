package game

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// teaPath does to a frame what Bubble Tea v2.4.1 does in the alternate screen (flushLocked in
// cursed_renderer.go): it parses the changed rows into a cell buffer when each row stands
// alone, or else the whole frame. Then it writes the difference. Compare it with the source
// after an upgrade of Bubble Tea.
type teaPath struct {
	cells   uv.ScreenBuffer
	scr     *uv.TerminalRenderer
	out     countWriter
	rows    []string
	checked bool
	failed  int
	whole   int // the frames that were a whole draw
}

type countWriter int

func (w *countWriter) Write(p []byte) (int, error) { *w += countWriter(len(p)); return len(p), nil }

// untracked is untrackedCells of Bubble Tea: a cell buffer that compares nothing.
type untracked struct {
	*uv.Buffer
	method ansi.Method
}

func (c *untracked) WidthMethod() uv.WidthMethod { return c.method }

func newTeaPath(w, h int, p colorprofile.Profile) *teaPath {
	t := &teaPath{cells: uv.NewScreenBuffer(w, h), failed: -1}
	t.scr = uv.NewTerminalRenderer(&t.out, []string{"TERM=xterm-256color"})
	t.scr.SetColorProfile(p)
	t.scr.SetTabStops(-1)
	t.scr.SetScrollOptim(true)
	t.scr.Resize(w, h)
	// What enterAltScreen does.
	t.scr.SetFullscreen(true)
	t.scr.SetRelativeCursor(false)
	t.scr.Erase()
	return t
}

// frame gives the time of the parse, the time of the diff and the bytes for the terminal.
func (t *teaPath) frame(content string) (parse, diff time.Duration, bytes int) {
	start := time.Now()
	rows := strings.Split(content, "\n")
	checked, failed := false, -1
	n := len(rows)
	if len(t.rows) == len(rows) {
		n = changed(t.rows, rows)
	}
	switch f := t.failed; {
	case n*10 > len(rows)*9:
	case f >= 0 && rows[f] == t.rows[f]:
		failed = f
	default:
		checked = true
		for y, r := range rows {
			if (!t.checked || r != t.rows[y]) && !uv.IndependentLine(t.cells.Method, r, y == len(rows)-1) {
				checked, failed = false, y
				break
			}
		}
	}
	cells := &untracked{t.cells.Buffer, t.cells.Method}
	if checked && t.checked && len(rows) == len(t.rows) {
		w := t.cells.Width()
		for y, r := range rows {
			if r != t.rows[y] {
				t.cells.TouchLine(0, y, w)
				uv.NewStyledString(r).Draw(cells, uv.Rect(0, y, w, 1))
			}
		}
	} else {
		t.whole++
		t.cells.Clear()
		uv.NewStyledString(content).Draw(cells, t.cells.Bounds())
	}
	t.rows, t.checked, t.failed = rows, checked, failed
	mid := time.Now()
	t.out = 0
	t.scr.Render(t.cells.RenderBuffer)
	_ = t.scr.Flush()
	return mid.Sub(start), time.Since(mid), int(t.out)
}

// BenchmarkTeaPath draws each film and takes each frame through the path of Bubble Tea v2.4.1.
// One op is one frame. ours-us is the render of the model, parse-us and diff-us are the work
// of Bubble Tea, and tty-B is what the terminal reads. It renders each frame
// and then measures the path of that frame. teaFactor comes from the ratio.
func BenchmarkTeaPath(b *testing.B) {
	if testing.Short() {
		b.Skip("the path of Bubble Tea is slow at a large grid")
	}
	b.Setenv("HOME", b.TempDir())
	for _, d := range []struct {
		name string
		p    colorprofile.Profile
	}{{"truecolor", colorprofile.TrueColor}, {"256", colorprofile.ANSI256}} {
		for _, s := range [][2]int{{80, 24}, {200, 60}, {400, 120}} {
			for _, f := range films {
				b.Run(fmt.Sprintf("%s/%dx%d/%s", d.name, s[0], s[1], f.name), func(b *testing.B) {
					depth(b, d.name)
					var ours, parse, diff time.Duration
					n, bytes, whole := 0, 0, 0
					for b.Loop() {
						// One op is one film, and the metrics are for one frame.
						tea, first := newTeaPath(s[0], s[1], d.p), 0
						f.roll(s[0], s[1], func(m *Model, _ time.Time) {
							start := time.Now()
							content := m.View().Content
							took := time.Since(start)
							p, q, by := tea.frame(content)
							// The first frame paints the screen, and the row path needs two.
							if first++; first < 3 {
								tea.whole = 0
								return
							}
							ours, parse, diff = ours+took, parse+p, diff+q
							n, bytes = n+1, bytes+by
						})
						whole += tea.whole
					}
					us := func(d time.Duration) float64 { return float64(d.Microseconds()) / float64(n) }
					b.ReportMetric(us(ours), "ours-us")
					b.ReportMetric(us(parse), "parse-us")
					b.ReportMetric(us(diff), "diff-us")
					b.ReportMetric(float64(bytes)/float64(n), "tty-B")
					b.ReportMetric(100*float64(whole)/float64(n), "whole-%")
					b.ReportMetric(0, "ns/op")
				})
			}
		}
	}
}

// BenchmarkFrame is the model's own render, with its allocations.
func BenchmarkFrame(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	depth(b, "truecolor")
	for _, s := range [][2]int{{80, 24}, {200, 60}, {400, 120}} {
		b.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(b *testing.B) {
			m := demo(Options{Animations: true}, s[0], s[1], "game")
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				m.now = demoNow.Add(time.Duration(i%30) * 33 * time.Millisecond)
				m.View()
			}
		})
	}
}
