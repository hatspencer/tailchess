package guide

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"

	"tailchess/internal/kit/ui"
)

const (
	fBold = 1 << iota
	fEm
	fCode
	fStrike
)

type span struct {
	text  string
	flags int
	url   string
}

var (
	autolinkRe = regexp.MustCompile(`^<(https?://[^>\s]+)>`)
	breakRe    = regexp.MustCompile(`^<br\s*/?>`)
)

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func parseInline(s string, flags int, url string) []span {
	var out []span
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, span{text: buf.String(), flags: flags, url: url})
			buf.Reset()
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_{}[]()#+-.!|<>~", s[i+1]) >= 0:
			buf.WriteByte(s[i+1])
			i += 2
			continue
		case c == 0:
			flush()
			out = append(out, span{text: "\x00"})
			i++
			continue
		case c == '`':
			n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
			fence := s[i : i+n]
			if end := strings.Index(s[i+n:], fence); end >= 0 {
				flush()
				code := s[i+n : i+n+end]
				if len(code) > 2 && code[0] == ' ' && code[len(code)-1] == ' ' {
					code = code[1 : len(code)-1]
				}
				out = append(out, span{text: code, flags: flags | fCode, url: url})
				i += n + end + n
				continue
			}
			buf.WriteString(fence)
			i += n
			continue
		case strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__") || strings.HasPrefix(s[i:], "~~"):
			marker := s[i : i+2]
			open := marker != "__" || i == 0 || !isWordByte(s[i-1])
			if end := strings.Index(s[i+2:], marker); open && end > 0 && s[i+2] != ' ' {
				flush()
				f := fBold
				if marker == "~~" {
					f = fStrike
				}
				out = append(out, parseInline(s[i+2:i+2+end], flags|f, url)...)
				i += 2 + end + 2
				continue
			}
		case c == '*' || c == '_':
			open := i+1 < len(s) && s[i+1] != ' ' && (c == '*' || i == 0 || !isWordByte(s[i-1]))
			if end := strings.IndexByte(s[i+1:], c); open && end > 0 && s[i+end] != ' ' {
				after := i + 1 + end + 1
				if c == '*' || after >= len(s) || !isWordByte(s[after]) {
					flush()
					out = append(out, parseInline(s[i+1:i+1+end], flags|fEm, url)...)
					i = after
					continue
				}
			}
		case c == '!' && i+1 < len(s) && s[i+1] == '[':
			if label, target, n, ok := link(s[i+1:]); ok {
				flush()
				if label == "" {
					label = "image"
				}
				out = append(out, span{text: "image: " + label, flags: flags, url: target})
				i += 1 + n
				continue
			}
		case c == '[':
			if label, target, n, ok := link(s[i:]); ok {
				flush()
				out = append(out, parseInline(label, flags, target)...)
				i += n
				continue
			}
		case c == '<':
			if m := autolinkRe.FindStringSubmatch(s[i:]); m != nil {
				flush()
				out = append(out, span{text: m[1], flags: flags, url: m[1]})
				i += len(m[0])
				continue
			}
			if m := breakRe.FindString(s[i:]); m != "" {
				flush()
				out = append(out, span{text: "\x00"})
				i += len(m)
				continue
			}
		}
		buf.WriteByte(c)
		i++
	}
	flush()
	return out
}

func link(s string) (string, string, int, bool) {
	close := matching(s, 0, '[', ']')
	if close < 0 || close+1 >= len(s) || s[close+1] != '(' {
		return "", "", 0, false
	}
	end := matching(s, close+1, '(', ')')
	if end < 0 {
		return "", "", 0, false
	}
	target := strings.TrimSpace(s[close+2 : end])
	if f := strings.Fields(target); len(f) > 0 {
		target = f[0]
	}
	target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
	if target == "" {
		return "", "", 0, false
	}
	return s[1:close], target, end + 1, true
}

func matching(s string, at int, open, close byte) int {
	depth := 0
	for k := at; k < len(s); k++ {
		switch s[k] {
		case '\\':
			k++
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return k
			}
		}
	}
	return -1
}

func plain(s string) string {
	var b strings.Builder
	for _, sp := range parseInline(s, 0, "") {
		if sp.text == "\x00" {
			b.WriteByte(' ')
			continue
		}
		b.WriteString(sp.text)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func style(sp span, piece string) string {
	if sp.url != "" {
		return ui.Link(sp.url, piece)
	}
	// Lip Gloss v2 emits whatever a style asks for and leaves stripping to the writer, so the
	// attribute-only style below would put bold and italic escapes into plain-text output.
	// The ui styles are already empty with colour off; this one has to be checked by hand.
	if sp.flags == 0 || !ui.ColorEnabled() {
		return piece
	}
	st := lipgloss.NewStyle()
	if sp.flags&fCode != 0 {
		st = ui.StyleInfo
	}
	if sp.flags&fBold != 0 {
		st = st.Bold(true)
	}
	if sp.flags&fEm != 0 {
		st = st.Italic(true)
	}
	if sp.flags&fStrike != 0 {
		st = st.Strikethrough(true)
	}
	return st.Render(piece)
}

func merged(spans []span) []span {
	if ui.ColorEnabled() {
		return spans
	}
	var out []span
	for _, sp := range spans {
		if sp.url != "" && len(out) > 0 && out[len(out)-1].url == sp.url {
			out[len(out)-1].text += sp.text
			continue
		}
		out = append(out, sp)
	}
	for k, sp := range out {
		if sp.url == "" {
			continue
		}
		text := sp.text
		if strings.TrimSpace(text) != sp.url {
			text = ui.Link(sp.url, text)
		}
		out[k] = span{text: text, flags: sp.flags &^ fCode}
	}
	return out
}

func inlineWords(s string) []string {
	var words []string
	var cur strings.Builder
	end := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, sp := range merged(parseInline(strings.TrimSpace(s), 0, "")) {
		if sp.text == "\x00" {
			end()
			words = append(words, "\n")
			continue
		}
		if sp.flags&fCode != 0 {
			cur.WriteString(style(sp, sp.text))
			continue
		}
		for k, part := range strings.Split(sp.text, " ") {
			if k > 0 {
				end()
			}
			if part != "" {
				cur.WriteString(style(sp, part))
			}
		}
	}
	end()
	for len(words) > 0 && words[len(words)-1] == "\n" {
		words = words[:len(words)-1]
	}
	return words
}
