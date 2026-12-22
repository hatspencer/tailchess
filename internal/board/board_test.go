package board

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

func TestMain(m *testing.M) {
	flag.Parse()
	tool.Set(tool.Identity{Name: "tchess", EnvPrefix: "TCHESS"})
	os.Exit(m.Run())
}

// colour puts the process on a terminal of a depth: truecolor, 256, 16 or none.
func colour(t testing.TB, depth string) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv(ui.EnvForceColor, "1")
	t.Setenv(ui.EnvColorProfile, depth)
	t.Setenv(ui.EnvDarkBackground, "1")
	if depth == "none" {
		t.Setenv(ui.EnvForceColor, "")
		t.Setenv("NO_COLOR", "1")
	}
	ui.InitColor(false)
	if ui.ColorEnabled() == (depth == "none") {
		t.Fatalf("colour depth %s did not take", depth)
	}
}

func fen(f string) (b [64]chess.Piece) {
	for i, row := range strings.Split(f, "/") {
		file := 0
		for _, r := range row {
			if r >= '1' && r <= '8' {
				file += int(r - '0')
				continue
			}
			c := chess.White
			if r >= 'a' {
				c = chess.Black
			}
			b[chess.Sq(file, 7-i)] = chess.NewPiece(c, chess.PieceType(strings.IndexRune(".PNBRQK", r&^0x20)))
			file++
		}
	}
	return b
}

func sq(s string) chess.Square { return chess.Sq(int(s[0]-'a'), int(s[1]-'1')) }

func mv(s string) chess.Move { return chess.Move{From: sq(s[:2]), To: sq(s[2:])} }

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR"

// busy is a scene with every mark and every animation in it, 150 ms in.
func busy() Scene {
	before := fen("r2qk3/pP6/8/3p4/8/8/8/R3K2R")
	after := fen("Q2qk3/p7/8/3p4/8/8/8/R3K2R")
	m := chess.Move{From: sq("b7"), To: sq("a8"), Promo: chess.Queen}
	s := NewScene(after)
	s.LastMove, s.Cursor, s.Selected, s.Check, s.Mate = &m, sq("a1"), sq("e1"), sq("e8"), sq("e8")
	s.Won = true
	s.Targets = []Target{{Square: sq("d5"), Capture: true}, {Square: sq("h8")}}
	s.Anims = append(Animate(before, after, m, 0, 1), Celebrate(after, chess.White, 0))
	s.Now = 150 * time.Millisecond
	return s
}

func checkFrame(t *testing.T, what string, rows []string, w, h int) {
	t.Helper()
	if len(rows) != h {
		t.Fatalf("%s: %d rows, want %d", what, len(rows), h)
	}
	for y, r := range rows {
		if got := ansi.StringWidth(r); got != w {
			t.Fatalf("%s: row %d is %d cells, want %d: %q", what, y, got, w, r)
		}
		if strings.Contains(r, "\x1b") && r[strings.LastIndex(r, "\x1b"):][:3] != "\x1b[m" {
			t.Fatalf("%s: row %d ends with a colour set: %q", what, y, r)
		}
		if !ui.ColorEnabled() && strings.Contains(r, "\x1b") {
			t.Fatalf("%s: row %d has an escape without colour", what, y)
		}
	}
}

func TestFrameIsExactlyTheArea(t *testing.T) {
	for _, depth := range []string{"truecolor", "256", "16", "none"} {
		t.Run(depth, func(t *testing.T) {
			colour(t, depth)
			s := busy()
			for _, style := range Styles() {
				for _, theme := range append(Themes(), "no such theme") {
					s.Style, s.Theme = Style(style), Theme(theme)
					for w := 0; w <= 140; w += 1 + w/6 {
						for h := 0; h <= 70; h += 1 + h/4 {
							s.Flip, s.Coordinates, s.Blocks = w&1 == 0, h&1 == 0, Blocks(BlockSets()[(w+h)%3])
							checkFrame(t, fmt.Sprint(style, theme, w, "x", h), Render(s, w, h), w, h)
						}
					}
				}
			}
		})
	}
}

func TestSquareAtIsTheInverseOfRect(t *testing.T) {
	colour(t, "truecolor")
	s := NewScene(fen(startFEN))
	for _, size := range [][2]int{{17, 8}, {40, 20}, {50, 25}, {83, 42}, {130, 65}, {200, 80}} {
		for _, flip := range []bool{false, true} {
			s.Flip = flip
			l := s.Layout(size[0], size[1])
			if l.TooSmall {
				t.Fatalf("no board in %v", size)
			}
			area := 0
			for q := range chess.NoSquare {
				r := l.Rect(q)
				if r.X < 0 || r.Y < 0 || r.X+r.W > l.W || r.Y+r.H > l.H {
					t.Fatalf("%v outside %v: %+v", q, size, r)
				}
				for y := range r.H {
					for x := range r.W {
						area++
						if got, ok := l.SquareAt(r.X+x, r.Y+y); !ok || got != q {
							t.Fatalf("SquareAt in %v says %v %v", q, got, ok)
						}
					}
				}
			}
			hits := 0
			for y := -2; y < l.H+2; y++ {
				for x := -2; x < l.W+2; x++ {
					if _, ok := l.SquareAt(x, y); ok {
						hits++
					}
				}
			}
			if hits != area {
				t.Fatalf("%d cells hit, squares cover %d", hits, area)
			}
			bottomLeft, _ := l.SquareAt(l.X, l.Y+8*l.SqH-1)
			if want := map[bool]chess.Square{false: sq("a1"), true: sq("h8")}[flip]; bottomLeft != want {
				t.Fatalf("bottom left is %v, want %v", bottomLeft, want)
			}
		}
	}
	small := s.Layout(16, 8)
	if _, ok := small.SquareAt(3, 3); ok || !small.TooSmall || small.Rect(sq("a1")) != (Rect{}) {
		t.Fatal("a board that does not fit has squares")
	}
}

func TestFitTakesTheLargestSquare(t *testing.T) {
	colour(t, "truecolor")
	for _, n := range []int{8, 6, 5, 4, 3, 2, 1} {
		w, h := MinSize(n, true)
		if l := Fit(w, h, Auto, true); l.SqH != n || !l.Coords {
			t.Errorf("%dx%d: squares of %d rows, coords %v, want %d with coords", w, h, l.SqH, l.Coords, n)
		}
		w, h = MinSize(n, false)
		if l := Fit(w, h, Auto, true); l.SqH != n || l.Coords {
			t.Errorf("%dx%d: squares of %d rows, coords %v, want %d without", w, h, l.SqH, l.Coords, n)
		}
	}
}

func TestBoardWithoutColour(t *testing.T) {
	colour(t, "none")
	s := NewScene(fen(startFEN))
	want := `
8 r n·b q·k b·n r·
7 p·p p·p p·p p·p
6   ··  ··  ··  ··
5 ··  ··  ··  ··
4   ··  ··  ··  ··
3 ··  ··  ··  ··
2 P P·P P·P P·P P·
1 R·N B·Q K·B N·R
  a b c d e f g h`
	if got := frameText(s, 18, 9); got != want {
		t.Errorf("start position:\n%s\nwant:\n%s", got, want)
	}

	s = NewScene(fen("4k3/8/8/3p4/4N3/8/8/4K3"))
	m := mv("d2e4")
	s.LastMove, s.Selected, s.Cursor, s.Check = &m, sq("e4"), sq("a1"), sq("e8")
	s.Targets = []Target{{Square: sq("d5"), Capture: true}, {Square: sq("c3")}}
	s.Still = true
	want = `
8   ··  ··k!··  ··
7 ··  ··  ··  ··
6   ··  ··  ··  ··
5 ··  ··px··  ··
4   ··  ·(N)··  ··
3 ··  o·  ··  ··
2   ··  ·:  ··  ··
1[·]  ··  K·  ··
  a b c d e f g h`
	if got := frameText(s, 18, 9); got != want {
		t.Errorf("marks:\n%s\nwant:\n%s", got, want)
	}
	// With more room the brackets and the marks do not share a cell.
	big := frameText(s, 34, 17)
	for _, mark := range []string{"(N )", "(::)", " !! ", " xx ", "[··]", "·o··"} {
		if !strings.Contains(big, mark) {
			t.Errorf("no %q in\n%s", mark, big)
		}
	}
}

func frameText(s Scene, w, h int) string {
	var b strings.Builder
	for _, r := range Render(s, w, h) {
		b.WriteString("\n" + strings.TrimRight(ansi.Strip(r), " "))
	}
	return b.String()
}

func TestFrameIsAFunctionOfTheClock(t *testing.T) {
	for _, depth := range []string{"truecolor", "none"} {
		colour(t, depth)
		s := busy()
		seen := map[string]bool{}
		for ms := range 30 {
			s.Now = time.Duration(ms*50) * time.Millisecond
			a := Render(s, 82, 41)
			other := NewScene(fen(startFEN))
			Render(other, 60, 30) // what was drawn between must not matter
			if !slices.Equal(a, Render(s, 82, 41)) {
				t.Fatalf("%s: two frames at %v differ", depth, s.Now)
			}
			seen[strings.Join(a, "\n")] = true
		}
		if len(seen) < 15 {
			t.Errorf("%s: only %d different frames in 1.5 s", depth, len(seen))
		}
	}
}

func TestAnimationsEndInTheStillBoard(t *testing.T) {
	for _, depth := range []string{"truecolor", "none"} {
		colour(t, depth)
		s := busy()
		if !Active(s.Anims, 0) || !s.Moving() {
			t.Fatal("nothing moves at the start")
		}
		s.Now = 1799 * time.Millisecond
		if !Active(s.Anims, s.Now) {
			t.Fatal("the confetti ended early")
		}
		s.Now = 1800 * time.Millisecond
		if Active(s.Anims, s.Now) || s.Moving() || Prune(s.Anims, s.Now) != nil {
			t.Fatal("something still runs after 1.8 s")
		}
		ended := Render(s, 82, 41)
		s.Anims = nil
		if !slices.Equal(ended, Render(s, 82, 41)) {
			t.Error("an ended animation still shows")
		}
		// Without the parts that breathe for ever, that is also the still frame.
		s.Cursor, s.Check = chess.NoSquare, chess.NoSquare
		ended = Render(s, 82, 41)
		s = busy()
		s.Cursor, s.Check, s.Still = chess.NoSquare, chess.NoSquare, true
		if s.Moving() || s.Breathing() {
			t.Error("a still scene moves")
		}
		if !slices.Equal(ended, Render(s, 82, 41)) {
			t.Error("the last frame is not the still frame")
		}
	}
}

func TestBreathingLeavesOtherRowsAlone(t *testing.T) {
	colour(t, "truecolor")
	s := NewScene(fen(startFEN))
	s.Cursor = sq("e4")
	r := s.Layout(82, 41).Rect(s.Cursor)
	a := Render(s, 82, 41)
	s.Now = 700 * time.Millisecond
	changed := 0
	for y, row := range Render(s, 82, 41) {
		if row != a[y] {
			changed++
			if y < r.Y || y >= r.Y+r.H {
				t.Errorf("row %d changed, the cursor is in %+v", y, r)
			}
		}
	}
	if changed == 0 {
		t.Error("the cursor does not breathe")
	}
}

func TestAnimate(t *testing.T) {
	const now = time.Second
	wp, bp := chess.NewPiece(chess.White, chess.Pawn), chess.NewPiece(chess.Black, chess.Pawn)
	promo := mv("e7d8")
	promo.Promo = chess.Queen
	for _, c := range []struct {
		name, before, after string
		m                   chess.Move
		moves               []string // from and to of each MoveAnim
		captured            chess.Piece
		at                  string
		promotes            bool
	}{
		{name: "quiet", before: startFEN, after: "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR", m: mv("e2e4"), moves: []string{"e2e4"}},
		{name: "capture", before: "4k3/8/8/3p4/4P3/8/8/4K3", after: "4k3/8/8/3P4/8/8/8/4K3", m: mv("e4d5"),
			moves: []string{"e4d5"}, captured: bp, at: "d5"},
		{name: "en passant", before: "4k3/8/8/3pP3/8/8/8/4K3", after: "4k3/8/3P4/8/8/8/8/4K3", m: mv("e5d6"),
			moves: []string{"e5d6"}, captured: bp, at: "d5"},
		{name: "en passant by Black", before: "4k3/8/8/8/3Pp3/8/8/4K3", after: "4k3/8/8/8/8/3p4/8/4K3", m: mv("e4d3"),
			moves: []string{"e4d3"}, captured: wp, at: "d4"},
		{name: "castling short", before: "4k3/8/8/8/8/8/8/R3K2R", after: "4k3/8/8/8/8/8/8/R4RK1", m: mv("e1g1"), moves: []string{"e1g1", "h1f1"}},
		{name: "castling long", before: "r3k2r/8/8/8/8/8/8/4K3", after: "2kr3r/8/8/8/8/8/8/4K3", m: mv("e8c8"), moves: []string{"e8c8", "a8d8"}},
		{name: "promotion with capture", before: "3nk3/4P3/8/8/8/8/8/4K3", after: "3Qk3/8/8/8/8/8/8/4K3", m: promo,
			moves: []string{"e7d8"}, captured: chess.NewPiece(chess.Black, chess.Knight), at: "d8", promotes: true},
		{name: "no piece", before: "4k3/8/8/8/8/8/8/4K3", after: "4k3/8/8/8/8/8/8/4K3", m: mv("a2a3")},
	} {
		t.Run(c.name, func(t *testing.T) {
			var moves []string
			captured, at, promotes := chess.NoPiece, "", false
			before := fen(c.before)
			for _, a := range Animate(before, fen(c.after), c.m, now, 1) {
				if a.End() <= now || a.End() > now+2*time.Second {
					t.Errorf("%T ends at %v", a, a.End())
				}
				switch a := a.(type) {
				case MoveAnim:
					moves = append(moves, a.From.String()+a.To.String())
					if a.Piece != before[a.From] {
						t.Errorf("piece %v glides from %v", a.Piece, a.From)
					}
				case CaptureAnim:
					captured, at = a.Piece, a.At.String()
				case PromoteAnim:
					promotes = a.To == chess.NewPiece(chess.White, chess.Queen) && a.From == wp
				}
			}
			if !slices.Equal(moves, c.moves) || captured != c.captured || at != c.at || promotes != c.promotes {
				t.Errorf("moves %v, captured %v on %q, promotes %v", moves, captured, at, promotes)
			}
			colour(t, "none")
			if len(moves) == 0 {
				return
			}
			// While the piece is in the air the board shows what was there before.
			s := NewScene(fen(c.after))
			s.Anims, s.Now, s.Coordinates = Animate(before, fen(c.after), c.m, 0, 1), 0, false
			was := NewScene(before)
			was.Coordinates = false
			if got, want := frameText(s, 32, 16), frameText(was, 32, 16); got != want {
				t.Errorf("the first frame is not the board before the move:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestAnimateBackBeginsAndEndsOnTheBoards(t *testing.T) {
	colour(t, "none")
	with, without := fen("4k3/8/8/8/8/8/8/R4RK1"), fen("4k3/8/8/8/8/8/8/R3K2R")
	s := NewScene(without)
	s.Anims = AnimateBack(with, without, mv("e1g1"), 0, 1)
	if got, want := frameText(s, 34, 17), frameText(NewScene(with), 34, 17); got != want {
		t.Errorf("starts with\n%s", got)
	}
	s.Now = time.Second
	if got, want := frameText(s, 34, 17), frameText(NewScene(without), 34, 17); got != want {
		t.Errorf("ends with\n%s", got)
	}
}

func TestThenKeepsOnlyParticles(t *testing.T) {
	old := Animate(fen("4k3/8/8/3p4/4P3/8/8/4K3"), fen("4k3/8/8/3P4/8/8/8/4K3"), mv("e4d5"), 0, 1)
	next := []Anim{MoveAnim{Start: time.Second, Dur: time.Second}}
	if got := Then(old, next, 0); len(got) != 1 {
		t.Errorf("a capture that has not begun is kept: %v", got)
	}
	if got := Then(old, next, 150*time.Millisecond); len(got) != 2 {
		t.Errorf("the particles in the air are dropped: %v", got)
	}
}

// No player waits for an animation: a move is short at the full tempo, and a smaller tempo
// makes each part of it shorter by that factor.
func TestAnimationsAreShortAndFollowTheTempo(t *testing.T) {
	promo := mv("e7d8")
	promo.Promo = chess.Queen
	before, after := fen("3nk3/4P3/8/8/8/8/8/4K3"), fen("3Qk3/8/8/8/8/8/8/4K3")
	full := Animate(before, after, promo, 0, 1)
	for _, a := range full {
		limit := 500 * time.Millisecond
		if _, ok := a.(MoveAnim); ok {
			limit = 160 * time.Millisecond
		}
		if a.End() > limit {
			t.Errorf("%T ends at %v, the limit is %v", a, a.End(), limit)
		}
	}
	for _, m := range []string{"a1a2", "a1h8", "a1h1", "b1c3"} {
		a := Animate(fen("4k3/8/8/8/8/8/8/QN2K3"), fen("4k3/8/8/8/8/8/8/4K3"), mv(m), 0, 1)
		if d := a[0].End(); d < 100*time.Millisecond || d > 160*time.Millisecond {
			t.Errorf("%s glides for %v", m, d)
		}
	}
	const now = time.Second
	half, zero := Animate(before, after, promo, now, 0.5), Animate(before, after, promo, now, 0)
	for i, a := range Animate(before, after, promo, now, 1) {
		if got, want := half[i].End()-now, (a.End()-now)/2; got != want {
			t.Errorf("%T at half the tempo ends after %v, want %v", a, got, want)
		}
		if zero[i] != a {
			t.Errorf("%T at the zero tempo is %+v, want the full time %+v", a, zero[i], a)
		}
	}
	// The piece is on its way in the first frame: no slow start.
	g := full[0].(MoveAnim)
	if f := g.flight(g.Dur / 4); f.y-6 < 0.4 {
		t.Errorf("after a quarter of the glide the pawn is %.2f of the way", f.y-6)
	}
	s := NewScene(fen(startFEN))
	s.Selected, s.Targets = sq("e2"), []Target{{Square: sq("e3")}, {Square: sq("e4")}}
	s.Now = 130 * time.Millisecond
	if s.Moving() {
		t.Error("the targets still pop in after 130 ms")
	}
	s.Now, s.Tempo = 40*time.Millisecond, 0.25
	if s.Moving() {
		t.Error("the targets of a quarter tempo still pop in after 40 ms")
	}
}

func TestSquaresAndPiecesStayApartInEveryTheme(t *testing.T) {
	for _, depth := range []string{"truecolor", "256", "16"} {
		colour(t, depth)
		k := &inkwell{}
		k.use(ui.Profile())
		for _, theme := range Themes() {
			for _, lk := range []look{outlined, silhouette, characters} {
				p := k.palette(Theme(theme), lk, Quadrant)
				what := fmt.Sprint(depth, " ", theme, " ", lk)
				if k.nearest(p.square[0]) == k.nearest(p.square[1]) {
					t.Errorf("%s: the squares have one colour", what)
				}
				for _, c := range []col{p.last, p.selected, p.cursor, p.check, p.target} {
					for _, q := range p.square {
						if k.nearest(mix(q, c, 0.8)) == k.nearest(q) {
							t.Errorf("%s: a mark cannot be seen on a square", what)
						}
					}
				}
				for _, q := range p.square {
					if k.nearest(mix(q, p.last, 0.5)) == k.nearest(q) {
						t.Errorf("%s: the last move cannot be seen on a square", what)
					}
				}
				if depth != "16" && ui.Contrast(p.square[0].hex(), p.square[1].hex()) < 1.4 {
					t.Errorf("%s: the squares are too much alike", what)
				}
				for side := range p.piece {
					for _, q := range p.square {
						body, rim := p.piece[side][toneBody], p.piece[side][toneOutline]
						seen := func(c col) bool {
							return k.nearest(c) != k.nearest(q) &&
								(depth == "16" || ui.Contrast(c.hex(), q.hex()) >= 1.8)
						}
						if !seen(body) && (lk != outlined || !seen(rim)) {
							t.Errorf("%s: side %d cannot be seen on a square", what, side)
						}
					}
				}
			}
		}
	}
}

// Each piece is a drawing of its own at each size, as shares of tones that add up, and it stays
// inside its square.
func TestSpritesAreDrawings(t *testing.T) {
	for _, n := range spriteSizes {
		for _, rim := range []float64{0, 1} {
			for a := chess.Pawn; a <= chess.King; a++ {
				sa := spriteOf(shapeKey{a, n, rim, rim == 0})
				area := 0
				for i, p := range sa.part {
					sum := float32(0)
					for _, v := range p {
						if v < -0.001 {
							t.Fatalf("%d: %s has less than nothing of a tone in pixel %d: %v", n, a.Letter(), i, p)
						}
						sum += v
					}
					if sum < 0.999 || sum > 1.001 {
						t.Fatalf("%d: the tones of %s add up to %v in pixel %d", n, a.Letter(), sum, i)
					}
					if rim == 0 && p[toneOutline] > 0 {
						t.Fatalf("%d: %s has an outline", n, a.Letter())
					}
					if x, y := i%n, i/n; p[toneNone] < 0.5 {
						area++
						// Only the rim may reach the edge.
						if rim == 0 && (x == 0 || y == 0 || x == n-1) {
							t.Errorf("%d: %s touches the edge of its square", n, a.Letter())
						}
					}
				}
				if area < n*n/5 || area > n*n*4/5 {
					t.Errorf("%d: %s covers %d pixels", n, a.Letter(), area)
				}
				for b := a + 1; b <= chess.King; b++ {
					diff := float32(0)
					for i, p := range spriteOf(shapeKey{b, n, rim, rim == 0}).part {
						diff += max(p[toneNone]-sa.part[i][toneNone], sa.part[i][toneNone]-p[toneNone])
					}
					if diff < float32(n*n)/20 {
						t.Errorf("%d: %s and %s differ in %v pixels", n, a.Letter(), b.Letter(), diff)
					}
				}
			}
		}
		colour(t, "truecolor")
		checkFrame(t, "sprite", Sprite(chess.NewPiece(chess.White, chess.Queen), n/4, Classic, Quadrant, true), n/2, n/4)
		colour(t, "none")
		checkFrame(t, "letter", Sprite(chess.NewPiece(chess.White, chess.Queen), n/4, Classic, Quadrant, true), n/2, n/4)
	}
}

// On squares of two rows the character is in the middle of its square, and of the cursor frame.
func TestCharacterIsInTheMiddleOfItsSquare(t *testing.T) {
	colour(t, "truecolor")
	s := NewScene(fen(startFEN))
	s.Cursor = sq("e4")
	const w, h = 34, 19
	Render(s, w, h)
	l := s.Layout(w, h)
	for _, name := range []string{"a8", "h1", "e4"} {
		r := l.Rect(sq(name))
		x, y := cellW*(r.X+1), cellH*r.Y-cellH/2
		at := func(dx, dy int) col { return shared.px[(y+dy*cellH/2)*cellW*w+x+dx*cellW] }
		if at(0, 1) != at(0, 2) || at(1, 1) != at(0, 1) || at(0, 0) != at(0, 3) {
			t.Errorf("the square %s is not even around its character", name)
		}
		if framed := at(0, 0) != at(0, 1); framed != (name == "e4") {
			t.Errorf("the square %s has a frame: %v", name, framed)
		}
	}
	// Without a row above the board, the cursor on the top row fills its square.
	s.Cursor = sq("a8")
	Render(s, 34, 17)
	if x := cellW * s.Layout(34, 17).X; shared.px[x] != shared.px[x+1] || shared.px[x] == shared.px[x+8*cellW] {
		t.Error("the cursor does not fill a8")
	}
}

func TestCapturedAndGlyph(t *testing.T) {
	// White has promoted: two queens and seven pawns, one knight lost.
	got := Captured(fen("4k3/8/8/8/8/8/PPPPPPP1/RQBQKBNR"), chess.White)
	if len(got) != 1 || got[0] != chess.NewPiece(chess.White, chess.Knight) {
		t.Errorf("captured %v", got)
	}
	if got := Captured(fen(startFEN), chess.Black); got != nil {
		t.Errorf("captured at the start: %v", got)
	}
	for p := range chess.Piece(16) {
		if w := ansi.StringWidth(Glyph(p)); w != 1 {
			t.Errorf("glyph of %d is %d cells", p, w)
		}
	}
}

// The frame takes the room around the squares and their coordinates, and no size of a square
// changes for it.
func TestFrameGoesAroundTheBoard(t *testing.T) {
	colour(t, "truecolor")
	for _, n := range []int{8, 6, 5, 4, 3} {
		w, h := FrameSize(n)
		l := Fit(w, h, Auto, true)
		if !l.Frame || !l.Coords || l.SqH != n || l.Bounds() != (Rect{0, 0, w, h}) {
			t.Errorf("%dx%d: %+v", w, h, l)
		}
		if l := Fit(w-1, h, Auto, true); l.Frame {
			t.Errorf("%dx%d has a frame", w-1, h)
		}
		if l := Fit(w, h-1, Auto, true); l.Frame {
			t.Errorf("%dx%d has a frame", w, h-1)
		}
		s := NewScene(fen(startFEN))
		Render(s, w+4, h+2)
		wide := cellW * (w + 4)
		at := func(x, y int) col { return shared.px[y*wide+x] }
		b := s.Layout(w+4, h+2).Bounds()
		x0, y0, x1, y1 := cellW*b.X, cellH*b.Y, cellW*(b.X+b.W)-1, cellH*(b.Y+b.H)-1
		for _, c := range [][4]int{{x0, y0, x0 - 1, y0}, {x1, y0, x1 + 1, y0}, {x0, y1, x0, y1 + 1}, {x1, y1, x1 + 1, y1}} {
			if at(c[0], c[1]) == 0 || at(c[2], c[3]) != 0 {
				t.Errorf("%d: the frame does not end at %d, %d", n, c[0], c[1])
			}
		}
	}
	if w, h := FrameSize(2); Fit(w, h, Auto, true).Frame {
		t.Error("a board of characters has a frame")
	}
}

// With a palette no colour lies between two others, so a frame has only colours of the theme:
// no blend at an edge, no grain and no shadow.
func TestAPaletteGetsFlatColours(t *testing.T) {
	for _, depth := range []string{"256", "16"} {
		for _, theme := range Themes() {
			colour(t, depth)
			s := NewScene(fen(startFEN))
			s.Theme = Theme(theme)
			for _, n := range []int{8, 6, 5, 4, 3} {
				w, h := FrameSize(n)
				rows := Render(s, w, h)
				seen := map[col]bool{}
				for _, row := range rows {
					for _, c := range cells(row, w) {
						seen[toCol(c.Style.Bg)], seen[toCol(c.Style.Fg)] = true, true
					}
				}
				// Two squares, the tones of two sides, the frame with its two lines, the
				// coordinates and none.
				if len(seen) > 2+10+3+1+1 {
					t.Errorf("%s %s: %d colours at %d rows", depth, theme, len(seen), n)
				}
			}
		}
	}
}

// Each setting of the blocks gives a picture of its own, and an unknown name the default one.
func TestBlocksChangeThePicture(t *testing.T) {
	colour(t, "truecolor")
	s := NewScene(fen(startFEN))
	seen := map[string]string{}
	for _, b := range BlockSets() {
		s.Blocks = Blocks(b)
		frame := strings.Join(Render(s, 82, 41), "\n")
		if other, ok := seen[frame]; ok {
			t.Errorf("%s and %s draw the same", b, other)
		}
		seen[frame] = b
	}
	s.Blocks = "no such blocks"
	if got := seen[strings.Join(Render(s, 82, 41), "\n")]; got != string(Quadrant) {
		t.Errorf("an unknown name draws as %q", got)
	}
}

// BenchmarkFirstFrame is a frame of which no row was drawn before, and BenchmarkRasterise the
// work that the first frame of a size does once.
func BenchmarkFirstFrame(b *testing.B) {
	for _, blocks := range BlockSets() {
		b.Run(blocks, func(b *testing.B) {
			colour(b, "truecolor")
			s := NewScene(fen(startFEN))
			s.Blocks = Blocks(blocks)
			for b.Loop() {
				shared.last = drawn{}
				Render(s, 132, 66)
			}
		})
	}
}

func BenchmarkRasterise(b *testing.B) {
	for b.Loop() {
		for t := chess.Pawn; t <= chess.King; t++ {
			rasterise(shapeKey{t: t, n: 32, rim: 1})
		}
	}
}

func BenchmarkRender(b *testing.B) {
	for _, size := range [][2]int{{130, 65}, {82, 41}, {50, 25}} {
		for _, depth := range []string{"truecolor", "256"} {
			for _, moving := range []bool{false, true} {
				b.Run(fmt.Sprintf("%dx%d/%s/moving=%v", size[0], size[1], depth, moving), func(b *testing.B) {
					colour(b, depth)
					s := busy()
					if !moving {
						s = NewScene(fen(startFEN))
						s.Cursor = sq("e4")
					}
					b.ReportAllocs()
					for i := 0; b.Loop(); i++ {
						s.Now = time.Duration(i%75) * 33 * time.Millisecond
						Render(s, size[0], size[1])
					}
				})
			}
		}
	}
}
