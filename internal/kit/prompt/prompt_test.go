package prompt

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// scripted is a Reader over the given lines, and the buffer its prompts go to.
func scripted(input string) (*Reader, *strings.Builder) {
	out := &strings.Builder{}
	return NewScripted(strings.NewReader(input), out), out
}

func TestYesNo(t *testing.T) {
	for _, c := range []struct {
		input string
		def   bool
		want  bool
	}{
		{"\n", true, true},
		{"\n", false, false},
		{"y\n", false, true},
		{"YES\n", false, true},
		{"n\n", true, false},
		{"No\n", true, false},
		// Anything unrecognised is a no, whatever the default: guessing is how a wizard
		// does something the user did not agree to.
		{"sure\n", true, false},
		{"yep\n", false, false},
	} {
		r, out := scripted(c.input)
		got, err := r.YesNo("Continue?", c.def)
		if err != nil || got != c.want {
			t.Errorf("YesNo(%q, def %v) = %v, %v; want %v", c.input, c.def, got, err, c.want)
		}
		hint := "[y/N]"
		if c.def {
			hint = "[Y/n]"
		}
		if !strings.Contains(out.String(), hint) {
			t.Errorf("the prompt does not show %s: %q", hint, out.String())
		}
	}
}

func TestAskTakesTheDefaultOnEnter(t *testing.T) {
	r, out := scripted("\n  beta  \n")
	if got, err := r.Ask("Name?", "alpha"); err != nil || got != "alpha" {
		t.Errorf("empty answer = %q, %v; want the default", got, err)
	}
	if !strings.Contains(out.String(), "[alpha]") {
		t.Errorf("the default is not shown: %q", out.String())
	}
	if got, err := r.Ask("Name?", "alpha"); err != nil || got != "beta" {
		t.Errorf("typed answer = %q, %v; want it trimmed", got, err)
	}
}

func TestAskReturnsALastLineWithoutANewline(t *testing.T) {
	r, _ := scripted("gamma")
	if got, err := r.Ask("Name?", ""); err != nil || got != "gamma" {
		t.Errorf("Ask = %q, %v", got, err)
	}
}

// A typed word is a decision: only the exact word passes, case included, and an empty line
// refuses rather than taking a default.
func TestGateNeedsTheExactWord(t *testing.T) {
	for _, c := range []struct {
		input string
		want  bool
	}{
		{"widgets\n", true},
		{"  widgets  \n", true},
		{"Widgets\n", false},
		{"y\n", false},
		{"\n", false},
		{"widget\n", false},
	} {
		r, out := scripted(c.input)
		got, err := r.Gate("Type the name to delete it:", "widgets")
		if err != nil || got != c.want {
			t.Errorf("Gate(%q) = %v, %v; want %v", c.input, got, err, c.want)
		}
		if !strings.Contains(out.String(), "(widgets)") {
			t.Errorf("the prompt does not name the word: %q", out.String())
		}
	}
}

func TestEndOfInputIsAborted(t *testing.T) {
	r, _ := scripted("")
	_, err := r.Ask("Name?", "x")
	if !errors.Is(err, ErrAborted) || !Cancelled(err) {
		t.Errorf("EOF = %v, want ErrAborted", err)
	}
	r, _ = scripted("")
	if _, err := r.YesNo("Continue?", true); !errors.Is(err, ErrAborted) {
		t.Errorf("EOF at a yes/no = %v, want ErrAborted, not the default", err)
	}
}

// A cancelled context abandons a read that would otherwise block for ever.
func TestCancelAbandonsAPendingQuestion(t *testing.T) {
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	r := NewScripted(pr, io.Discard).WithContext(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := r.Ask("Name?", "")
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrInterrupted) || !Cancelled(err) {
			t.Errorf("cancelled question = %v, want ErrInterrupted", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the question was not abandoned")
	}
}

// A secret on a non-terminal is read with echo, says so, and keeps the existing value on an
// empty answer without ever printing it.
func TestAskSecretOnANonTerminal(t *testing.T) {
	r, out := scripted("\nnew-secret\n")
	got, err := r.AskSecret("Token?", "old-secret")
	if err != nil || got != "old-secret" {
		t.Errorf("empty answer = %q, %v; want the kept value", got, err)
	}
	if strings.Contains(out.String(), "old-secret") {
		t.Errorf("the existing secret was printed: %q", out.String())
	}
	if !strings.Contains(out.String(), "(kept)") || !strings.Contains(out.String(), "not a terminal") {
		t.Errorf("the prompt does not say kept / not a terminal: %q", out.String())
	}
	if got, err := r.AskSecret("Token?", "old-secret"); err != nil || got != "new-secret" {
		t.Errorf("typed secret = %q, %v", got, err)
	}
}

func TestScriptedIsNeverInteractive(t *testing.T) {
	r, _ := scripted("")
	if r.Interactive() {
		t.Error("a scripted reader claims a terminal")
	}
}

func TestInterruptReaderSpotsCtrlC(t *testing.T) {
	ir := &interruptReader{r: strings.NewReader("ab\x03")}
	_, _ = io.ReadAll(ir)
	if !ir.interrupted {
		t.Error("Ctrl-C went past unnoticed")
	}
}
