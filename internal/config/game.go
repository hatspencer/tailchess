package config

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The values of the game's Enum keys, in the order a screen shows them. Do not change them at
// runtime.
var (
	Modes       = []string{"bullet", "blitz", "rapid", "classical", "untimed", "custom"}
	Formats     = []string{"single", "roundrobin", "knockout", "swiss"}
	Colors      = []string{"white", "black", "random"}
	BoardThemes = []string{"classic", "green", "blue", "midnight", "mono"}
	PieceStyles = []string{"auto", "pixel", "glyph", "letter"}
	BlockSets   = []string{"quadrant", "octant", "half"}
	FrameRates  = []string{"auto", "30", "20", "15"}
)

// MaxNameLen is the longest player name, in runes.
const MaxNameLen = 24

// The bounds of a time control: the minutes each side starts with, and the seconds a move adds.
const (
	MinMinutes, MaxMinutes     = 1, 180
	MinIncrement, MaxIncrement = 0, 60
)

func fixed(values []string) func() []string { return func() []string { return values } }

// validName accepts what is safe to draw on the opponent's terminal and fits beside the clock.
// Invisible formatting is refused with the control characters: a direction override in a name
// would reorder the text around it. A zero-width joiner is let through, since emoji use it.
func validName(v string) error {
	if utf8.RuneCountInString(v) > MaxNameLen {
		return fmt.Errorf("name is longer than %d characters", MaxNameLen)
	}
	if !utf8.ValidString(v) {
		return fmt.Errorf("name is not valid text")
	}
	for _, r := range v {
		if !unicode.IsGraphic(r) && r != '\u200d' {
			return fmt.Errorf("name contains a control or invisible character")
		}
	}
	return nil
}

func validTime(v string) error {
	_, _, err := ParseTime(v)
	return err
}

// ParseTime reads a time control written M+S: the minutes each side has, and the seconds each
// move adds. It checks the shape and the bounds. Whether a mode offers that time is a rule of
// the game, not of the settings file.
func ParseTime(v string) (minutes, increment int, err error) {
	m, s, _ := strings.Cut(v, "+")
	minutes, merr := strconv.Atoi(m)
	increment, serr := strconv.Atoi(s)
	// The round trip refuses what Atoi forgives: signs, and leading zeros.
	if merr != nil || serr != nil || fmt.Sprintf("%d+%d", minutes, increment) != v {
		return 0, 0, fmt.Errorf("time wants minutes+increment seconds, like 10+5, got %q", v)
	}
	if minutes < MinMinutes || minutes > MaxMinutes {
		return 0, 0, fmt.Errorf("time must have %d to %d minutes, got %d", MinMinutes, MaxMinutes, minutes)
	}
	if increment < MinIncrement || increment > MaxIncrement {
		return 0, 0, fmt.Errorf("time must have an increment of %d to %d seconds, got %d", MinIncrement, MaxIncrement, increment)
	}
	return minutes, increment, nil
}

// PlayerName is the name setting, "" when the name follows the Tailscale or system user.
func (c *Config) PlayerName() string { return c.Get("name") }

// Mode is the game mode a new game starts with, one of Modes.
func (c *Config) Mode() string { return c.Get("mode") }

// Time is the time setting, M+S. A mode other than custom may not offer it.
func (c *Config) Time() string { return c.Get("time") }

// Color is the host's side, one of Colors.
func (c *Config) Color() string { return c.Get("color") }

// BotLevel is the strength of the computer opponent, 1 to 8.
func (c *Config) BotLevel() int { return c.Int("bot_level") }

// Port is the TCP port a host listens on and the scan looks at.
func (c *Config) Port() int { return c.Int("port") }

// Autosave reports whether a host saves the game after every change.
func (c *Config) Autosave() bool { return c.Bool("autosave") }

// BoardTheme is the board's colours, one of BoardThemes.
func (c *Config) BoardTheme() string { return c.Get("board_theme") }

// Pieces is how the pieces are drawn, one of PieceStyles.
func (c *Config) Pieces() string { return c.Get("pieces") }

// Blocks is the characters that the board is drawn with, one of BlockSets.
func (c *Config) Blocks() string { return c.Get("blocks") }

// FPS is the most frames each second while pieces move, 0 when the screen decides it.
func (c *Config) FPS() int {
	n, _ := strconv.Atoi(c.Get("fps")) // "auto" is no number
	return n
}

// Sound reports whether the opponent's move rings the terminal bell.
func (c *Config) Sound() bool { return c.Bool("sound") }

// Splash reports whether the splash shows at start-up.
func (c *Config) Splash() bool { return c.Bool("splash") }

// Format is what a host starts: "single" for one game, or the kind of tournament.
func (c *Config) Format() string { return c.Get("format") }

// Rounds is the number of rounds of a swiss tournament, 0 when the players decide it.
func (c *Config) Rounds() int { return c.Int("rounds") }

// Bots is how many computer players fill a tournament.
func (c *Config) Bots() int { return c.Int("bots") }
