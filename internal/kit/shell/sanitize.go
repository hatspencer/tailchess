package shell

import (
	"bytes"
	"encoding/base64"
	"strings"
)

// keepColor keeps a job's colours and its OSC 8 links and drops every other escape: cursor
// moves, clears and title sets would repaint the shell rather than the line. A tab becomes four
// spaces and a carriage return is dropped, so a line's width is what it shows.
//
// One pass over the bytes rather than a few regular expressions: a regex that strips "CSI ...
// letter" also eats the "[31m" left behind when an earlier pattern took only the ESC, and the
// transcript fills with "[31mERROR[0m". A malformed sequence consumes just its ESC, so the loop
// always advances.
func keepColor(s string) string {
	if !strings.ContainsRune(s, 0x1b) && !strings.ContainsAny(s, "\r\t") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c != 0x1b {
			switch c {
			case '\r':
			case '\t':
				b.WriteString("    ")
			default:
				b.WriteByte(c)
			}
			i++
			continue
		}
		seq, keep := scanEscape(s[i:])
		if keep {
			b.WriteString(seq)
		}
		i += len(seq)
	}
	return b.String()
}

// scanEscape measures the escape sequence at the start of s and says whether it is one to keep.
func scanEscape(s string) (seq string, keep bool) {
	if len(s) < 2 {
		return s[:1], false
	}
	switch s[1] {
	case '[':
		i := 2
		for i < len(s) && isCSIParam(s[i]) {
			i++
		}
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
			i++
		}
		if i >= len(s) {
			return s, false
		}
		return s[:i+1], s[i] == 'm'
	case ']', 'P', 'X', '^', '_':
		link := strings.HasPrefix(s, "\x1b]8;")
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return s[:i+1], link
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return s[:i+2], link
			}
		}
		return s, false
	case '(', ')', '*', '+':
		if len(s) < 3 {
			return s, false
		}
		return s[:3], false
	}
	return s[:2], false
}

// isCSIParam is a CSI parameter byte. The colon is one: "38:2:r:g:b" is how some programs
// write a true colour, and a scanner that stopped at it would leave the rest as text.
func isCSIParam(c byte) bool {
	return (c >= '0' && c <= '9') || c == ';' || c == ':' ||
		c == '?' || c == '<' || c == '>' || c == '=' || c == '!'
}

// takeClipboard removes OSC 52 clipboard writes from s and returns the text each one carried.
// A job that copies a value writes the sequence to what it thinks is the terminal; inside the
// shell that is a pseudo-terminal the sanitiser reads, and it would drop the sequence with every
// other OSC. Picked out here, the shell forwards the copy to the real terminal itself.
func takeClipboard(s string) (rest string, clips []string) {
	if !strings.Contains(s, "\x1b]52;") {
		return s, nil
	}
	var b strings.Builder
	for {
		i := strings.Index(s, "\x1b]52;")
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		seq, _ := scanEscape(s[i:])
		body := strings.TrimPrefix(seq, "\x1b]52;")
		body = strings.TrimSuffix(strings.TrimSuffix(body, "\a"), "\x1b\\")
		if _, data, ok := strings.Cut(body, ";"); ok {
			if raw, err := base64.StdEncoding.DecodeString(data); err == nil && len(raw) > 0 {
				clips = append(clips, string(raw))
			}
		}
		s = s[i+len(seq):]
	}
	return b.String(), clips
}

// splitter turns a job's output, in whatever chunks it arrives, into lines.
//
// A complete line becomes a line event. What has arrived of the line not yet ended is a live
// event, shown in place under the transcript, so a progress line that rewrites itself with
// carriage returns moves in the shell as it does in a terminal: only the text after the last
// carriage return is the line's current state. A line longer than maxLine keeps its first
// maxLine bytes and the reading carries on with the next line, rather than stopping and
// closing the terminal under the job.
type splitter struct {
	buf []byte
	// over is set while the rest of an overlong line is being dropped.
	over bool
}

// maxLine is the longest line kept whole.
const maxLine = 4 * 1024 * 1024

// feed takes a chunk and emits what it completes. emit reports false once nobody is
// listening; feed then stops and reports false too.
func (s *splitter) feed(p []byte, emit func(event) bool) bool {
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		if !s.over {
			room := maxLine - len(s.buf)
			if len(chunk) > room {
				chunk, s.over = chunk[:room], true
			}
			s.buf = append(s.buf, chunk...)
		}
		if i < 0 {
			break
		}
		p = p[i+1:]
		line := string(s.buf)
		s.buf, s.over = s.buf[:0], false
		if !s.line(line, emit) {
			return false
		}
	}
	if len(s.buf) == 0 {
		return true
	}
	live := string(s.buf)
	if j := strings.LastIndexByte(live, '\r'); j >= 0 {
		live = live[j+1:]
	}
	return emit(event{live: keepColor(live), partial: true})
}

// flush ends the output: what is left is the last line, even with no newline after it.
func (s *splitter) flush(emit func(event) bool) bool {
	if len(s.buf) == 0 {
		return true
	}
	line := string(s.buf)
	s.buf, s.over = nil, false
	return s.line(line, emit)
}

func (s *splitter) line(text string, emit func(event) bool) bool {
	text = strings.TrimSuffix(text, "\r")
	text, clips := takeClipboard(text)
	for _, c := range clips {
		if !emit(event{clip: c}) {
			return false
		}
	}
	if i := strings.LastIndexByte(text, '\r'); i >= 0 {
		text = text[i+1:]
	}
	if len(clips) > 0 && strings.TrimSpace(text) == "" {
		// The line was only the copy: nothing to show for it.
		return true
	}
	return emit(event{line: keepColor(text)})
}
