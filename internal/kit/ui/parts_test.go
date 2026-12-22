package ui

import "testing"

// A tool names the parts that move; each other part is still. Without a call each part moves.
func TestSetAnimatedPartsStillsTheOthers(t *testing.T) {
	old := stillParts.Load()
	t.Cleanup(func() {
		if old != nil {
			stillParts.Store(old)
		} else {
			SetAnimatedParts(PartWordmark, PartSurface, PartEffects)
		}
	})
	SetAnimatedParts(PartSurface)
	if !PartAnimates(PartSurface) || PartAnimates(PartWordmark) || PartAnimates(PartEffects) {
		t.Fatal("only the surface must move")
	}
	SetAnimatedParts()
	if PartAnimates(PartSurface) || SurfaceMotion() {
		t.Fatal("no part must move")
	}
}
