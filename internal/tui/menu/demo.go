package menu

import (
	"context"
	"fmt"
	"time"

	"tailchess/internal/doctor"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/splash"
	"tailchess/internal/tailnet"
)

// Views are the names that Frame knows.
var Views = []string{"menu", "host", "join", "continue", "solo", "settings", "keys", "games",
	"changelog", "doctor", "help", "splash", "uninstall"}

// Frame is one still frame of a screen, from invented data: a tailnet, three games on it, some
// saved games. It runs nothing and asks nothing, so a command can print it and a test can
// measure it. An unknown view is the menu.
func Frame(o Options, w, h int, view string) string {
	if o.Session == nil {
		o.Session = demoSession()
	}
	if o.Version == "" {
		o.Version, o.Date = "abc1234", "2026-12-20"
	}
	o.NoSplash = true
	o.Scan = nil
	m := New(o)
	m.w, m.h = w, h
	m.scanned, m.games = true, demoGames()
	m.now = m.started.Add(o.At)
	for s, name := range map[screen]string{
		screenHost: "host", screenJoin: "join", screenContinue: "continue", screenSolo: "solo",
		screenSettings: "settings", screenKeys: "keys", screenGames: "games", screenChangelog: "changelog",
		screenDoctor: "doctor", screenLinks: "help", screenUninstall: "uninstall",
	} {
		if name == view {
			m.screen = s
		}
	}
	if view == "splash" {
		m.splash = true
		if o.At == 0 {
			m.now = m.started.Add(splash.Duration)
		}
	}
	// The join page says so when it has no way to look, which a frame has not.
	m.o.Scan = noScan
	return m.Frame()
}

func demoSession() *Session {
	now := time.Now()
	s := &Session{Installed: true, tailLoaded: true, checked: true, docOK: true}
	s.self = tailnet.Self{Running: true, Host: "box", DNSName: "box.tail1234.ts.net",
		IPs: []string{"100.64.0.7"}, Login: "ada@example.com", Name: "Ada Lovelace"}
	s.update.status = selfcheck.Status{Version: "abc1234", Remote: "def5678", State: selfcheck.Current}
	s.saved = []Saved{
		{ID: "a", White: "Ada", Black: "Grace", Mode: "rapid 10+5", Turn: "white", Ply: 34, Updated: now.Add(-3 * time.Hour)},
		{ID: "t", Format: "swiss", Round: 2, Rounds: 4, Players: 6, Mode: "blitz 3+2", Updated: now.Add(-26 * time.Hour)},
		{ID: "b", White: "Computer (5)", Black: "Ada", Mode: "untimed", Turn: "black", Ply: 11, Updated: now.Add(-50 * time.Hour), VsBot: true},
		{ID: "c", White: "Linus", Black: "Ada", Mode: "blitz 3+2", Result: "0-1", Ply: 62, Updated: time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC), Finished: true},
		{ID: "d", White: "Ada", Black: "Computer (3)", Mode: "rapid 10+5", Result: "1/2-1/2", Ply: 118, Updated: time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC), Finished: true, VsBot: true},
		{ID: "e", White: "Grace", Black: "Ada", Mode: "bullet 1+0", Result: "1-0", Ply: 47, Updated: time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC), Finished: true},
	}
	log := Changelog{Source: "main", Local: 3}
	for i := range 24 {
		log.Commits = append(log.Commits, Commit{Hash: fmt.Sprintf("%07x", 0xabc1234+(i-3)*4099),
			Date: fmt.Sprintf("2026-12-%02d", 24-i), Subject: fmt.Sprintf("Change number %d, said in one line", 24-i)})
	}
	s.log = &log
	s.doc = doctorLines(doctor.Report{Took: 420 * time.Millisecond, Sections: []doctor.Section{
		{Title: "Tailscale", Results: []doctor.Result{
			{Label: "tailscale", Value: "/usr/bin/tailscale"},
			{Label: "tailnet", Value: "tail1234.ts.net, 4 peers online"},
			{Label: "address", Value: "100.64.0.7 (box)"},
		}},
		{Title: "Game", Results: []doctor.Result{
			{Label: "game port", Value: "free: 100.64.0.7:6464, 127.0.0.1:6464"},
			{Label: "saved games", Value: "~/.local/share/tchess/games"},
		}},
		{Title: "Tools", Results: []doctor.Result{
			{Level: doctor.Warn, Label: "git", Value: "not found", Hints: []string{"updates and the changelog need it"}},
		}},
	}})
	return s
}

func demoGames() []Game {
	return []Game{
		{Host: "attic", Addr: "100.64.0.9", Port: 6464, White: "Grace", Mode: "blitz 3+2", Status: "waiting", Ping: 14 * time.Millisecond, Path: "direct", SeatFree: true},
		{Host: "laptop-of-linus", Addr: "100.64.0.12", Port: 6464, White: "Linus", Black: "Margaret", Mode: "rapid 10+5", Status: "playing", Ply: 41, Spectators: 2, Ping: 48 * time.Millisecond, Path: "DERP fra"},
		{Host: "club-server", Addr: "100.64.0.15", Port: 6464, Format: "roundrobin", Players: 5, Round: 2, Rounds: 4, Mode: "rapid 10+5", Spectators: 1, Ping: 31 * time.Millisecond, Path: "direct"},
		{Host: "old-desktop", Addr: "100.64.0.20", Port: 6464, Ping: 22 * time.Millisecond, Path: "direct", Err: "runs another version; update both"},
	}
}

func noScan(context.Context, int) ([]Game, error) { return nil, nil }
