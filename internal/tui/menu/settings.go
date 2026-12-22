package menu

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/tailnet"
)

// The host screen, the computer screen and Settings draw each setting as the control of its
// kind, and save it the moment it changes:
//
//	on or off         a switch: ←→ enter space flip it
//	a few values      a picker: ←→ enter space step, round the ends
//	a small range     a slider: ←→ step, enter types a number
//	anything else     text, typed after enter
//
// The time is a picker of the mode's times whose enter types any other one, which makes the
// mode custom.

type control int

const (
	controlText control = iota
	controlSwitch
	controlPicker
	controlSlider
)

// setting is one row: a key of config.Keys, or keyOpponent.
type setting struct{ key, label, help string }

// keyOpponent is who takes the other seat of a hosted game. It is no key of the config file:
// it stays for the session, and the action carries it.
const keyOpponent = "opponent"

const (
	aFriend     = "a friend"
	theComputer = "the computer"
)

var (
	settingMode     = setting{"mode", "mode", "how fast the game is; custom takes any time"}
	settingTime     = setting{"time", "time", "minutes for each side + seconds for each move; enter types another"}
	settingColor    = setting{"color", "your colour", "the side you play"}
	settingOpponent = setting{keyOpponent, "opponent", "who takes the other seat; friends can watch either way"}
	settingLevel    = setting{"bot_level", "level", "strength of the computer: 1 is a beginner, 8 the strongest"}
	settingFormat   = setting{"format", "format", "one game, or a tournament for everybody who joins"}
	settingRounds   = setting{"rounds", "rounds", "rounds to play; auto takes what the number of players needs"}
	settingBots     = setting{"bots", "computers", "computer players that fill the field"}
	settingPort     = setting{"port", "port", "the port that games use; friends need the same one, or host:port"}
)

// settings are the rows of the screen, below its start row on the host and computer screens.
func (m *Model) settings() []setting {
	timed := m.cfg.Mode() != match.ModeUntimed
	switch m.screen {
	case screenHost:
		out := []setting{settingFormat, settingMode}
		if timed {
			out = append(out, settingTime)
		}
		if m.tournament() {
			if m.cfg.Format() == "swiss" {
				out = append(out, settingRounds)
			}
			return append(out, settingBots, settingLevel, settingPort)
		}
		out = append(out, settingColor, settingOpponent)
		if m.sess.bot {
			out = append(out, settingLevel)
		}
		return append(out, settingPort)
	case screenSolo:
		out := []setting{settingLevel, settingColor, settingMode}
		if timed {
			out = append(out, settingTime)
		}
		return out
	case screenSettings:
		return []setting{
			{"name", "name", "what the opponent sees; empty follows tailscale"},
			{"board_theme", "board", "the colours of the board"},
			{"pieces", "pieces", "how the pieces are drawn; auto takes what fits the terminal"},
			{"blocks", "blocks", "octant is the finest, for a terminal that has it; half is the coarsest"},
			{"sound", "sound", "ring the terminal bell when the opponent moves"},
			{"animations", "animations", "the splash, gliding pieces, captures, spinners"},
			{"fps", "frame rate", "frames each second while pieces move; auto follows the terminal"},
			{"splash", "splash", "the splash at start-up"},
			{"theme", "theme", "the colours of the menus"},
			settingPort,
			{"autosave", "autosave", "save a hosted game after every move, to continue it later"},
			{"autoupdate", "autoupdate", "install updates in the background; off only says so"},
		}
	}
	return nil
}

// pickedSetting is the setting picked, and false on a start row and on the other screens.
func (m *Model) pickedSetting() (setting, bool) {
	list, at := m.settings(), m.cur[m.screen]
	if m.screen != screenSettings {
		at--
	}
	if at < 0 || at >= len(list) {
		return setting{}, false
	}
	return list[at], true
}

func (m *Model) controlOf(s setting) control {
	if s.key == keyOpponent {
		return controlPicker
	}
	if s.key == "time" && m.cfg.Mode() != match.ModeCustom {
		return controlPicker
	}
	switch k, _ := config.Lookup(s.key); {
	case k.Type == config.Bool:
		return controlSwitch
	case k.Type == config.Enum:
		return controlPicker
	case k.Type == config.Int && k.Max > k.Min && k.Max-k.Min <= 20:
		return controlSlider
	}
	return controlText
}

// valueOf is the value in force.
func (m *Model) valueOf(s setting) string {
	switch s.key {
	case keyOpponent:
		if m.sess.bot {
			return theComputer
		}
		return aFriend
	case "mode":
		if m.fallsBack() {
			return match.ModeRapid
		}
	case "time":
		return m.timeControl().Clock()
	case "theme":
		if v := m.cfg.Get("theme"); v != "" {
			return v
		}
		return ui.DefaultTheme
	}
	return m.cfg.Get(s.key)
}

func (m *Model) timeControl() match.TimeControl {
	return match.Resolve(m.cfg.Mode(), m.cfg.Time())
}

// tournament says that a format is not one game.
func tournament(format string) bool { return format != "" && format != "single" }

func (m *Model) tournament() bool { return tournament(m.cfg.Format()) }

// fallsBack says that the host screen has a tournament without a clock. A tournament always has
// one, so it plays rapid.
func (m *Model) fallsBack() bool {
	return m.screen == screenHost && m.tournament() && m.cfg.Mode() == match.ModeUntimed
}

// hostControl is the time of a hosted game or tournament.
func (m *Model) hostControl() match.TimeControl {
	if m.tournament() && m.cfg.Mode() == match.ModeUntimed {
		return match.Resolve(match.ModeRapid, "")
	}
	return m.timeControl()
}

// formatName is a format in words.
func formatName(format string) string {
	switch format {
	case "", "single":
		return "single game"
	case "roundrobin":
		return "round robin"
	}
	return format
}

func (m *Model) choices(s setting) []string {
	switch s.key {
	case keyOpponent:
		return []string{aFriend, theComputer}
	case "time":
		return match.Presets(m.cfg.Mode())
	case "mode":
		if m.screen == screenHost && m.tournament() {
			return slices.DeleteFunc(slices.Clone(match.Modes), func(s string) bool { return s == match.ModeUntimed })
		}
		return match.Modes
	}
	if k, _ := config.Lookup(s.key); k.Values != nil {
		return k.Values()
	}
	return nil
}

func (m *Model) settingKey(name string) (tea.Model, tea.Cmd) {
	if name == "y" && m.screen == screenHost {
		if cmd, ok := m.joinCommand(); ok {
			m.say(false, "copied: %s", cmd)
			return m, copyText(cmd)
		}
		m.say(true, "only this machine can join until tailscale is up")
		return m, nil
	}
	s, ok := m.pickedSetting()
	if !ok {
		if name == "space" {
			return m.activate()
		}
		return m, nil
	}
	switch name {
	case "left", "h":
		m.step(s, -1)
	case "right", "l":
		m.step(s, 1)
	case "space":
		if m.controlOf(s) == controlText {
			return m.settingEnter(s)
		}
		m.step(s, 1)
	}
	return m, nil
}

// settingEnter is enter on a setting: the next value, or a field to type one.
func (m *Model) settingEnter(s setting) (tea.Model, tea.Cmd) {
	c := m.controlOf(s)
	if c == controlSwitch || (c == controlPicker && s.key != "time") {
		m.step(s, 1)
		return m, nil
	}
	limit := 64
	if s.key == "name" {
		limit = config.MaxNameLen
	}
	m.editing, m.input, m.notice = s.key, newInput(m.valueOf(s), limit), ""
	return m, nil
}

// step moves a setting one value on. At the end of a slider nothing changes, and nothing is
// written.
func (m *Model) step(s setting, dir int) {
	was := m.valueOf(s)
	switch m.controlOf(s) {
	case controlSwitch:
		next := "on"
		if on, _ := config.ParseBool(was); on {
			next = "off"
		}
		m.save(s, next)
	case controlSlider:
		k, _ := config.Lookup(s.key)
		if n := min(max(m.cfg.Int(s.key)+dir, k.Min), k.Max); strconv.Itoa(n) != was {
			m.save(s, strconv.Itoa(n))
		}
	case controlPicker:
		list := m.choices(s)
		if len(list) == 0 {
			return
		}
		at := slices.Index(list, was)
		if at < 0 && dir < 0 {
			at = 0
		}
		next := list[(at+dir+len(list))%len(list)]
		if s.key == keyOpponent {
			m.sess.bot, m.notice = next == theComputer, ""
			return
		}
		m.save(s, next)
	}
}

// saveTyped saves what was typed for a key, and reports false when it is refused, so the field
// stays open. A time that the mode does not have makes the mode custom.
func (m *Model) saveTyped(key, v string) bool {
	s := setting{key: key, label: key}
	for _, have := range m.settings() {
		if have.key == key {
			s = have
		}
	}
	if key != "time" || m.cfg.Mode() == match.ModeCustom || slices.Contains(match.Presets(m.cfg.Mode()), v) {
		return m.save(s, v)
	}
	if v = strings.ReplaceAll(v, " ", ""); v == "" {
		return true
	}
	if err := config.WriteAll(m.cfg.FilePath(), map[string]string{"mode": match.ModeCustom, "time": v}); err != nil {
		m.say(true, "%v", err)
		return false
	}
	m.reload()
	m.say(false, "saved mode = custom, time = %s", v)
	if m.cfg.Mode() != match.ModeCustom || m.cfg.Time() != v {
		m.say(true, "saved custom %s, but %s stays in force for this run", v, m.timeControl())
	}
	return true
}

// save writes one setting to the config file and puts it in force.
func (m *Model) save(s setting, raw string) bool {
	_, v, err := config.Set(m.cfg.FilePath(), s.key, raw)
	if err != nil {
		m.say(true, "%v", err)
		return false
	}
	m.reload()
	if v == "" {
		v = "nothing, the default applies"
	}
	m.say(false, "saved %s = %s", s.label, v)
	if by := m.override(s); by != "" {
		m.say(true, "saved %s = %s, but %s overrides it for this run", s.label, v, by)
	}
	switch s.key {
	case "theme":
		if name := m.cfg.Get("theme"); name != "" {
			_ = ui.SetTheme(name)
		} else {
			_ = ui.SetTheme(ui.DefaultTheme)
		}
	case app.AnimationSetting:
		ui.SetAnimate(app.Layout.Animation != app.AnimationNone && m.cfg.Bool(app.AnimationSetting))
	}
	return true
}

// override names the flag or the variable that holds a setting whatever the file says, or "".
func (m *Model) override(s setting) string {
	v := m.cfg.Value(s.key)
	if v.Source == config.FromEnv || v.Source == config.FromFlag {
		return v.Origin
	}
	return ""
}

// reload reads the settings again. The values of the command line stay in force.
func (m *Model) reload() {
	flags := map[string]string{}
	for _, v := range m.cfg.All() {
		if v.Source == config.FromFlag {
			flags[v.Key.Name] = v.Value
		}
	}
	m.cfg = config.Load(m.cfg.FilePath(), flags)
}

// playerName is the name that the opponent sees, and whether it was chosen.
func (m *Model) playerName() (name string, chosen bool) {
	if n := m.cfg.PlayerName(); n != "" {
		return n, true
	}
	self, _, _ := m.sess.tailnet()
	return tailnet.PlayerName(self), false
}

// controlView draws a setting's value as its control. Each state is text too, so it reads
// with colour off.
func (m *Model) controlView(s setting, picked bool) string {
	if m.editing == s.key && picked {
		return m.input.view(m.live, m.w-len(gutter)-2-labelWidth-2)
	}
	v := m.valueOf(s)
	switch m.controlOf(s) {
	case controlSwitch:
		if on, _ := config.ParseBool(v); on {
			return ui.StyleAccent.Render("━━●") + " " + ui.StyleCyan.Render("on")
		}
		return ui.StyleDim.Render("○──") + " " + ui.StyleCyan.Render("off")
	case controlSlider:
		k, _ := config.Lookup(s.key)
		// A range that starts at 0 shows an empty bar there. A long one takes a cell a step.
		n, total, cell := m.cfg.Int(s.key), k.Max, 2
		if k.Min > 0 {
			n, total = n-k.Min+1, k.Max-k.Min+1
		}
		if total > 10 {
			cell = 1
		}
		out := ui.StyleAccent.Render(strings.Repeat("█", n*cell)) + ui.StyleDim.Render(strings.Repeat("░", (total-n)*cell)) + " "
		if s.key == "rounds" && n == 0 {
			return out + ui.StyleCyan.Render("auto")
		}
		return out + ui.StyleCyan.Render(v) + ui.StyleDim.Render(" of "+strconv.Itoa(k.Max))
	case controlPicker:
		arrow := ui.StyleDim
		if picked {
			arrow = ui.StyleAccent
		}
		if s.key == "format" {
			v = formatName(v)
		}
		if s.key == "mode" && m.fallsBack() {
			return arrow.Render("◂") + " " + ui.StyleCyan.Render(v) + " " + arrow.Render("▸") +
				ui.StyleDim.Render("  a tournament needs a clock")
		}
		return arrow.Render("◂") + " " + ui.StyleCyan.Render(v) + " " + arrow.Render("▸")
	}
	if s.key == "name" {
		name, chosen := m.playerName()
		if !chosen {
			return ui.StyleCyan.Render(name) + ui.StyleDim.Render("  from this machine")
		}
		return ui.StyleCyan.Render(name)
	}
	return ui.StyleCyan.Render(v)
}

// settingHint is the footer for the setting picked.
func (m *Model) settingHint() []string {
	out := []string{"↑↓ move"}
	s, ok := m.pickedSetting()
	switch {
	case !ok:
		out = append(out, "enter start")
	case s.key == "time" && m.controlOf(s) == controlPicker:
		out = append(out, "←→ change", "enter type a time")
	case m.controlOf(s) == controlSwitch:
		out = append(out, "←→ enter flip")
	case m.controlOf(s) == controlPicker:
		out = append(out, "←→ enter change")
	case m.controlOf(s) == controlSlider:
		out = append(out, "←→ change", "enter type a number")
	default:
		out = append(out, "enter type")
	}
	if m.screen == screenHost {
		out = append(out, "y copy the join command")
	}
	return append(out, "? help", "esc back")
}
