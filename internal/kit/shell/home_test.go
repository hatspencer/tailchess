package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

func TestThePageIsExactlyItsSize(t *testing.T) {
	hero := Hero{Title: "TAILCHESS", Short: "MT", Tagline: "the example", Verdict: "● ready", Facts: []string{"3 widgets"}, Meta: "tchess dev"}
	cards := []Card{{Title: "A", Lines: []string{"a"}}, {Title: "B", Lines: []string{"b", "b"}}, {Title: "LOG", Lines: []string{"1", "2", "3"}, Fill: true}}
	for _, size := range [][2]int{{200, 60}, {160, 40}, {100, 30}, {70, 20}, {50, 10}, {30, 4}} {
		rows := Page(hero, cards, size[0], size[1], 3*time.Second, true)
		if len(rows) != size[1] {
			t.Fatalf("%dx%d: %d rows", size[0], size[1], len(rows))
		}
		for i, r := range rows {
			if w := ansi.StringWidth(r); w != size[0] {
				t.Fatalf("%dx%d: row %d is %d wide", size[0], size[1], i, w)
			}
		}
	}
}

func TestThePageCarriesTheHeroAndTheCards(t *testing.T) {
	hero := Hero{Title: "TAILCHESS", Tagline: "the example", Verdict: "● all green", Facts: []string{"3 widgets"}, Meta: "tchess dev"}
	cards := []Card{{Title: "WIDGETS", Lines: []string{"alpha"}}, {Title: "LOG", Lines: []string{"old", "new"}, Fill: true}}
	out := ansi.Strip(strings.Join(Page(hero, cards, 160, 40, 0, false), "\n"))
	for _, want := range []string{spaced("TAILCHESS"), "the example", "● all green", "3 widgets", "tchess dev", "WIDGETS", "LOG", "new"} {
		if !strings.Contains(out, want) {
			t.Fatalf("page lacks %q:\n%s", want, out)
		}
	}
}

func TestAFillCardShowsItsLastLines(t *testing.T) {
	var lines []string
	for i := 0; i < 50; i++ {
		lines = append(lines, "line"+string(rune('a'+i%26))+strings.Repeat("x", i/26))
	}
	out := ansi.Strip(strings.Join(Box(Card{Title: "T", Lines: lines, Fill: true}, 40, 6, 0, false, 0), "\n"))
	if !strings.Contains(out, lines[49]) || strings.Contains(out, lines[0]) {
		t.Fatalf("fill card should show the tail:\n%s", out)
	}
}

func TestTheHeaderIsTheBoxMarkWithTheFacts(t *testing.T) {
	rows := Header("TAILCHESS", "MT", 160, []string{"one", "two", "three"}, 0, false, false)
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, want := range []string{"one", "two", "three"} {
		r := ansi.Strip(rows[i])
		if !strings.HasPrefix(r, Mark("TAILCHESS")[i]) || !strings.HasSuffix(r, want) {
			t.Fatalf("row %d: %q", i, r)
		}
	}
	narrow := ansi.Strip(Header("TAILCHESS", "MT", 50, nil, 0, false, false)[0])
	if narrow != Mark("MT")[0] {
		t.Fatalf("a narrow header takes the short mark: %q", narrow)
	}
}

func TestTheBoxBrandIsTheMarkTwoCellsIn(t *testing.T) {
	b := ui.BoxBrand("WIDGETS", "WG", "an example")
	if len(b.Wordmark) != 3 || b.Wordmark[0] != "  "+Mark("WIDGETS")[0] || b.WordmarkSmall[2] != "  "+Mark("WG")[2] {
		t.Fatalf("brand: %q %q", b.Wordmark, b.WordmarkSmall)
	}
	if b.Strip != "" || len(b.Slogans) != 0 || b.Tagline != "an example" {
		t.Fatalf("the box brand carries no strip or slogan: %+v", b)
	}
}
