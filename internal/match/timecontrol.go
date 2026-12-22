// Package match is one game of chess between two seats: who sits where, the clocks, the
// offers, the chat and the spectators. This file is the time controls, which the host screen
// and the settings share with the room.
package match

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The modes a host picks from. ModeCustom takes any time in range; ModeUntimed has no clock.
const (
	ModeBullet    = "bullet"
	ModeBlitz     = "blitz"
	ModeRapid     = "rapid"
	ModeClassical = "classical"
	ModeUntimed   = "untimed"
	ModeCustom    = "custom"
)

// Modes lists the modes in the order a picker shows them.
var Modes = []string{ModeBullet, ModeBlitz, ModeRapid, ModeClassical, ModeUntimed, ModeCustom}

// The range of a custom time.
const (
	MinMinutes, MaxMinutes     = 1, 180
	MinIncrement, MaxIncrement = 0, 60
)

// presets are the times of each mode, the default first.
var presets = map[string][]string{
	ModeBullet:    {"1+0", "2+1"},
	ModeBlitz:     {"3+2", "3+0", "5+0", "5+3"},
	ModeRapid:     {"10+5", "10+0", "15+10"},
	ModeClassical: {"30+0", "30+20", "60+30"},
}

// Presets are the times a mode offers, the default first. Untimed and custom have none.
func Presets(mode string) []string { return presets[mode] }

// TimeControl is the clock of a game: each side starts with Initial and gains Increment
// after each of its moves. The zero value is an untimed game.
type TimeControl struct {
	Mode      string        `json:"mode"`
	Initial   time.Duration `json:"initial"`
	Increment time.Duration `json:"increment"`
}

// Timed says whether the game has a clock.
func (tc TimeControl) Timed() bool { return tc.Mode != ModeUntimed && tc.Initial > 0 }

// Clock is the time as "10+5", and "" for an untimed game.
func (tc TimeControl) Clock() string {
	if !tc.Timed() {
		return ""
	}
	return fmt.Sprintf("%d+%d", int(tc.Initial/time.Minute), int(tc.Increment/time.Second))
}

// String names the time control for a person: "rapid 10+5", "untimed".
func (tc TimeControl) String() string {
	if !tc.Timed() {
		return ModeUntimed
	}
	return tc.Mode + " " + tc.Clock()
}

// ParseClock reads "M+S": minutes and increment seconds, both within the custom range.
func ParseClock(s string) (minutes, increment int, err error) {
	m, i, ok := strings.Cut(s, "+")
	if !ok {
		return 0, 0, fmt.Errorf("time %q is not minutes+seconds, like 10+5", s)
	}
	minutes, err1 := strconv.Atoi(m)
	increment, err2 := strconv.Atoi(i)
	if err1 != nil || err2 != nil || strconv.Itoa(minutes) != m || strconv.Itoa(increment) != i {
		return 0, 0, fmt.Errorf("time %q is not minutes+seconds, like 10+5", s)
	}
	if minutes < MinMinutes || minutes > MaxMinutes {
		return 0, 0, fmt.Errorf("time %q: minutes go from %d to %d", s, MinMinutes, MaxMinutes)
	}
	if increment < MinIncrement || increment > MaxIncrement {
		return 0, 0, fmt.Errorf("time %q: the increment goes from %d to %d seconds", s, MinIncrement, MaxIncrement)
	}
	return minutes, increment, nil
}

// Resolve makes the time control of the settings mode and time. A time that is not one of
// the mode's presets gives the mode's default, so a mode changed alone still makes sense. An
// unknown mode is rapid.
func Resolve(mode, clock string) TimeControl {
	switch mode {
	case ModeUntimed:
		return TimeControl{Mode: ModeUntimed}
	case ModeCustom:
		m, i, err := ParseClock(clock)
		if err != nil {
			m, i = 10, 5
		}
		return TimeControl{Mode: ModeCustom, Initial: time.Duration(m) * time.Minute, Increment: time.Duration(i) * time.Second}
	}
	list := presets[mode]
	if list == nil {
		mode, list = ModeRapid, presets[ModeRapid]
	}
	pick := list[0]
	for _, p := range list {
		if p == clock {
			pick = p
		}
	}
	m, i, _ := ParseClock(pick)
	return TimeControl{Mode: mode, Initial: time.Duration(m) * time.Minute, Increment: time.Duration(i) * time.Second}
}
