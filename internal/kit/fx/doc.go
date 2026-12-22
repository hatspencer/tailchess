// Package fx is the drawing kit for full-screen surfaces: a canvas of one-cell glyphs, inks,
// gradients built from the theme in force, a scrolling ticker line, and the easing and hash helpers every
// effect is written with.
//
// Every function is pure: the same inputs give the same output, so a frame is a function of
// the clock and a test can compare frames. That is the first of the animation rules package
// ui sets out (see its package documentation): decorative only, drawn only on a terminal the
// process owns, a pure function of elapsed time, and never changing a visible width.
//
// Colour comes from ui, never from a literal: FgInks converts each colour to the profile ui
// decided on and paints nothing with colour off, and Ticker holds still when ui says
// animation is off, so a surface built from these degrades exactly as the rest of the tool
// does.
//
// The effects themselves, a tool's own wordmark treatment, orbs, gauges and celebrations, are
// that tool's look and stay in the tool, drawn with these. A full-screen surface runs inside
// a Bubble Tea program, which owns the terminal and its redraws; for output that has to stay
// in the scrollback, use ui's line-mode surfaces (Progress, LiveBlock, Reveal) instead.
package fx
