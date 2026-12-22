// Package doctor is "checks as data": every check returns findings rather than printing them,
// and one renderer decides how a report looks, so the columns line up, every problem can carry
// a hint and a fix command, and --json serialises the very same values.
//
// Adapting the template: add your own checks in checks.go (a func returning Results, placed
// in a Section in Run). Keep the rule that only Fail sets the exit code.
package doctor

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

// Level is how much a finding matters.
type Level int

const (
	// Pass is working as intended.
	Pass Level = iota
	// Warn is worth knowing but nothing is broken. Warnings deliberately do not fail the exit
	// code: `tchess doctor && next-step` has to stay usable, and a warning that blocks a
	// script is a warning people learn to suppress.
	Warn
	// Fail is broken, and commands that depend on it will break.
	Fail
	// Skip is a check that did not run, which is different from one that passed. A skipped
	// check reported as a pass is how you end up trusting output that was never produced.
	Skip
)

// String is the level's name in the JSON document.
func (l Level) String() string {
	switch l {
	case Pass:
		return "pass"
	case Warn:
		return "warn"
	case Fail:
		return "fail"
	}
	return "skip"
}

// Result is one finding.
type Result struct {
	Level Level
	// Label is the subject, a short noun: the label column is what the eye scans down.
	Label string
	// Value is what was found.
	Value string
	// Hints are follow-up lines, shown only when something is wrong.
	Hints []string
	// Fix is a command to run, rendered so it can be copied.
	Fix string
	// Took is how long the check needed; rendered only when slow enough to matter.
	Took time.Duration
}

// WithHint adds a follow-up line.
func (r Result) WithHint(format string, a ...any) Result {
	r.Hints = append(r.Hints, fmt.Sprintf(format, a...))
	return r
}

// WithFix attaches the command that would fix it.
func (r Result) WithFix(format string, a ...any) Result {
	r.Fix = fmt.Sprintf(format, a...)
	return r
}

// Constructors, named so a check reads as a sentence.
func pass(label, format string, a ...any) Result {
	return Result{Level: Pass, Label: label, Value: fmt.Sprintf(format, a...)}
}
func warn(label, format string, a ...any) Result {
	return Result{Level: Warn, Label: label, Value: fmt.Sprintf(format, a...)}
}
func fail(label, format string, a ...any) Result {
	return Result{Level: Fail, Label: label, Value: fmt.Sprintf(format, a...)}
}
func skip(label, format string, a ...any) Result {
	return Result{Level: Skip, Label: label, Value: fmt.Sprintf(format, a...)}
}

// Section is a group of findings under a heading.
type Section struct {
	Title   string
	Results []Result
	Took    time.Duration
}

func (s Section) count(l Level) int {
	n := 0
	for _, r := range s.Results {
		if r.Level == l {
			n++
		}
	}
	return n
}

// Clean reports whether the section found nothing to act on; --quiet leaves it out.
func (s Section) Clean() bool { return s.count(Fail) == 0 && s.count(Warn) == 0 }

// Report is a whole run.
type Report struct {
	Sections []Section
	Took     time.Duration
}

// Failures and Warnings are the counts the verdict and the exit code are built from.
func (r Report) Failures() int { return r.total(Fail) }
func (r Report) Warnings() int { return r.total(Warn) }

func (r Report) total(l Level) int {
	n := 0
	for _, s := range r.Sections {
		n += s.count(l)
	}
	return n
}

// ExitCode is 1 when anything failed, else 0. Warnings and skips never fail.
func (r Report) ExitCode() int {
	if r.Failures() > 0 {
		return 1
	}
	return 0
}

// glyph is the status symbol: filled for anything that ran, hollow for a skip, coloured by
// outcome, leftmost so the shape of the report reads before any of the words.
func glyph(l Level) string {
	switch l {
	case Pass:
		return ui.StyleGreen.Render("●")
	case Warn:
		return ui.StyleYellow.Render("●")
	case Fail:
		return ui.StyleRed.Render("●")
	}
	return ui.StyleDim.Render("○")
}

// labelWidth is shared by every section, so the whole report has one left edge for its
// values, and capped so one long label cannot push every value across the screen.
func labelWidth(sections []Section) int {
	w := 0
	for _, s := range sections {
		for _, r := range s.Results {
			w = max(w, ansi.StringWidth(r.Label))
		}
	}
	return min(w, 22)
}

// slow is the threshold for printing a duration: below a second it is noise on every line,
// above it it answers "why did this take so long".
const slow = time.Second

// Render writes the report. Plain lines with no box drawing, so it stays greppable:
// `tchess doctor | grep ●` is a real use.
func Render(out *ui.Printer, r Report, quiet bool) {
	width := labelWidth(r.Sections)
	for _, s := range r.Sections {
		if quiet && s.Clean() {
			continue
		}
		caption := ""
		if s.Took >= slow {
			caption = ui.Elapsed(s.Took)
		}
		out.Section(s.Title, caption)
		for _, res := range s.Results {
			if quiet && (res.Level == Pass || res.Level == Skip) {
				continue
			}
			label := res.Label
			if n := ansi.StringWidth(label); n < width {
				label += strings.Repeat(" ", width-n)
			}
			if res.Level == Skip {
				label = ui.StyleDim.Render(label)
			}
			line := "  " + glyph(res.Level) + " " + label + "  " + styleValue(res)
			if res.Took >= slow {
				line += ui.StyleDim.Render("  " + ui.Elapsed(res.Took))
			}
			out.Plain("%s", line)
			// Hints and fixes only where there is something to act on: under a passing check
			// they would treble the length of a report whose value is being read at a glance.
			if res.Level == Pass || res.Level == Skip {
				continue
			}
			for _, h := range res.Hints {
				out.Plain("      %s", ui.StyleDim.Render(h))
			}
			if res.Fix != "" {
				out.Plain("      %s%s", ui.StyleDim.Render("fix: "), ui.StyleCyan.Render(res.Fix))
			}
		}
	}
	verdict(out, r)
}

func styleValue(r Result) string {
	switch r.Level {
	case Fail:
		return ui.StyleRed.Render(r.Value)
	case Warn:
		return ui.StyleYellow.Render(r.Value)
	case Skip:
		return ui.StyleDim.Render(r.Value)
	}
	return r.Value
}

// verdict is the closing line: three outcomes rather than one count, because "3 problems" and
// "3 warnings" call for different reactions.
func verdict(out *ui.Printer, r Report) {
	f, w := r.Failures(), r.Warnings()
	took := ui.StyleDim.Render("  ·  checked in " + duration(r.Took))
	out.Plain("")
	switch {
	case f == 0 && w == 0:
		out.Plain("  %s%s", ui.StyleGreen.Render("● all clear"), took)
	case f == 0:
		out.Plain("  %s%s", ui.StyleYellow.Render("● "+plural(w, "warning")+", nothing broken"), took)
	default:
		line := "● " + plural(f, "problem") + " to fix"
		if w > 0 {
			line += ", and " + plural(w, "warning")
		}
		out.Plain("  %s%s", ui.StyleRed.Render(line), took)
	}
	out.Plain("")
}

// duration renders a wall time. Sub-second times in milliseconds: "checked in 0s" reads like
// a measurement that failed rather than a fast answer.
func duration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return ui.Elapsed(d)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Document is `doctor --json`: the same sections the renderer reads, serialised, so a gate
// cannot change its verdict with the output format.
type Document struct {
	OK       bool         `json:"ok"`
	Failures int          `json:"failures"`
	Warnings int          `json:"warnings"`
	TookMs   int64        `json:"tookMs"`
	Sections []SectionDoc `json:"sections"`
}

// SectionDoc is one section in the document.
type SectionDoc struct {
	Title   string      `json:"title"`
	TookMs  int64       `json:"tookMs"`
	Results []ResultDoc `json:"results"`
}

// ResultDoc is one finding in the document. Status is pass, warn, fail or skip.
type ResultDoc struct {
	Status string   `json:"status"`
	Label  string   `json:"label"`
	Value  string   `json:"value"`
	Hints  []string `json:"hints,omitempty"`
	Fix    string   `json:"fix,omitempty"`
	TookMs int64    `json:"tookMs,omitempty"`
}

// Doc builds the JSON document from a report.
func Doc(r Report) Document {
	d := Document{OK: r.Failures() == 0, Failures: r.Failures(), Warnings: r.Warnings(),
		TookMs: r.Took.Milliseconds(), Sections: []SectionDoc{}}
	for _, s := range r.Sections {
		sd := SectionDoc{Title: s.Title, TookMs: s.Took.Milliseconds(), Results: []ResultDoc{}}
		for _, res := range s.Results {
			sd.Results = append(sd.Results, ResultDoc{Status: res.Level.String(), Label: res.Label,
				Value: res.Value, Hints: res.Hints, Fix: res.Fix, TookMs: res.Took.Milliseconds()})
		}
		d.Sections = append(d.Sections, sd)
	}
	return d
}
