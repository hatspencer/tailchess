// The layout decision: what the tool is at a terminal, how it starts and how it draws its
// name. The layout interview gives the answers (the skill asks the user, and the generator
// writes them to layout_choice.go). The code reads them here: the dispatcher takes Bare, the
// banner and the shell header take Wordmark, and layout_test.go holds the command table to
// Surface and Shell.
//
// Adapting the template: change Layout in layout_choice.go when the decision changes, then
// make the code agree with it. The test tells you what does not agree.
package app

import (
	"fmt"
	"slices"

	"tailchess/internal/kit/ui"
)

// The surfaces: what the tool opens as its main interactive screen.
const (
	// SurfaceHome is the command shell with a home page: a prompt line, a tab for each
	// command, and a page that says what to type next.
	SurfaceHome = "home"
	// SurfaceDashboard is the shell with a page of live state that refreshes by itself.
	SurfaceDashboard = "dashboard"
	// SurfaceView is one full-screen view with keys of its own: a browser, a monitor, a player.
	SurfaceView = "view"
	// SurfaceNone is plain commands only: nothing takes the whole terminal.
	SurfaceNone = "none"
)

// The wordmark styles: how the banner and the shell header draw the name.
const (
	// WordmarkBox is Wordmark in the kit's three-row box font.
	WordmarkBox = "box"
	// WordmarkPlain is Wordmark as one row of plain capitals.
	WordmarkPlain = "plain"
	// WordmarkOwn is the tool's own rows, WordmarkArt.
	WordmarkOwn = "art"
	// WordmarkNone draws no name: the banner is the tagline, the header is its facts.
	WordmarkNone = "none"
)

// The animation of the tool. Animation is decoration in each case: the still output gives the
// same information.
const (
	// AnimationOn has the setting `animations` with the default on.
	AnimationOn = "on"
	// AnimationOff has the setting `animations` with the default off: the user turns it on.
	AnimationOff = "off"
	// AnimationNone has no animation and no setting for it. Each surface draws its still
	// frame, and a spinner does not turn.
	AnimationNone = "none"
)

// Who answered the layout interview.
const (
	DecidedByUser  = "user"
	DecidedByAgent = "agent" // no user could answer; the agent chose from the purpose of the tool
)

// LayoutChoice is the decision.
type LayoutChoice struct {
	// Surface is one of the Surface constants.
	Surface string
	// Shell says that the tool has the `shell` command. SurfaceHome and SurfaceDashboard are
	// pages of the shell and need it. SurfaceView can have it as a second mode.
	Shell bool
	// Bare is the command that a bare `tchess` opens at a terminal. Empty prints the usage.
	// Without a terminal, or with --json, a bare `tchess` always prints the usage.
	Bare string
	// Wordmark is one of the Wordmark constants.
	Wordmark string
	// Animation is one of the Animation constants.
	Animation string
	// Animated lists the parts that move when animation is on: ui.PartWordmark (the reveal
	// of the wordmark in the banner), ui.PartSurface (the header, the art and the cards of
	// a full-screen surface) and ui.PartEffects (the effects that finish a command). Each
	// other part draws its still frame. The signs of progress (a spinner, a progress line)
	// are not in the list: they move when animation is on. Empty for AnimationNone.
	Animated []string
	// DecidedBy is DecidedByUser or DecidedByAgent. Empty means that nobody decided: the
	// tool still has the layout of the template.
	DecidedBy string
}

// Template reports whether this is the kit itself and not a tool generated from it. The kit
// keeps the starter pages, so the tests that refuse a starter page do not run in it.
func Template() bool { return Identity.Name == "my"+"tool" }

// StarterNote is the line that each starter page of the kit shows. A test of each page fails
// while the page of a generated tool still shows it: remove the line when the page shows the
// state of the tool itself.
const StarterNote = "starter layout: example data"

// Problems lists what is wrong with the decision itself, before it is compared with the
// command table. An empty list means that the decision is complete.
func (l LayoutChoice) Problems() []string {
	var out []string
	if !slices.Contains([]string{SurfaceHome, SurfaceDashboard, SurfaceView, SurfaceNone}, l.Surface) {
		out = append(out, fmt.Sprintf("Surface %q is not home, dashboard, view or none", l.Surface))
	}
	if !slices.Contains([]string{WordmarkBox, WordmarkPlain, WordmarkOwn, WordmarkNone}, l.Wordmark) {
		out = append(out, fmt.Sprintf("Wordmark %q is not box, plain, art or none", l.Wordmark))
	}
	if !slices.Contains([]string{DecidedByUser, DecidedByAgent}, l.DecidedBy) {
		out = append(out, fmt.Sprintf("DecidedBy %q is not user or agent: nobody did the layout interview", l.DecidedBy))
	}
	switch l.Surface {
	case SurfaceHome, SurfaceDashboard:
		if !l.Shell {
			out = append(out, "Surface "+l.Surface+" is a page of the shell, but Shell is false")
		}
	case SurfaceNone:
		if l.Shell {
			out = append(out, "Surface none has no full-screen shell, but Shell is true")
		}
		if l.Bare != "" {
			out = append(out, "Surface none opens nothing, but Bare is "+l.Bare)
		}
	}
	if !slices.Contains([]string{AnimationOn, AnimationOff, AnimationNone}, l.Animation) {
		out = append(out, fmt.Sprintf("Animation %q is not on, off or none", l.Animation))
	}
	for _, p := range l.Animated {
		if !slices.Contains([]string{ui.PartWordmark, ui.PartSurface, ui.PartEffects}, p) {
			out = append(out, fmt.Sprintf("Animated has %q, which is not wordmark, surface or effects", p))
		}
	}
	if l.Animation == AnimationNone && len(l.Animated) > 0 {
		out = append(out, "Animation is none, but Animated lists parts that move")
	}
	if l.Wordmark == WordmarkNone && slices.Contains(l.Animated, ui.PartWordmark) {
		out = append(out, "Animated has wordmark, but Wordmark is none: there is no wordmark to reveal")
	}
	if l.Surface == SurfaceNone && slices.Contains(l.Animated, ui.PartSurface) {
		out = append(out, "Animated has surface, but Surface is none: there is no surface to animate")
	}
	if l.Wordmark == WordmarkOwn && len(WordmarkArt) == 0 {
		out = append(out, "Wordmark is art, but WordmarkArt in identity.go has no rows")
	}
	return out
}

// AnimationSetting is the name of the setting that turns animation on and off. A tool with
// AnimationNone does not have the setting.
const AnimationSetting = "animations"

// Brand is the banner in the wordmark style of the layout.
func Brand() ui.Brand {
	plain := []string{"  " + Wordmark}
	switch Layout.Wordmark {
	case WordmarkPlain:
		return ui.Brand{Wordmark: plain, WordmarkSmall: plain, Tagline: Tagline}
	case WordmarkNone:
		return ui.Brand{NoWordmark: true, Tagline: Tagline}
	case WordmarkOwn:
		if len(WordmarkArt) > 0 {
			rows := make([]string, len(WordmarkArt))
			for i, r := range WordmarkArt {
				rows[i] = "  " + r
			}
			return ui.Brand{Wordmark: rows, WordmarkSmall: plain, Tagline: Tagline}
		}
	}
	return ui.BoxBrand(Wordmark, ShortMark, Tagline)
}

// MarkRows is the mark for a full-screen header (shell.Spec.Logo and ShortLogo) in the
// wordmark style of the layout. Both are nil for the box font, which the shell draws from
// Wordmark and ShortMark itself.
func MarkRows() (logo, short []string) {
	switch Layout.Wordmark {
	case WordmarkPlain:
		return []string{Wordmark}, nil
	case WordmarkNone:
		return []string{""}, nil
	case WordmarkOwn:
		if len(WordmarkArt) > 0 {
			return WordmarkArt, []string{Wordmark}
		}
	}
	return nil, nil
}
