package completion

import (
	"strings"
	"testing"
)

// A command summary containing an apostrophe would otherwise terminate the
// single-quoted fish string early and produce a script that fails to load.
func TestFishQuoteEscapes(t *testing.T) {
	got := fishQuote("the user's widget")
	if !strings.Contains(got, `\'`) {
		t.Errorf("fishQuote did not escape the apostrophe: %s", got)
	}
	if plain := fishQuote("no apostrophes here"); plain != "'no apostrophes here'" {
		t.Errorf("fishQuote(%q) = %q", "no apostrophes here", plain)
	}
}
