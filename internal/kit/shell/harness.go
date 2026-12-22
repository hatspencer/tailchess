package shell

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Harness drives a shell with no terminal: it types, presses keys, clicks and drags, runs what
// the shell returns the way Bubble Tea would, and shows the frame as plain text. It is how a
// tool built on the shell tests its shell, in an ordinary `go test`, with no pseudo-terminal
// and no timing guesswork:
//
//	h := shell.NewHarness(spec, 100, 30)
//	h.Run("hello world")           // type the line, press enter, wait until idle
//	if !strings.Contains(h.Frame(), "hello, world") { t.Fatal(h.Frame()) }
//	h.Run("wipe")                  // a command that Writes: the shell asks first
//	if h.Asking() == "" { t.Fatal("no question") }
//	h.Run("y")                     // the answer, typed on the prompt line
//	h.Drag(2, h.Row("hello"), 20, h.Row("hello"))
//	got := h.Copied()              // what reached the clipboard
//
// Every input method returns once the shell is idle: every command it returned has run, every
// job has ended, or a job is waiting on a question. A job that neither ends nor asks within
// Timeout leaves the harness where it was, and Err says so.
//
// The harness keeps no history file, never touches the clipboard (Copied records instead),
// runs Screen commands as ordinary jobs (there is no terminal to hand over), and has a clock of
// its own that moves only on Advance, so a frame is the same on every run. Commands with Run
// set run in this process exactly as they do in the real shell; commands without run this test
// binary as a child, which is seldom what a test wants: give them a Run.
type Harness struct {
	// Timeout bounds every wait for the shell to go idle. Default ten seconds.
	Timeout time.Duration

	m      *model
	msgs   chan tea.Msg
	mu     sync.Mutex
	inline int
	now    time.Time
	copied []string
	quit   bool
	err    error
}

// ErrNotIdle is the harness's error for a shell that did not go idle within Timeout.
var ErrNotIdle = errors.New("shell: still busy after the harness timeout")

// NewHarness opens a shell w by h with no terminal. Spec.History "" means none here, not the
// real history file.
func NewHarness(s Spec, w, h int) *Harness {
	if s.History == "" {
		s.History = "-"
	}
	hs := &Harness{Timeout: 10 * time.Second, msgs: make(chan tea.Msg, 1024),
		now: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)}
	m := newModel(s)
	m.headless = true
	m.w, m.h = w, h
	m.start = hs.now
	m.nowFn = func() time.Time { return hs.now }
	m.copy = func(text string) tea.Cmd {
		hs.copied = append(hs.copied, text)
		return nil
	}
	hs.m = m
	hs.run(m.Init())
	hs.settle()
	return hs
}

// Frame is the screen as plain text, one line per row, styling stripped.
func (h *Harness) Frame() string { return ansi.Strip(h.m.render()) }

// Styled is the screen with its escapes, as the terminal would receive it.
func (h *Harness) Styled() string { return h.m.render() }

// Row is the first row of the frame that contains text, or -1.
func (h *Harness) Row(text string) int {
	for i, r := range strings.Split(h.Frame(), "\n") {
		if strings.Contains(r, text) {
			return i
		}
	}
	return -1
}

// Col is the cell where text first starts on row y, or -1.
func (h *Harness) Col(y int, text string) int {
	rows := strings.Split(h.Frame(), "\n")
	if y < 0 || y >= len(rows) {
		return -1
	}
	i := strings.Index(rows[y], text)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(rows[y][:i])
}

// Transcript is the plain lines of the tab named name ("home" has none), or nil.
func (h *Harness) Transcript(name string) []string {
	i := h.m.indexOf(name)
	if i < 0 {
		return nil
	}
	var out []string
	for _, l := range h.m.tabs[i].all() {
		out = append(out, ansi.Strip(l))
	}
	return out
}

// Tab is the name of the tab in front.
func (h *Harness) Tab() string { return h.m.tabs[h.m.active].name }

// Line is the text on the prompt line being edited.
func (h *Harness) Line() string { return h.m.ed.Text() }

// Asking is the question on the prompt line, or "".
func (h *Harness) Asking() string {
	if q := h.m.asking(); q != nil {
		return q.question
	}
	return ""
}

// Copied is every text the shell put on the clipboard, oldest first.
func (h *Harness) Copied() []string { return append([]string(nil), h.copied...) }

// Quit reports whether the shell has quit.
func (h *Harness) Quit() bool { return h.quit }

// Err is the last time the shell did not go idle, or nil.
func (h *Harness) Err() error { return h.err }

// Type types text, one key per rune.
func (h *Harness) Type(text string) {
	for _, r := range text {
		h.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	h.settle()
}

// Paste pastes text the way a terminal with bracketed paste delivers it.
func (h *Harness) Paste(text string) { h.Send(tea.PasteMsg{Content: text}) }

// Press presses keys named as Bubble Tea names them: "enter", "tab", "shift+tab", "esc",
// "ctrl+c", "alt+1", "up", "pgup", "backspace", or a single character.
func (h *Harness) Press(keys ...string) {
	for _, k := range keys {
		h.update(KeyPress(k))
	}
	h.settle()
}

// Run types line and presses enter: a command line, or the answer to a question.
func (h *Harness) Run(line string) {
	for _, r := range line {
		h.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	h.Press("enter")
}

// Click presses and releases the left button at x, y, a moment after any earlier click so it
// is a single click.
func (h *Harness) Click(x, y int) {
	h.Advance(time.Second)
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.settle()
}

// DoubleClick is two clicks on one cell in quick succession: it selects the word there.
func (h *Harness) DoubleClick(x, y int) { h.clickN(x, y, 2) }

// TripleClick is three: it selects the line.
func (h *Harness) TripleClick(x, y int) { h.clickN(x, y, 3) }

func (h *Harness) clickN(x, y, n int) {
	h.Advance(time.Second)
	for i := 0; i < n; i++ {
		h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		h.update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		h.Advance(50 * time.Millisecond)
	}
	h.settle()
}

// Drag presses at x0, y0, moves to x1, y1 and lets go: a selection, copied on release.
func (h *Harness) Drag(x0, y0, x1, y1 int) {
	h.Advance(time.Second)
	h.update(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
	h.update(tea.MouseMotionMsg{X: x1, Y: y1, Button: tea.MouseLeft})
	h.update(tea.MouseReleaseMsg{X: x1, Y: y1, Button: tea.MouseLeft})
	h.settle()
}

// Wheel scrolls n notches: positive back into the transcript, negative forward.
func (h *Harness) Wheel(n int) {
	b := tea.MouseWheelUp
	if n < 0 {
		b, n = tea.MouseWheelDown, -n
	}
	for i := 0; i < n; i++ {
		h.update(tea.MouseWheelMsg{Button: b})
	}
	h.settle()
}

// Resize changes the terminal's size.
func (h *Harness) Resize(w, hh int) { h.Send(tea.WindowSizeMsg{Width: w, Height: hh}) }

// Advance moves the harness's clock.
func (h *Harness) Advance(d time.Duration) { h.now = h.now.Add(d) }

// Send delivers any message, as Bubble Tea would, and waits until idle.
func (h *Harness) Send(msg tea.Msg) {
	h.update(msg)
	h.settle()
}

// Settle waits until the shell is idle, as every input method already does: for a job started
// some other way, or one that is expected to end on its own.
func (h *Harness) Settle() error {
	h.settle()
	return h.err
}

// KeyPress is the key press Bubble Tea delivers for a key named as Keystroke names it.
func KeyPress(name string) tea.KeyPressMsg {
	var mod tea.KeyMod
	parts := strings.Split(name, "+")
	if name == "+" || strings.HasSuffix(name, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			mod |= tea.ModCtrl
		case "alt":
			mod |= tea.ModAlt
		case "shift":
			mod |= tea.ModShift
		case "meta":
			mod |= tea.ModMeta
		case "super":
			mod |= tea.ModSuper
		}
	}
	last := parts[len(parts)-1]
	named := map[string]rune{
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEscape, "backspace": tea.KeyBackspace,
		"delete": tea.KeyDelete, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft,
		"right": tea.KeyRight, "home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp,
		"pgdown": tea.KeyPgDown, "space": tea.KeySpace, "insert": tea.KeyInsert,
	}
	if code, ok := named[last]; ok {
		k := tea.KeyPressMsg{Code: code, Mod: mod}
		if code == tea.KeySpace && mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			k.Text = " "
		}
		return k
	}
	r, _ := utf8.DecodeRuneInString(last)
	k := tea.KeyPressMsg{Code: r, Mod: mod}
	if mod&(tea.ModCtrl|tea.ModAlt|tea.ModMeta|tea.ModSuper) == 0 {
		k.Text = string(r)
		if mod&tea.ModShift != 0 {
			k.Text = string(unicode.ToUpper(r))
		}
	}
	return k
}

// update hands one message to the model and starts what it returns.
func (h *Harness) update(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			h.run(c)
		}
	case tea.QuitMsg:
		h.quit = true
	default:
		if seq, ok := sequence(msg); ok {
			h.runSequence(seq)
			return
		}
		_, cmd := h.m.Update(msg)
		// Bubble Tea draws after every update, and the mouse finds things where the last
		// frame put them; drawing here keeps that true.
		h.m.render()
		h.run(cmd)
	}
}

// cmdType is tea.Cmd, for recognising tea.Sequence's message, whose type is unexported.
var cmdType = reflect.TypeOf((tea.Cmd)(nil))

// sequence unpacks what tea.Sequence returns: a slice of commands that is not a BatchMsg.
func sequence(msg tea.Msg) ([]tea.Cmd, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice || v.Type().Elem() != cmdType {
		return nil, false
	}
	out := make([]tea.Cmd, v.Len())
	for i := range out {
		out[i], _ = v.Index(i).Interface().(tea.Cmd)
	}
	return out, true
}

// runSequence runs commands one after another on one goroutine, as Bubble Tea does for
// tea.Sequence: each command starts once the one before it has returned, and their messages
// arrive in that order.
func (h *Harness) runSequence(cmds []tea.Cmd) {
	h.mu.Lock()
	h.inline++
	h.mu.Unlock()
	go func() {
		for _, c := range cmds {
			if c == nil {
				continue
			}
			msg := c()
			h.mu.Lock()
			h.inline++
			h.mu.Unlock()
			h.msgs <- msg
		}
		// The sequence's own count, taken back by an empty message.
		h.msgs <- nil
	}()
}

// run starts a command on a goroutine, as Bubble Tea does; its message comes back through msgs.
func (h *Harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	h.mu.Lock()
	h.inline++
	h.mu.Unlock()
	go func() { h.msgs <- cmd() }()
}

func (h *Harness) take(msg tea.Msg) {
	h.mu.Lock()
	h.inline--
	h.mu.Unlock()
	h.update(msg)
}

func (h *Harness) busy() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inline > 0
}

// settle runs messages until nothing is outstanding, or a question waits and nothing more has
// arrived for a moment, or Timeout passes.
func (h *Harness) settle() {
	h.err = nil
	deadline := time.Now().Add(h.Timeout)
	for {
		select {
		case msg := <-h.msgs:
			h.take(msg)
			continue
		default:
		}
		if !h.busy() || h.quit {
			return
		}
		wait := time.Until(deadline)
		if h.m.asking() != nil {
			wait = min(wait, 50*time.Millisecond)
		}
		if wait <= 0 {
			h.err = ErrNotIdle
			return
		}
		select {
		case msg := <-h.msgs:
			h.take(msg)
		case <-time.After(wait):
			if h.m.asking() == nil {
				h.err = ErrNotIdle
			}
			return
		}
	}
}
