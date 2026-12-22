package ui

import (
	"fmt"
	"time"
)

// Showcase plays every effect once, slowed down, on fixture text, for a `tchess demo fx`
// command. It changes nothing and reads nothing. Off a terminal it prints the settled output of each
// effect, which is the same output a real command leaves behind.
func Showcase() {
	SetFxUnbounded(true)
	defer SetFxUnbounded(false)
	out := Std
	pause := func(d time.Duration) {
		if fxLive() {
			time.Sleep(d)
		}
	}

	out.Banner("effects showcase  ·  any key skips the rest")

	out.Step("Waiting on the network")
	p := Waiting("asking the widget server for its inventory")
	pause(3600 * time.Millisecond)
	p.Stop()
	out.Pass("widget server responding")

	out.Step("Known length")
	bar := Waiting("reading 24 widgets")
	if fxLive() {
		for i := 0; i <= 24 && fxLive(); i++ {
			bar.SetFraction(i, 24)
			time.Sleep(70 * time.Millisecond)
		}
		time.Sleep(250 * time.Millisecond)
	}
	bar.Stop()
	out.Pass("24 widgets read")

	out.Step("Sparkline")
	samples := []int{1, 3, 2, 5, 8, 6, 9, 12, 7, 4, 6, 10, 14, 11, 9, 13, 16, 12, 8, 10}
	line := "      " + Sparkline(40, samples)
	out.mu.Lock()
	fxPlay(out.dest(), 500*time.Millisecond, 1, func(t float64) []string {
		return []string{"      " + sparkDrawAt(40, samples, t)}
	}, []string{line})
	out.mu.Unlock()

	out.Step("Widgets")
	out.CascadeListing([][]string{
		{"sprocket", "9f3c2a1", "2026-09-27T10:12:44Z", "x2"},
		{"flange", "41be07d", "2026-09-26T16:03:10Z", "x2"},
		{"gasket", "d5be27b", "2026-09-27T08:55:02Z", "x2"},
		{"grommet", "a1d09e4", "2026-09-20T12:00:31Z", "x1"},
		{"bracket", "77c1e3b", "2026-09-24T09:41:18Z", "x2"},
		{"hinge", "3e5f610", "2026-09-25T14:22:57Z", "x2"},
		{"lever", "c8042b8", "2026-09-28T07:30:00Z", "x3"},
		{"spring", "0b9d4c2", "2026-09-22T11:17:46Z", "x2"},
	})

	out.Step("Verdict")
	out.Typewriter("  " + StyleWhite.Render("Every widget was read and nothing came back malformed."))

	fmt.Println()
	out.HeadingVerdict(true, "RESULT: %s", StyleGreen.Render("ALL CHECKS PASSED"))

	pause(400 * time.Millisecond)
	fmt.Println()
	out.HeadingVerdict(false, "RESULT: %s", StyleRed.Render("2 CHECK(S) FAILED"))
	fmt.Println()
}
