// Identity is who this tool is to the kit: its name, module, source repository and banner.
//
// Adapting the template: change the values in this file (or let the rename script do it) and
// nothing else needs to know the tool's name. Environment variable names (TCHESS_*), the
// config and cache directories, the install location and the help text of install, update
// and purge are all derived from it.
//
// It is applied from this package's init rather than only from main, because the kit derives
// names from the identity and a command's help is built when its package initialises. Every
// command package imports app, so Go runs this init before any of theirs: the identity is in
// force before the first command registers, in the binary and in every package's tests alike.
package app

import (
	"sync"

	"tailchess/internal/kit/install"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

// Identity names the tool. Only Name is required by the kit; the rest derive from it.
//
// EnvPrefix is spelled out although it is the default, so a tool whose variables should not
// follow its name (a name with a digit, a shorter prefix) changes one string here.
var Identity = tool.Identity{
	Name:      "tchess",
	Module:    "tailchess",
	EnvPrefix: "TCHESS",
	Origin:    "https://github.com/hatspencer/tailchess.git",
	// Releases is empty: the tool is built from source on each machine. A tool that publishes
	// the files of `./build.sh dist` sets the address of its latest release here and in
	// RELEASES_DEFAULT of install.sh, for instance
	// "https://github.com/hatspencer/tailchess/releases/latest/download". An install and a plain update
	// then download the binary and need no git and no container engine.
	Releases: "",
}

// DisplayName is how prose refers to the tool.
const DisplayName = "tailchess"

// Wordmark is the name drawn in the banner and the shell header. Layout.Wordmark says how:
// in the kit's box font, as plain capitals, as WordmarkArt, or not at all.
const Wordmark = "TAILCHESS"

// ShortMark is the narrow wordmark for small terminals; empty derives it from Wordmark (its
// first two letters).
const ShortMark = ""

// Tagline is the one line under the wordmark.
const Tagline = "chess over your tailnet"

var (
	identityOnce sync.Once
	completionMu sync.Mutex
	completionFn func() string
)

func init() { ApplyIdentity() }

// ApplyIdentity puts the identity, the banner and the installer options in force. It is
// idempotent; main calls it too, so the order is visible where people look for it.
func ApplyIdentity() {
	identityOnce.Do(func() {
		tool.Set(Identity)
		ui.Configure(ui.Options{Brand: Brand()})
		configureInstaller()
	})
}

// SetCompletion gives the installer the function that renders the bash completion script.
//
// The script is generated from the command table, which lives in internal/cli, and cli
// imports this package; a setter called from cli's init breaks that cycle without making main
// responsible for wiring it. Nothing depends on main having run, which keeps tests honest.
func SetCompletion(f func() string) {
	completionMu.Lock()
	completionFn = f
	completionMu.Unlock()
	configureInstaller()
}

func configureInstaller() {
	completionMu.Lock()
	f := completionFn
	completionMu.Unlock()
	o := install.Options{
		AutoupdateSwitch: Identity.Name + " config set autoupdate off",
		AfterInstall: func(out *ui.Printer, _ *install.Paths) {
			out.Note("next: %s doctor, then %s", Identity.Name, Identity.Name)
		},
	}
	if f != nil {
		o.Completion = f
	}
	install.Configure(o)
}
