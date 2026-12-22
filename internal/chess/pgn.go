package chess

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Tag is one PGN tag pair, [White "Ada"].
type Tag struct{ Name, Value string }

// Tags is PGN tag pairs in order.
type Tags []Tag

// Get is the value of a tag, "" when absent.
func (t Tags) Get(name string) string {
	for _, tag := range t {
		if tag.Name == name {
			return tag.Value
		}
	}
	return ""
}

// Set replaces the value of a tag, or appends the tag.
func (t *Tags) Set(name, value string) {
	for i := range *t {
		if (*t)[i].Name == name {
			(*t)[i].Value = value
			return
		}
	}
	*t = append(*t, Tag{name, value})
}

// roster is the seven tags that every PGN game has, in their order, with what unknown is.
var roster = Tags{{"Event", "?"}, {"Site", "?"}, {"Date", "????.??.??"}, {"Round", "?"},
	{"White", "?"}, {"Black", "?"}, {"Result", "*"}}

const (
	maxPGN = 1 << 20
	// The 75-move rule ends any game before this.
	maxPlies = 12000
)

// PGN writes the game. The seven-tag roster comes first, whatever the order of tags, then the
// others as given. The result is the Result tag when it names a finished game (a resignation
// is not on the board), else the outcome on the board. SetUp and FEN are written by
// themselves when the game did not start from the standard position.
func (g *Game) PGN(tags Tags) string {
	result, _ := ParseResult(tags.Get("Result"))
	if result == InProgress {
		result, _ = g.Outcome()
	}
	var b strings.Builder
	for _, r := range roster {
		v := tags.Get(r.Name)
		if r.Name == "Result" {
			v = result.String()
		} else if v == "" {
			v = r.Value
		}
		writeTag(&b, r.Name, v)
	}
	if g.positions[0] != startPosition {
		writeTag(&b, "SetUp", "1")
		writeTag(&b, "FEN", g.positions[0].FEN())
	}
	written := []string{"SetUp", "FEN"}
	for _, r := range roster {
		written = append(written, r.Name)
	}
	for _, t := range tags {
		if validTagName(t.Name) && !slices.Contains(written, t.Name) {
			writeTag(&b, t.Name, t.Value)
			written = append(written, t.Name)
		}
	}
	b.WriteByte('\n')

	column := 0
	word := func(s string) {
		switch {
		case column == 0:
		case column+1+len(s) > 79:
			b.WriteByte('\n')
			column = 0
		default:
			b.WriteByte(' ')
			column++
		}
		b.WriteString(s)
		column += len(s)
	}
	for i, san := range g.sans {
		if p := &g.positions[i]; p.Turn == White {
			word(strconv.Itoa(p.Fullmove) + ".")
		} else if i == 0 {
			word(strconv.Itoa(p.Fullmove) + "...")
		}
		word(san)
	}
	word(result.String())
	b.WriteByte('\n')
	return b.String()
}

func writeTag(b *strings.Builder, name, value string) {
	value = strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r < 0xa0 {
			return ' '
		}
		return r
	}, value)
	value = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value)
	fmt.Fprintf(b, "[%s \"%s\"]\n", name, value)
}

func validTagName(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c|0x20 < 'a' || c|0x20 > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return s != ""
}

// ParsePGN reads the first game of s: its tags and main line. Comments, annotations and
// variations are skipped. Tag values are as in the file: clean them before showing them. The
// returned tags always have a Result, the one after the moves when the tag is missing or "*".
func ParsePGN(s string) (*Game, Tags, error) {
	g, tags, err := parsePGN(s)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid PGN: %w", err)
	}
	return g, tags, nil
}

func parsePGN(s string) (*Game, Tags, error) {
	if len(s) > maxPGN {
		return nil, nil, errors.New("too long")
	}
	s = strings.TrimPrefix(s, "\ufeff")
	lineStart := true
	// space skips blanks, comments and escaped lines, which can stand anywhere.
	space := func() error {
		for s != "" {
			switch c := s[0]; {
			case c == '\n' || c == '\r':
				lineStart = true
				s = s[1:]
			case c == ' ' || c == '\t' || c == '\v' || c == '\f':
				lineStart = false
				s = s[1:]
			case c == ';' || c == '%' && lineStart:
				end := strings.IndexByte(s, '\n')
				if end < 0 {
					end = len(s)
				}
				s = s[end:]
			case c == '{':
				end := strings.IndexByte(s, '}')
				if end < 0 {
					return errors.New("a comment does not end")
				}
				s = s[end+1:]
				lineStart = false
			default:
				lineStart = false
				return nil
			}
		}
		return nil
	}

	var tags Tags
	for {
		if err := space(); err != nil {
			return nil, nil, err
		}
		if s == "" || s[0] != '[' {
			break
		}
		tag, rest, err := parseTag(s)
		if err != nil {
			return nil, nil, err
		}
		if len(tags) == 200 {
			return nil, nil, errors.New("too many tags")
		}
		tags.Set(tag.Name, tag.Value)
		s = rest
	}
	if s == "" && len(tags) == 0 {
		return nil, nil, errors.New("no game in it")
	}

	g := NewGame()
	if fen := tags.Get("FEN"); fen != "" {
		var err error
		if g, err = NewGameFEN(fen); err != nil {
			return nil, nil, err
		}
	}
	end := InProgress
	depth := 0 // of nested variations
moves:
	for {
		if err := space(); err != nil {
			return nil, nil, err
		}
		if s == "" {
			break
		}
		switch s[0] {
		case '(':
			depth++
			s = s[1:]
			continue
		case ')':
			if depth == 0 {
				return nil, nil, errors.New("a variation ends that did not start")
			}
			depth--
			s = s[1:]
			continue
		case '[': // the next game of the file
			if depth == 0 {
				break moves
			}
			s = s[1:]
			continue
		case '}', ']':
			return nil, nil, fmt.Errorf("unexpected %q", s[0])
		}
		n := strings.IndexAny(s[1:], " \t\r\n\v\f(){}[];$") + 1
		if n == 0 {
			n = len(s)
		}
		word := s[:n]
		s = s[n:]
		if depth > 0 || word[0] == '$' {
			continue
		}
		// "12.", "12...", or glued to its move: "12.Nf3".
		if rest := strings.TrimLeft(word, "0123456789"); rest == "" || rest[0] == '.' {
			word = strings.TrimLeft(rest, ".")
		}
		if strings.Trim(word, "!?") == "" || word == "e.p." {
			continue
		}
		if r, ok := ParseResult(word); ok {
			end = r
			break
		}
		if g.Ply() == maxPlies {
			return nil, nil, errors.New("too many moves")
		}
		m, err := g.Position().ParseSAN(word)
		if err == nil {
			err = g.push(m)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("move %d: %w", g.Position().Fullmove, err)
		}
	}
	if depth > 0 {
		return nil, nil, errors.New("a variation does not end")
	}
	if r, _ := ParseResult(tags.Get("Result")); r == InProgress {
		tags.Set("Result", end.String())
	}
	return g, tags, nil
}

// parseTag reads [Name "value"] at the start of s, and returns what follows it.
func parseTag(s string) (Tag, string, error) {
	bad := func() (Tag, string, error) {
		line, _, _ := strings.Cut(s, "\n")
		return Tag{}, "", fmt.Errorf("the tag %s", quote(line))
	}
	const blank = " \t\r\n"
	open := strings.IndexByte(s, '"')
	if open < 0 {
		return bad()
	}
	name := strings.Trim(s[1:open], blank)
	if !validTagName(name) {
		return bad()
	}
	var v strings.Builder
	for i := open + 1; i < len(s); i++ {
		switch c := s[i]; c {
		case '\n':
			return bad()
		case '\\':
			if i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
				i++
			}
			v.WriteByte(s[i])
		case '"':
			rest := strings.TrimLeft(s[i+1:], blank)
			if rest == "" || rest[0] != ']' {
				return bad()
			}
			return Tag{name, v.String()}, rest[1:], nil
		default:
			v.WriteByte(c)
		}
	}
	return bad()
}
