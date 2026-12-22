//go:build linux || darwin

package pty

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/term"
)

// pair allocates a pseudo-terminal or skips: a sandbox or container without /dev/ptmx (or with
// no free pseudo-terminals) is the ordinary case a caller falls back to a pipe for, not a
// failure of this package.
func pair(t *testing.T) (master, slave *os.File) {
	t.Helper()
	m, s, err := Open()
	if err != nil {
		t.Skipf("no pseudo-terminal available here: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(); _ = s.Close() })
	return m, s
}

func TestTheSlaveIsATerminal(t *testing.T) {
	_, s := pair(t)
	if !term.IsTerminal(int(s.Fd())) {
		t.Fatal("the slave end is not a terminal, so a child would still turn its colour off")
	}
}

// A fresh pseudo-terminal reports 0x0; SetSize is what a child laying out for the width sees.
func TestSetSizeIsWhatTheChildSees(t *testing.T) {
	_, s := pair(t)
	if err := SetSize(s, Size{Rows: 30, Cols: 100}); err != nil {
		t.Fatal(err)
	}
	w, h, err := term.GetSize(int(s.Fd()))
	if err != nil || w != 100 || h != 30 {
		t.Fatalf("GetSize = %dx%d, %v; want 100x30", w, h, err)
	}
}

// What the child writes to the slave arrives on the master, through the line discipline (so a
// newline arrives as CRLF, which a reader must expect).
func TestWritesToTheSlaveArriveOnTheMaster(t *testing.T) {
	m, s := pair(t)
	if _, err := s.Write([]byte("hello \x1b[1mworld\x1b[0m\n")); err != nil {
		t.Fatal(err)
	}
	got := readUntil(t, m, "world")
	if !strings.Contains(got, "hello \x1b[1mworld\x1b[0m") || !strings.Contains(got, "\r\n") {
		t.Errorf("master read %q", got)
	}
}

func readUntil(t *testing.T, r *os.File, want string) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		p := make([]byte, 256)
		for !strings.Contains(buf.String(), want) {
			n, err := r.Read(p)
			buf.Write(p[:n])
			if err != nil {
				break
			}
		}
		got <- buf.String()
	}()
	select {
	case s := <-got:
		return s
	case <-time.After(3 * time.Second):
		t.Fatalf("nothing containing %q arrived", want)
		return ""
	}
}
