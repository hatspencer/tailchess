// Command boardshot prints frames of the board, to look at a change to its drawing without a
// game around it. It is a development tool and no part of tchess.
//
//	TCHESS_FORCE_COLOR=1 TCHESS_COLOR_PROFILE=truecolor \
//	  go run ./internal/board/boardshot -scene capture -at 200,300,400 -w 80 -h 41
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

func main() {
	w := flag.Int("w", 82, "width in cells")
	h := flag.Int("h", 41, "height in cells")
	theme := flag.String("theme", "classic", strings.Join(board.Themes(), ", "))
	style := flag.String("style", "auto", strings.Join(board.Styles(), ", "))
	blocks := flag.String("blocks", "quadrant", strings.Join(board.BlockSets(), ", "))
	scene := flag.String("scene", "start", "start, marks, move, capture, castle, promote, mate")
	at := flag.String("at", "0", "instants in milliseconds, comma-separated")
	flip := flag.Bool("flip", false, "Black at the bottom")
	flag.Parse()
	tool.Set(tool.Identity{Name: "tchess", EnvPrefix: "TCHESS"})
	ui.InitColor(false)

	s := scenes(*scene)
	s.Theme, s.Style, s.Blocks, s.Flip = board.Theme(*theme), board.Style(*style), board.Blocks(*blocks), *flip
	for _, f := range strings.Split(*at, ",") {
		ms, err := strconv.Atoi(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, "boardshot:", err)
			os.Exit(2)
		}
		s.Now = time.Duration(ms) * time.Millisecond
		fmt.Println(strings.Join(board.Render(s, *w, *h), "\n"))
	}
}

// fen reads the first field of a FEN.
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
			t := chess.PieceType(strings.IndexRune(".PNBRQK", r&^0x20))
			b[chess.Sq(file, 7-i)] = chess.NewPiece(c, t)
			file++
		}
	}
	return b
}

func scenes(name string) board.Scene {
	play := func(before, after string, m chess.Move) board.Scene {
		s := board.NewScene(fen(after))
		s.LastMove = &m
		s.Anims = board.Animate(fen(before), fen(after), m, 0, 1)
		return s
	}
	switch name {
	case "marks":
		s := board.NewScene(fen("r1bqk2r/pppp1ppp/2n2n2/4p1N1/1bB1P3/2N5/PPPP1PPP/R1BQK2R"))
		s.LastMove = &chess.Move{From: chess.Sq(5, 2), To: chess.Sq(6, 4)}
		s.Selected, s.Cursor, s.Check = chess.Sq(6, 4), chess.Sq(5, 6), chess.Sq(4, 7)
		s.Targets = []board.Target{{Square: chess.Sq(5, 6), Capture: true}, {Square: chess.Sq(7, 6), Capture: true},
			{Square: chess.Sq(5, 2)}, {Square: chess.Sq(7, 2)}, {Square: chess.Sq(4, 5)}}
		return s
	case "move":
		return play("rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR", "rnbqkbnr/pppppppp/8/8/8/5N2/PPPPPPPP/RNBQKB1R",
			chess.Move{From: chess.Sq(6, 0), To: chess.Sq(5, 2)})
	case "capture":
		return play("rnbqkbnr/ppp1pppp/8/3p4/8/8/PPPPPPPP/RNBQKBNR", "rnbqkbnr/ppp1pppp/8/3Q4/8/8/PPPPPPPP/RNB1KBNR",
			chess.Move{From: chess.Sq(3, 0), To: chess.Sq(3, 4)})
	case "castle":
		return play("4k3/8/8/8/8/8/PPPPPPPP/R3K2R", "4k3/8/8/8/8/8/PPPPPPPP/R4RK1",
			chess.Move{From: chess.Sq(4, 0), To: chess.Sq(6, 0)})
	case "promote":
		return play("3nk3/4P3/8/8/8/8/8/4K3", "3Qk3/8/8/8/8/8/8/4K3",
			chess.Move{From: chess.Sq(4, 6), To: chess.Sq(3, 7), Promo: chess.Queen})
	case "mate":
		b := fen("rnb1kbnr/pppp1ppp/8/4p3/6Pq/5P2/PPPPP2P/RNBQKBNR")
		s := board.NewScene(b)
		s.LastMove = &chess.Move{From: chess.Sq(3, 7), To: chess.Sq(7, 3)}
		s.Mate, s.Won, s.Winner = chess.Sq(4, 0), true, chess.Black
		s.Anims = []board.Anim{board.Celebrate(b, chess.Black, 0)}
		return s
	}
	return board.NewScene(fen("rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR"))
}
