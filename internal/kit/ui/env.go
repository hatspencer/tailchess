package ui

import "tailchess/internal/kit/tool"

// The environment variables ui reads, every one under the tool's own prefix: TCHESS_NO_ANIM
// for a tool whose prefix is TAILCHESS. They are variables rather than constants because the
// prefix is only known once main has called tool.Set; envNames recomputes them then.
//
// Each switch answers one complaint, so they stay separate: NO_COLOR (plain text) is not
// NO_ANIM (still, but coloured), which is not NO_FX (no finishing effects), which is not NO_BG
// (keep my terminal's background), which is not FULL_ANIM (my SSH link is fast). Each has an
// environment variable for one process and, where it makes sense, a remembered preference
// (a Set* function the dispatcher calls from its preferences file) for every run.
var (
	// EnvNoAnim turns every animation off, colour stays.
	EnvNoAnim string
	// EnvNoBg stops a full theme painting the terminal background.
	EnvNoBg string
	// EnvSlogan pins the slogan under the wordmark.
	EnvSlogan string
	// EnvNoBanner suppresses the banner in a child process: an update sets it on the
	// installer it execs, so one update prints one wordmark.
	EnvNoBanner string
	// EnvNoClipboard keeps automatic clipboard copies out of the output.
	EnvNoClipboard string
	// EnvNoFlow turns the live flow charts off.
	EnvNoFlow string
	// EnvNoFx turns the finishing effects off.
	EnvNoFx string
	// EnvNoNotify keeps desktop notifications out of the output.
	EnvNoNotify string
	// EnvFullAnim restores the full frame rate over SSH.
	EnvFullAnim string
	// EnvColorProfile and EnvDarkBackground hand the parent's terminal to a child.
	EnvColorProfile   string
	EnvDarkBackground string
	// EnvForceColor forces colour on where it would be off, for `tchess x | less -R`.
	EnvForceColor string
	// EnvShell is "1" in a child of the tool's own interactive shell, whose output the
	// shell captures and re-renders: see InShellPane.
	EnvShell string
)

func envNames() {
	EnvNoAnim = tool.Env("NO_ANIM")
	EnvNoBg = tool.Env("NO_BG")
	EnvSlogan = tool.Env("SLOGAN")
	EnvNoBanner = tool.Env("NO_BANNER")
	EnvNoClipboard = tool.Env("NO_CLIPBOARD")
	EnvNoFlow = tool.Env("NO_FLOW")
	EnvNoFx = tool.Env("NO_FX")
	EnvNoNotify = tool.Env("NO_NOTIFY")
	EnvFullAnim = tool.Env("FULL_ANIM")
	EnvColorProfile = tool.Env("COLOR_PROFILE")
	EnvDarkBackground = tool.Env("DARK_BG")
	EnvForceColor = tool.Env("FORCE_COLOR")
	EnvShell = tool.Env("SHELL")
}

// The names must exist before any package init reads them, which is why this is a var
// initialiser rather than part of init: Go runs it before every init function in the package.
var _ = func() bool { envNames(); return true }()
