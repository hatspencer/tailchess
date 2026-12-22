package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/prompt"
)

var widgets = []string{"alpha", "beta", "gamma", "gadget"}

func press(m tea.Model, keys ...tea.KeyPressMsg) tea.Model {
	for _, k := range keys {
		m, _ = m.Update(k)
	}
	return m
}

var (
	keyDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	keyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	keyEnd   = tea.KeyPressMsg{Code: tea.KeyEnd}
)

func runes(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: rune(s[0]), Text: s} }

func TestChooserMovesAndClamps(t *testing.T) {
	c := press(NewChooser("Pick", widgets, 0), keyUp, keyDown, keyDown, runes("j"), keyDown, keyDown).(Chooser)
	if c.Cursor != 3 {
		t.Fatalf("cursor %d, want clamped at 3", c.Cursor)
	}
	c = press(c, runes("k"), keyEnter).(Chooser)
	if !c.Done || c.Cursor != 2 {
		t.Fatalf("enter: %+v", c)
	}
	if got := ansi.Strip(c.View().Content); got != "Pick  gamma\n" {
		t.Errorf("summary %q", got)
	}
}

func TestChooserDigitAndCancel(t *testing.T) {
	if c := press(NewChooser("Pick", widgets, 0), runes("2")).(Chooser); !c.Done || c.Cursor != 1 {
		t.Errorf("digit: %+v", c)
	}
	if c := press(NewChooser("Pick", widgets, 0), runes("9")).(Chooser); c.Done {
		t.Errorf("a digit past the list chose something")
	}
	if c := press(NewChooser("Pick", widgets, 0), keyEsc).(Chooser); !c.Cancelled || c.Done {
		t.Errorf("esc: %+v", c)
	}
}

func TestChooserScrollsALongList(t *testing.T) {
	items := make([]string, 40)
	for i := range items {
		items[i] = "widget-" + string(rune('a'+i%26))
	}
	m, _ := NewChooser("Pick", items, 0).Update(tea.WindowSizeMsg{Width: 40, Height: 8})
	c := press(m, keyEnd).(Chooser)
	view := ansi.Strip(c.View().Content)
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if len(lines) != 7 || !strings.HasPrefix(lines[len(lines)-1], "40/40") {
		t.Fatalf("window:\n%s", view)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) >= 40 {
			t.Errorf("row reaches the edge: %q", l)
		}
	}
}

func TestConfirmerKeys(t *testing.T) {
	if c := press(NewConfirmer("Delete?", false), runes("y")).(Confirmer); !c.Done || !c.Yes {
		t.Errorf("y: %+v", c)
	}
	if c := press(NewConfirmer("Delete?", true), tea.KeyPressMsg{Code: tea.KeyRight}, keyEnter).(Confirmer); !c.Done || c.Yes {
		t.Errorf("toggle+enter: %+v", c)
	}
	if c := press(NewConfirmer("Delete?", true), keyEnter).(Confirmer); !c.Yes {
		t.Errorf("enter takes the default")
	}
	if c := press(NewConfirmer("Delete?", true), runes("q")).(Confirmer); !c.Cancelled {
		t.Errorf("q: %+v", c)
	}
	if v := ansi.Strip(NewConfirmer("Delete?", false).View().Content); !strings.Contains(v, "[No]") {
		t.Errorf("highlight lost without colour: %q", v)
	}
}

// The real program, headless: bytes in, a buffer out, no terminal touched.
func TestChooseRunsTheProgramHeadless(t *testing.T) {
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := Session{In: strings.NewReader("j\r"), Out: &out, TTY: true, Ctx: ctx}
	i, err := s.Choose("Pick a widget", widgets, 0)
	if err != nil || i != 1 {
		t.Fatalf("choose = %d, %v\n%q", i, err, out.String())
	}
	if !strings.Contains(ansi.Strip(out.String()), "Pick a widget  beta") {
		t.Errorf("no summary line left behind:\n%q", out.String())
	}
}

func TestConfirmRunsTheProgramHeadless(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := Session{In: strings.NewReader("y"), Out: &bytes.Buffer{}, TTY: true, Ctx: ctx}
	if ok, err := s.Confirm("Go?", false); err != nil || !ok {
		t.Fatalf("confirm = %v, %v", ok, err)
	}
	s = Session{In: strings.NewReader("\x1b"), Out: &bytes.Buffer{}, TTY: true, Ctx: ctx}
	if _, err := s.Confirm("Go?", true); !prompt.Cancelled(err) {
		t.Fatalf("esc = %v, want cancelled", err)
	}
}

func TestLineModeFallback(t *testing.T) {
	cases := map[string]int{"\n": 2, "2\n": 1, "gam\n": 2, "GADGET\n": 3, "alpha\n": 0}
	for in, want := range cases {
		var out bytes.Buffer
		s := Session{In: strings.NewReader(in), Out: &out}
		i, err := s.Choose("Pick a widget", widgets, 2)
		if err != nil || i != want {
			t.Errorf("%q: %d, %v, want %d", in, i, err, want)
		}
		if !strings.Contains(out.String(), "4  gadget") {
			t.Errorf("list not printed:\n%s", out.String())
		}
	}
	for _, in := range []string{"ga\n", "7\n", "zzz\n"} {
		if _, err := (Session{In: strings.NewReader(in), Out: &bytes.Buffer{}}).Choose("Pick", widgets, 0); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	if _, err := (Session{In: strings.NewReader(""), Out: &bytes.Buffer{}}).Choose("Pick", widgets, 0); !prompt.Cancelled(err) {
		t.Errorf("EOF = %v, want cancelled", err)
	}
	if ok, err := (Session{In: strings.NewReader("yes\n"), Out: &bytes.Buffer{}}).Confirm("Go?", false); err != nil || !ok {
		t.Errorf("confirm = %v, %v", ok, err)
	}
	if _, err := (Session{Out: &bytes.Buffer{}}).Choose("Pick", nil, 0); err != ErrNoChoices {
		t.Errorf("empty list = %v", err)
	}
}
