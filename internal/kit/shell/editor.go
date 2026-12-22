package shell

import (
	"errors"
	"strings"
	"unicode"
)

// The line editor: emacs motions, word kills, and a splice for completion. Nothing here draws
// and nothing here knows about Bubble Tea, so every key is testable by calling a method; view.go
// renders Text and Cursor.

// Editor is the line being typed.
type Editor struct {
	buf []rune
	cur int
}

// Text is the line.
func (e *Editor) Text() string { return string(e.buf) }

// Cursor is the cursor's rune index.
func (e *Editor) Cursor() int { return e.cur }

// Before is the text left of the cursor: what completion completes.
func (e *Editor) Before() string { return string(e.buf[:e.cur]) }

// Set replaces the line and puts the cursor at its end.
func (e *Editor) Set(s string) {
	e.buf = []rune(s)
	e.cur = len(e.buf)
}

// Splice replaces the runes from..to with s and leaves the cursor after it. Completion uses it
// to replace the word under the cursor without touching the rest of the line.
func (e *Editor) Splice(from, to int, s string) {
	from = max(0, min(from, len(e.buf)))
	to = max(from, min(to, len(e.buf)))
	rs := []rune(s)
	e.buf = append(append(append([]rune(nil), e.buf[:from]...), rs...), e.buf[to:]...)
	e.cur = from + len(rs)
}

// Insert types s at the cursor. Line breaks and tabs become spaces, so a pasted block is one
// line; other control runes are dropped.
func (e *Editor) Insert(s string) {
	var rs []rune
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			rs = append(rs, ' ')
		case unicode.IsControl(r):
		default:
			rs = append(rs, r)
		}
	}
	e.buf = append(e.buf[:e.cur], append(rs, e.buf[e.cur:]...)...)
	e.cur += len(rs)
}

// Key applies an editing key, named as Bubble Tea's Keystroke names it, and reports whether it
// was one.
func (e *Editor) Key(k string) bool {
	switch k {
	case "left", "ctrl+b":
		e.cur = max(0, e.cur-1)
	case "right", "ctrl+f":
		e.cur = min(len(e.buf), e.cur+1)
	case "home", "ctrl+a":
		e.cur = 0
	case "end", "ctrl+e":
		e.cur = len(e.buf)
	case "backspace", "ctrl+h":
		if e.cur > 0 {
			e.buf = append(e.buf[:e.cur-1], e.buf[e.cur:]...)
			e.cur--
		}
	case "delete":
		if e.cur < len(e.buf) {
			e.buf = append(e.buf[:e.cur], e.buf[e.cur+1:]...)
		}
	case "ctrl+u":
		// Kill to the start, as readline does, not the whole line.
		e.buf = append([]rune(nil), e.buf[e.cur:]...)
		e.cur = 0
	case "ctrl+k":
		e.buf = e.buf[:e.cur]
	case "ctrl+w", "alt+backspace":
		// Trailing spaces go with the word, or a second ctrl+w would delete nothing visible.
		i := e.cur
		for i > 0 && e.buf[i-1] == ' ' {
			i--
		}
		for i > 0 && e.buf[i-1] != ' ' {
			i--
		}
		e.buf = append(e.buf[:i], e.buf[e.cur:]...)
		e.cur = i
	case "alt+left", "alt+b", "ctrl+left":
		for e.cur > 0 && e.buf[e.cur-1] == ' ' {
			e.cur--
		}
		for e.cur > 0 && e.buf[e.cur-1] != ' ' {
			e.cur--
		}
	case "alt+right", "alt+f", "ctrl+right":
		for e.cur < len(e.buf) && e.buf[e.cur] == ' ' {
			e.cur++
		}
		for e.cur < len(e.buf) && e.buf[e.cur] != ' ' {
			e.cur++
		}
	default:
		return false
	}
	return true
}

// ErrQuote is an unterminated quote.
var ErrQuote = errors.New("unterminated quote")

// Split breaks a line into words the way a POSIX shell does for the simple case: quotes group,
// a backslash escapes, nothing is expanded. There is no pipeline and no variable: a command
// typed here runs as itself, never through /bin/sh, so nothing in a line can be interpreted
// as something the user did not type.
func Split(line string) ([]string, error) {
	words, rest, quoted, err := scanWords(line)
	if err != nil {
		return nil, err
	}
	if quoted || rest != "" {
		words = append(words, rest)
	}
	return words, nil
}

// scanWords is Split's scanner. It also returns the last word unfinished (rest, and whether
// any quote opened it), so completion can tell "ideas --p" from "ideas --p ".
func scanWords(line string) (words []string, rest string, quoted bool, err error) {
	var cur strings.Builder
	in, esc := rune(0), false
	for _, r := range line {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && in != '\'':
			esc, quoted = true, true
		case in != 0:
			if r == in {
				in = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			in, quoted = r, true
		case unicode.IsSpace(r):
			if quoted || cur.Len() > 0 {
				words = append(words, cur.String())
				cur.Reset()
				quoted = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if in != 0 || esc {
		return nil, "", false, ErrQuote
	}
	return words, cur.String(), quoted, nil
}

// quoteWord is w as it must be typed to come back from Split as itself.
func quoteWord(w string) string {
	if w != "" && !strings.ContainsAny(w, " \t\n'\"\\") {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}
