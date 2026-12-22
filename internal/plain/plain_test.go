package plain

import (
	"strings"
	"testing"
)

func TestLineIsPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"bob\x1b]52;c;ZWNobyBoaQ==\x07":            "bob",
		"wave\x1b[2J\x1b[1;1H 3":                   "wave 3",
		"one\nfake row\r\n  two":                   "one fake row two",
		"\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\": "link",
		"a\x00b\x7fc\u0085d":                       "a b c d",
		"\x1bP+q\x1b\\ok":                          "ok",
		"\x1b_hidden\x1b\\ok":                      "ok",
		"eve\u202egnp.exe\u2066\u200b":             "evegnp.exe",
		"one\u2028two":                             "one two",
		"👩\u200d🚀":                                 "👩\u200d🚀",
	} {
		if got := Line(in); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"  Ada  ":                               "Ada",
		"":                                      Anon,
		" \t\x1b[2J\n":                          Anon,
		"\u200d\u202e":                          Anon,
		"Ada\x1b]0;owned\x07 L":                 "Ada L",
		strings.Repeat("é", 30):                 strings.Repeat("é", MaxName),
		strings.Repeat("a", MaxName-1) + " bcd": strings.Repeat("a", MaxName-1),
	} {
		if got := Name(in); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChat(t *testing.T) {
	if got := Chat("good\nmove\x1b[1A"); got != "good move" {
		t.Errorf("Chat = %q", got)
	}
	if got := Chat("\x1b[2J \n"); got != "" {
		t.Errorf("an empty line became %q", got)
	}
	if got := Chat(strings.Repeat("♞", 300)); got != strings.Repeat("♞", MaxChat) {
		t.Errorf("not capped: %d bytes", len(got))
	}
}
