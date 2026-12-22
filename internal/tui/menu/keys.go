package menu

// KeyRow is one key of the game: when it works, the keys and what they do.
type KeyRow struct {
	Group, Keys, Does string
}

// GameKeys are the keys of the game screen, a group's rows together. The Keys screen shows
// them, and the game screen implements them.
var GameKeys = []KeyRow{
	{"moving", "↑↓←→ h j k l", "move the cursor"},
	{"moving", "enter space", "pick up a piece, and drop it"},
	{"moving", "mouse", "click or drag a piece to its square"},
	{"moving", "e4 Nf3 O-O", "type a move, then enter"},
	{"moving", "esc", "put the piece back, or clear the typed move"},
	{"game", "d", "offer a draw, or accept the offer"},
	{"game", "u", "ask to take the last move back"},
	{"game", "R", "resign; asks first"},
	{"game", "n", "rematch, when the game is over"},
	{"board", "f", "turn the board round"},
	{"board", "[ ]", "step back and forward through the moves"},
	{"board", "\\", "back to the live position"},
	{"board", "c", "copy the game as PGN"},
	{"chat", "tab", "write in the chat; enter sends, esc leaves"},
	{"screen", "?", "help"},
	{"screen", "q", "leave; asks first while you play"},
}

// LobbyKeys are the keys of a tournament: of its lobby, and of a game watched from there. The
// Keys screen shows them under GameKeys.
var LobbyKeys = []KeyRow{
	{"lobby", "s", "start the tournament, as its host"},
	{"lobby", "r", "ready for the next round"},
	{"lobby", "↑↓ enter", "pick a game, and watch it"},
	{"lobby", "esc", "from a game back to the lobby"},
	{"lobby", "tab", "write to everybody in the lobby"},
	{"lobby", "q", "leave the tournament"},
}

// menuKeys are the keys of the launcher, which ? shows.
var menuKeys = []KeyRow{
	{"everywhere", "↑↓ j k tab", "move, or scroll"},
	{"everywhere", "enter space", "choose"},
	{"everywhere", "mouse", "click a row, or turn the wheel"},
	{"everywhere", "esc q", "back; quit from the menu"},
	{"everywhere", "ctrl+c ctrl+z", "quit; suspend to the shell"},
	{"everywhere", "u", "update now, when a newer build waits"},
	{"settings", "←→ h l", "change a choice, a switch or a level"},
	{"settings", "enter", "type a name, a port or a time"},
	{"host", "y", "copy the command that friends type"},
	{"join", "s", "watch, and leave the seat free"},
	{"join", "a", "type an address: host, host:port or IP"},
	{"join", "r", "look again now"},
	{"saved games", "h", "play the best moves of a game"},
	{"saved games", "x", "delete a game; asks first"},
	{"changelog, doctor", "r", "read or check again"},
}
