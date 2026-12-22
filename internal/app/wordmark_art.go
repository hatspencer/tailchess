package app

// WordmarkArt is the tool's own drawing of its name, for the wordmark style "art": unstyled
// rows of equal width. The name is a position on one rank of a chessboard: each letter is a
// piece on its own square, and a light square is a shade. The banner shows all rows.
//
// internal/splash draws the same rank in colour, and its test compares the two. When the test
// fails, its message has the rows to put here.
var WordmarkArt = []string{
	"▗▄░▄░▄▖  ▗█▖  ░░▄▄▄░░ ▄▄    ░▗▄▄▄▄░▗▄▖ ▗▄▖░▄▄▄▄▄░ ▄▄▄▄▄ ░▄▄▄▄▄░",
	"▝▀███▀▘ ▗█▀█▖ ░░▜█▛░░ ██    ▗█▛░░░░▐█▙▄▟█▌░██▄▄▖░▝█▙▄▄▄ ▝█▙▄▄▄░",
	"░▗███▖░▗█▛▀▜█▖░░▟█▙░░ ██▄▄▖ ▝██▄▄▄░▐█▛▀▜█▌░██▄▄▄░ ▄▄▄▟█▌░▄▄▄▟█▌",
	"░▝▀▀▀▘░▝▀▘ ▝▀▘░▀▀▀▀▀░▝▀▀▀▀▀ ░▝▀▀▀▀░▝▀▘ ▝▀▘▝▀▀▀▀▀▘ ▀▀▀▀▀ ░▀▀▀▀▀░",
}
