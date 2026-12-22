package ui

import (
	"bytes"
	"testing"
)

func TestRestoreOnPanicResetsThenRepanics(t *testing.T) {
	var out bytes.Buffer
	old := bgOut
	bgOut = &out
	defer func() { bgOut = old }()
	painted.Store(true)
	defer func() {
		if r := recover(); r != "boom" {
			t.Fatalf("panic not passed on: %v", r)
		}
		if painted.Load() || out.Len() == 0 {
			t.Fatalf("terminal not reset: painted=%v out=%q", painted.Load(), out.String())
		}
	}()
	func() {
		defer RestoreOnPanic()
		panic("boom")
	}()
}

func TestTypewriterWhileRaisesWorksPanicOnTheCaller(t *testing.T) {
	defer func() {
		if r := recover(); r != "work failed" {
			t.Fatalf("got %v", r)
		}
	}()
	p := New(&bytes.Buffer{})
	p.TypewriterWhile("line", func() { panic("work failed") })
}
