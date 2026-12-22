// Package ui is everything a command prints: status lines, headings, tables, colour, themes,
// the banner, and the small set of animations that make a terminal feel alive without ever
// getting in the way of the text.
//
// # Printing
//
// A command prints through a Printer (Std, or New(w)): Pass, Fail, Warn, Info, Step, Detail,
// Heading, Section, Table, Listing. The Printer counts failures, so a command's summary line
// cannot disagree with the lines above it. --quiet and --json are global (SetQuiet, SetJSON):
// quiet drops supporting detail, and JSON mode moves every finding off stdout, which is
// reserved for the one document the command emits.
//
// # Colour, in decision order
//
// InitColor, called once by the dispatcher before any command and before any Bubble Tea
// program, decides whether escapes are emitted at all:
//
//  1. NO_COLOR set: off.
//  2. TERM=dumb: off.
//  3. --no-color: off.
//  4. stdout not a terminal: off.
//  5. TCHESS_FORCE_COLOR=1 (the tool's prefix) overrides all four, for `tchess x | less -R`.
//
// Then, with colour on, how much: the profile colorprofile detects from the environment, at
// least sixteen colours, or the one a parent process handed down (ColorEnviron), so a child
// whose output a parent captures renders exactly as the parent would. And whether the
// background is dark: a full theme says so itself; then a parent's answer; then COLORFGBG; only
// then is the terminal asked (OSC 11), and only when stdin and stdout are both a terminal, at
// most once per process, before any full-screen program could swallow the reply. A terminal
// that never answers costs one timeout, never a hang. InitColor is the only call that may
// ask: SetTheme and Configure re-resolve against the answer already known, and so does
// InitColorNoQuery, for a command that must never wait on the terminal (a prompt segment).
//
// Lip Gloss v2 renders full-fidelity escapes and leaves downsampling to the writer, so every
// style here is built already converted to the profile in force (PaletteStyle, AdaptiveColor's
// Color, HexColor) and is empty with colour off. A style a caller builds itself from raw Lip
// Gloss colours should be written through Writer, which downsamples or strips it.
//
// # Themes
//
// The default theme (lime) follows the terminal: adaptive colours over whatever background
// the user chose, which is never touched. Painting is a capability a theme opts into: a full
// theme (Theme.Full, such as midnight) owns its background and foreground, and paints the
// terminal with OSC 11/10 (to stderr, only when stdout and stderr are both a terminal) while
// the tool runs. Inside a Bubble Tea program the theme goes in the View instead (ThemeColors
// into View.BackgroundColor and ForegroundColor, with SetViewPaints on), so the renderer owns
// it. A palette colour may name its sixteen-colour index (AdaptiveColor.ANSI), which a
// sixteen-colour terminal gets instead of the automatic conversion. ResetTerminal is the one hand-back
// hook: it undoes the painting, shows a cursor an effect or a live block hid, and restores the
// input mode an effect changed. The dispatcher defers it, calls it on its signal path, and
// RestoreOnPanic calls it on a panic.
//
// # The animation doctrine
//
// Four rules, in order of how much trouble breaking them causes (anim.go has the reasoning):
//
//  1. Decorative only. Remove every animation and the tool reports the same findings in the
//     same words; a transcript in a ticket shows none of it.
//  2. Only on a terminal this process owns: stdout and stdin a TTY, colour on, not CI, not
//     TCHESS_NO_ANIM, not captured (SetCaptured), not a pane of the tool's own shell
//     (InShellPane). Otherwise the still frame, byte for byte what the animation settles on.
//  3. A pure function of elapsed time, never of a counter, so everything on screen moves on
//     one clock and a dropped tick skips a frame instead of stalling.
//  4. Never changes a visible width: colour moves, cells do not.
//
// Over SSH the wide effects drop to their still frames and the redraw rate falls (Motion,
// TickInterval); TCHESS_FULL_ANIM=1 restores them. The finishing effects (fx.go) share one
// short budget per process, any key skips them without being consumed, and TCHESS_NO_FX turns
// them off alone.
//
// # The wordmark
//
// Banner(subtitle) is the entry point: the tool's wordmark, then its slogan, tagline and the
// subtitle. Wordmark(w) draws the wordmark alone. With no brand configured the wordmark is the
// tool's name (tool.Name) in the three-row box font (Mark), which spells any name a binary can
// have; Configure(Options{Brand: ...}) or BoxBrand replace it. On a terminal that allows
// animation the wordmark is revealed (Reveal): each column condenses out of shade blocks
// (░ ▒ ▓), white-hot and cooling to the brand colour, one highlight sweeps across it, and it
// settles; Options{Reveal: RevealDecode} decodes it out of falling glyphs instead (decode.go).
// The cursor is hidden for those half-second and always shown again, Ctrl-C included.
// Anywhere else the settled wordmark is printed, plain text with colour off.
//
// # Line mode, not Bubble Tea
//
// Progress (one line rewritten with a carriage return; StartProgressTo writes it to the
// command's own writer and animates only when that is this process's terminal), LiveBlock (a fixed-height block
// redrawn in place) and Reveal compose with ordinary output above and below them and leave
// their final frame in the scrollback, which is what a transcript needs. Use them for work that
// prints; use a Bubble Tea program, which owns the whole screen, only for a view where rows
// genuinely update out of order or that takes input. The line-mode surfaces clip every row one
// column short of the width and never grow, so a frame cannot wrap and throw the cursor
// arithmetic off. They do not track a window resize: the width is read per redraw (Progress)
// or once (LiveBlock), and a frame drawn before the window shrank stays rewrapped.
package ui
