package ui

import "testing"

// The shape a config diff produces most often: two long values differing in one digit.
func TestDiffSpanFindsTheOneRunThatDiffers(t *testing.T) {
	start, endA, endB := DiffSpan("widgets-node02.example.com", "widgets-node01.example.com")
	if start != 13 || endA != 14 || endB != 14 {
		t.Fatalf("span = (%d, %d, %d), want the single digit at 13", start, endA, endB)
	}

	// Nothing in common at the front: both sides differ from the start. The trailing "e"
	// they share is correctly outside the span, so "tru" and "fals" are what gets styled.
	start, endA, endB = DiffSpan("true", "false")
	if start != 0 || endA != 3 || endB != 4 {
		t.Errorf("span = (%d, %d, %d), want tru against fals", start, endA, endB)
	}

	// One side a prefix of the other: the span is the extra tail, and it must not be
	// reported as starting past the end of the shorter string.
	start, endA, endB = DiffSpan("host", "host:8080")
	if start != 4 || endA != 4 || endB != 9 {
		t.Errorf("span = (%d, %d, %d), want an empty span on A and the port on B", start, endA, endB)
	}

	if start, endA, endB := DiffSpan("same", "same"); start != 4 || endA != 4 || endB != 4 {
		t.Errorf("identical values gave span (%d, %d, %d), want an empty one", start, endA, endB)
	}
}

// Truncating at the end removes the difference, which is the only part worth showing. The
// window has to follow the span instead.
func TestWindowKeepsTheDifferenceVisible(t *testing.T) {
	const live = "postgres://a-very-long-hostname.example.internal:5432/widgets_integration"
	const want = "postgres://a-very-long-hostname.example.internal:5432/widgets_retired"
	start, endLive, _ := DiffSpan(live, want)

	got, s, e := Window(live, start, endLive, 30)
	if n := len([]rune(got)); n > 30 {
		t.Fatalf("window is %d runes, want at most 30: %q", n, got)
	}
	if span := string([]rune(got)[s:e]); span != string([]rune(live)[start:endLive]) {
		t.Errorf("the window shows %q of the difference, want all of %q (window %q)",
			span, string([]rune(live)[start:endLive]), got)
	}
	if got[:3] != "..." {
		t.Errorf("window %q should be marked as cut at the head", got)
	}

	// A value that fits is returned untouched, with its span unmoved.
	if got, s, e := Window("short", 1, 2, 30); got != "short" || s != 1 || e != 2 {
		t.Errorf("Window on a short value = (%q, %d, %d), want it unchanged", got, s, e)
	}
}

func TestHighlightPairStylesOnlyTheDifference(t *testing.T) {
	InitColor(false) // no colour: the styling must be absent, not garbled
	defer InitColor(false)

	a, b := HighlightPair("widgets-node02.example.com", "widgets-node01.example.com", 40)
	if a != "widgets-node02.example.com" || b != "widgets-node01.example.com" {
		t.Errorf("with colour off the values must be plain, got %q and %q", a, b)
	}
}

// The end of a path is the key and its block; the start is a prefix half the table shares.
func TestEllipsizeKeepsTheEndOfAPath(t *testing.T) {
	const path = "service.messageBridgeOptions.globals.env"
	got := Ellipsize(path, 20)
	if len([]rune(got)) != 20 {
		t.Fatalf("Ellipsize gave %d runes, want 20: %q", len([]rune(got)), got)
	}
	if got[len(got)-len("globals.env"):] != "globals.env" {
		t.Errorf("Ellipsize(%q) = %q, want the tail kept", path, got)
	}
	if got := Ellipsize("short.path", 20); got != "short.path" {
		t.Errorf("a path that fits must be untouched, got %q", got)
	}
}

func TestIsDigestRecognisesTheRedactedForm(t *testing.T) {
	if !IsDigest("sha256:239d6dc0230bbf8a") {
		t.Error("a rendered digest was not recognised, so two hashes would be diff-highlighted")
	}
	if IsDigest("widgets-node02.example.com") {
		t.Error("a hostname was taken for a digest")
	}
}
