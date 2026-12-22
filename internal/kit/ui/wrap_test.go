package ui

import (
	"reflect"
	"testing"
	"time"
)

func TestWrapWordsBreaksAtSpacesWithinTheWidth(t *testing.T) {
	got := WrapWords("remote: on live, off in the workflow · local agrees (on)", 20)
	want := []string{"remote: on live, off", "in the workflow ·", "local agrees (on)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

// A word longer than the width is kept whole: a host cut in two reads worse than one that
// runs past the edge.
func TestWrapWordsKeepsALongWordWhole(t *testing.T) {
	got := WrapWords("host a-very-long-host-name-for-wrapping.example.com answered", 10)
	if len(got) != 3 || got[1] != "a-very-long-host-name-for-wrapping.example.com" {
		t.Errorf("got %q", got)
	}
	if WrapWords("", 10) != nil {
		t.Error("empty text produced lines")
	}
}

// Off a terminal nothing is drawn and the frame is never asked for, so a caller's report is
// unchanged by having a board at all.
func TestLiveLoopIsInertOffATerminal(t *testing.T) {
	called := false
	stop := LiveLoop(3, func(time.Duration) []string {
		called = true
		return nil
	})
	stop()
	stop()
	if called {
		t.Error("a frame was drawn where no block can be redrawn")
	}
}
