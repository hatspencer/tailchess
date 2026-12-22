package ui

import "strings"

// Comparing two values that are nearly the same.
//
// `widgets-node02.example.com` beside `widgets-node01.example.com` is the shape a config diff
// produces most often, and printing the two of them leaves the reader doing character-by-
// character comparison on a pair of 25-character strings to find the digit that moved. The
// terminal can do that work: style the run that differs and the eye lands on it.
//
// The same knowledge solves the truncation problem. A value too wide for its column is
// usually cut at the end, which is exactly where the difference tends to be — a node number, a
// port, a trailing path segment. So the window is centred on the differing run instead, and
// what falls off is the part both sides agree about.

// DiffSpan is the region where two strings disagree: the rune index where they stop being
// identical, and the index in each where the common tail begins.
//
// Rune indices, not bytes. A hostname is ASCII but a value is not guaranteed to be, and a
// byte offset into a multi-byte rune styles half a character and corrupts the line.
func DiffSpan(a, b string) (start, endA, endB int) {
	ra, rb := []rune(a), []rune(b)
	for start < len(ra) && start < len(rb) && ra[start] == rb[start] {
		start++
	}
	endA, endB = len(ra), len(rb)
	for endA > start && endB > start && ra[endA-1] == rb[endB-1] {
		endA--
		endB--
	}
	return start, endA, endB
}

// HighlightRunes styles the runes in [start, end) and leaves the rest alone.
//
// Uses the accent rather than red or green. Neither side of this comparison is the old one:
// deployed is what is live and the workflow is what was intended, and colouring one of them
// red would assert a verdict the command is not entitled to make.
func HighlightRunes(s string, start, end int) string {
	r := []rune(s)
	if start < 0 || end > len(r) || start >= end {
		return s
	}
	return string(r[:start]) + StyleAccentBold.Render(string(r[start:end])) + string(r[end:])
}

// Window returns at most width runes of s, keeping [start, end) visible, with an ellipsis on
// whichever side was cut. The returned indices are where the span sits in the window.
func Window(s string, start, end, width int) (string, int, int) {
	r := []rune(s)
	if width <= 0 || len(r) <= width {
		return s, start, end
	}
	const mark = "..."
	// Centre the span, then pull the window back inside the string. A span wider than the
	// window is left-aligned: showing its beginning is more use than showing its middle.
	span := end - start
	from := start - (width-span)/2
	if from < 0 {
		from = 0
	}
	if from+width > len(r) {
		from = len(r) - width
	}
	head, tail := from > 0, from+width < len(r)
	body := width
	if head {
		body -= len(mark)
	}
	if tail {
		body -= len(mark)
	}
	if body < 1 {
		return string(r[:width-len(mark)]) + mark, 0, 0
	}
	if head {
		from += len(mark)
	}
	if from+body > len(r) {
		body = len(r) - from
	}
	out := string(r[from : from+body])
	shift := from
	if head {
		out = mark + out
		shift -= len(mark)
	}
	if tail {
		out += mark
	}
	return out, clampSpan(start-shift, len(out)), clampSpan(end-shift, len(out))
}

func clampSpan(i, n int) int {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}

// HighlightPair renders two values side by side: each fitted to width, each with the run
// that differs from the other styled.
func HighlightPair(a, b string, width int) (string, string) {
	start, endA, endB := DiffSpan(a, b)
	wa, sa, ea := Window(a, start, endA, width)
	wb, sb, eb := Window(b, start, endB, width)
	return HighlightRunes(wa, sa, ea), HighlightRunes(wb, sb, eb)
}

// Ellipsize shortens a label to width, keeping the end.
//
// The end is the part that identifies it. A configuration path's last segments are the key
// and the block it sits in; its first segments are a prefix half the table shares.
func Ellipsize(s string, width int) string {
	r := []rune(s)
	if width <= 0 || len(r) <= width {
		return s
	}
	const mark = "..."
	if width <= len(mark) {
		return string(r[len(r)-width:])
	}
	return mark + string(r[len(r)-(width-len(mark)):])
}

// TermCols is the terminal width, or a usable default when there is no terminal: output
// going to a pipe or a file has no width to respect, and 120 is wide enough that nothing is
// truncated for a reader who will see it in an editor.
func TermCols() int { return termWidthOr(120) }

// IsDigest reports a value rendered as a digest rather than as itself. Highlighting the run
// that differs between two hashes is noise: every character differs and none of them means
// anything.
func IsDigest(s string) bool { return strings.HasPrefix(s, "sha256:") }
