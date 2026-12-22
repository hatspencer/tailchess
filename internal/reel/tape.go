// Package reel records a command of this tool as a GIF or a video. It writes the tape, a script
// for VHS (https://github.com/charmbracelet/vhs), and runs VHS on it: the one on the PATH, or
// on Linux the one in the container image of the VHS project. It installs nothing.
package reel

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tailchess/internal/kit/tool"
)

// TapeOptions is one recording.
type TapeOptions struct {
	// Command is the argv that plays the reel. Its first element is the absolute path of this
	// binary. The command must exit by itself at the end.
	Command []string
	// Out is the absolute path of the recording. It ends in .gif, .mp4 or .webm.
	Out string
	// Cols and Rows are the smallest terminal that the recording must have, in cells.
	Cols, Rows int
	// Length is how long the reel plays. The tape records this and a short margin.
	Length time.Duration
	// Env holds variables for the command. In a container, the command sees the directory in
	// <PREFIX>_DATA_DIR and no other data of the user, so set that variable for a saved game.
	Env map[string]string
	// FontSize is in pixels. 0 means DefaultFontSize.
	FontSize int
	// Theme is the name of a VHS theme. "" means the default theme of VHS.
	Theme string
}

// The limits of a recording. MaxLength keeps a wrong length from filling the disk with frames.
const (
	MinCols, MaxCols         = 60, 200
	MinRows, MaxRows         = 20, 60
	MinFontSize, MaxFontSize = 8, 32
	DefaultFontSize          = 14
	MaxLength                = 10 * time.Minute
)

const (
	// VHS 2.0.1 writes 25 frames per second at each setting, so a higher one only drops
	// frames. A GIF counts in 1/100 s and can hold this rate exactly, but not 30.
	tapeFramerate = 25
	tapePadding   = 10
	tapeStartup   = 200 * time.Millisecond // not recorded: the command starts
	tapeMargin    = 300 * time.Millisecond // recorded after Length
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Tape returns the text of the tape for o. The setup and the command line are hidden, so the
// recording starts with the first picture of the command. Tape refuses an option that it
// cannot write into a tape safely.
func Tape(o TapeOptions) (string, error) {
	o, err := o.checked()
	if err != nil {
		return "", err
	}
	out, err := tapeQuote(o.Out)
	if err != nil {
		return "", err
	}
	width, height := pixels(o.Cols, o.Rows, o.FontSize)

	var b strings.Builder
	fmt.Fprintf(&b, "Output %s\n", out)
	b.WriteString("Set Shell bash\n")
	fmt.Fprintf(&b, "Set FontSize %d\n", o.FontSize)
	fmt.Fprintf(&b, "Set Width %d\n", width)
	fmt.Fprintf(&b, "Set Height %d\n", height)
	fmt.Fprintf(&b, "Set Padding %d\n", tapePadding)
	fmt.Fprintf(&b, "Set Framerate %d\n", tapeFramerate)
	b.WriteString("Set PlaybackSpeed 1\n")
	b.WriteString("Set TypingSpeed 1ms\n") // VHS types the hidden lines in real time
	if o.Theme != "" {
		theme, err := tapeQuote(o.Theme)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "Set Theme %s\n", theme)
	}
	b.WriteString("\nHide\n")

	for _, line := range o.shellLines() {
		q, err := tapeQuote(line)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "Type %s\nEnter\n", q)
	}
	fmt.Fprintf(&b, "Sleep %dms\n", tapeStartup.Milliseconds())
	b.WriteString("Show\n\n")
	fmt.Fprintf(&b, "Sleep %dms\n", (o.Length + tapeMargin).Milliseconds())
	return b.String(), nil
}

// shellLines are the lines that the tape types. The first removes what a developer's shell or
// CI sets against colour, animation or the real size. The empty prompt keeps the end of the
// recording clean when the command exits before the margin ends.
func (o TapeOptions) shellLines() []string {
	lines := []string{
		"unset NO_COLOR CI COLUMNS LINES " + tool.Env("NO_ANIM"),
		"export COLORTERM=truecolor PS1=",
	}
	for _, k := range slices.Sorted(maps.Keys(o.Env)) {
		lines = append(lines, "export "+k+"="+shellQuote(o.Env[k]))
	}
	argv := make([]string, len(o.Command))
	for i, a := range o.Command {
		argv[i] = shellQuote(a)
	}
	return append(lines, "clear; "+strings.Join(argv, " "))
}

// checked returns o with its defaults, or the reason why o is not a recording.
func (o TapeOptions) checked() (TapeOptions, error) {
	if o.FontSize == 0 {
		o.FontSize = DefaultFontSize
	}
	switch filepath.Ext(o.Out) {
	case ".gif", ".mp4", ".webm":
	default:
		return o, fmt.Errorf("the recording %q must end in .gif, .mp4 or .webm", o.Out)
	}
	switch {
	case !filepath.IsAbs(o.Out):
		return o, fmt.Errorf("the path of the recording %q is not absolute", o.Out)
	case len(o.Command) == 0:
		return o, errors.New("the recording has no command")
	case !filepath.IsAbs(o.Command[0]):
		return o, fmt.Errorf("the path of the command %q is not absolute", o.Command[0])
	case o.Cols < MinCols || o.Cols > MaxCols || o.Rows < MinRows || o.Rows > MaxRows:
		return o, fmt.Errorf("a terminal of %dx%d cells is out of range: %dx%d to %dx%d",
			o.Cols, o.Rows, MinCols, MinRows, MaxCols, MaxRows)
	case o.FontSize < MinFontSize || o.FontSize > MaxFontSize:
		return o, fmt.Errorf("a font size of %d is out of range: %d to %d", o.FontSize, MinFontSize, MaxFontSize)
	case o.Length <= 0 || o.Length > MaxLength:
		return o, fmt.Errorf("a length of %s is out of range: more than 0 and at most %s", o.Length, MaxLength)
	}
	for k := range o.Env {
		if !envName.MatchString(k) {
			return o, fmt.Errorf("%q is not the name of a variable", k)
		}
	}
	return o, nil
}

// pixels is the size of the picture that holds a terminal of cols x rows cells.
//
// VHS makes a cell from the metrics of the font, as xterm.js did. For JetBrains Mono, its
// default font, the advance is 0.6 em, the ascent 1.02 em and the descent 0.3 em:
//
//	cell width  = floor(0.6 * size) + 1    (1 is the default letter spacing)
//	cell height = round(1.02 * size) + round(0.3 * size)
//	width       = cols * cell width  + 25 + 2 * padding    (25: xterm.js padding and scroll bar)
//	height      = rows * cell height + 10 + 2 * padding    (10: xterm.js padding)
//
// The result is rounded up to an even number, because MP4 and WebM need one. The next font in
// the list of VHS, DejaVu Sans Mono, has the same width and a lower cell, so it gives more rows.
func pixels(cols, rows, size int) (width, height int) {
	cellW := size*6/10 + 1
	cellH := (size*102+50)/100 + (size*3+5)/10
	even := func(n int) int { return n + n%2 }
	return even(cols*cellW + 25 + 2*tapePadding), even(rows*cellH + 10 + 2*tapePadding)
}

// tapeQuote writes s as a string of a tape. Such a string has no escape, so tapeQuote takes the
// first quote that s does not contain.
func tapeQuote(s string) (string, error) {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", fmt.Errorf("%q has a control character or is not valid text, so a tape cannot hold it", s)
	}
	for _, q := range []string{`"`, `'`, "`"} {
		if !strings.Contains(s, q) {
			return q + s + q, nil
		}
	}
	return "", fmt.Errorf("%q has all three quote characters, so a tape cannot hold it", s)
}

// shellQuote writes s as one word of the shell in the tape.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
