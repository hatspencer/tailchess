package config

import (
	"strings"
	"testing"
)

func TestGameDefaults(t *testing.T) {
	c := Load(isolate(t), nil)
	if c.PlayerName() != "" || c.Mode() != "rapid" || c.Time() != "10+5" || c.Color() != "random" ||
		c.BoardTheme() != "classic" || c.Pieces() != "auto" || c.Blocks() != "quadrant" {
		t.Errorf("text defaults: %q %q %q %q %q %q", c.PlayerName(), c.Mode(), c.Time(), c.Color(), c.BoardTheme(), c.Pieces())
	}
	if c.Port() != 6464 || c.BotLevel() != 3 || !c.Sound() || !c.Splash() || !c.Autosave() {
		t.Errorf("defaults: port %d, bot %d, sound %v, splash %v, autosave %v",
			c.Port(), c.BotLevel(), c.Sound(), c.Splash(), c.Autosave())
	}
}

func TestGameKeysValidate(t *testing.T) {
	good := [][2]string{
		{"name", "Ada"}, {"name", "Zoë Ångström"}, {"name", strings.Repeat("é", 24)}, {"name", "👩\u200d💻"},
		{"port", "1024"}, {"port", "65535"},
		{"mode", "Custom"}, {"time", "1+0"}, {"time", "180+60"}, {"color", "black"},
		{"bot_level", "8"}, {"board_theme", "mono"}, {"pieces", "letter"}, {"blocks", "octant"}, {"sound", "no"},
	}
	for _, tc := range good {
		k, _ := Lookup(tc[0])
		if _, err := k.Check(tc[1]); err != nil {
			t.Errorf("%s refuses %q: %v", tc[0], tc[1], err)
		}
	}
	bad := [][2]string{
		{"name", strings.Repeat("a", 25)}, {"name", "a\x1b[31mb"}, {"name", "a\nb"}, {"name", "a\u202eb"}, {"name", "a\xffb"},
		{"port", "80"}, {"port", "65536"},
		{"mode", "hyper"}, {"color", "red"}, {"bot_level", "9"}, {"board_theme", "pink"}, {"pieces", "3d"}, {"blocks", "braille"},
		{"time", "10"}, {"time", "10+"}, {"time", "+5"}, {"time", "0+5"}, {"time", "181+0"}, {"time", "5+61"},
		{"time", "5+-1"}, {"time", "5++1"}, {"time", "05+1"}, {"time", "5 + 1"}, {"time", "5+1+1"}, {"time", "ten+5"},
	}
	for _, tc := range bad {
		k, _ := Lookup(tc[0])
		if v, err := k.Check(tc[1]); err == nil {
			t.Errorf("%s accepts %q as %q", tc[0], tc[1], v)
		}
	}
}

func TestParseTime(t *testing.T) {
	if m, s, err := ParseTime("15+10"); m != 15 || s != 10 || err != nil {
		t.Errorf("15+10 = %d, %d, %v", m, s, err)
	}
}
