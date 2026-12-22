package install

import (
	"sync"

	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

// Options is what a tool tells the installer about itself beyond its identity. Every field is
// optional.
type Options struct {
	// Completion returns the bash completion script the installer writes beside the binary and
	// sources from the shell rc files. Nil means the tool has no completion: no script is
	// written and no rc file is touched.
	Completion func() string
	// Surface names the long-lived interactive part that autoupdates, for the help text:
	// "tchess shell", "the dashboard". Empty means the tool has none.
	Surface string
	// AutoupdateSwitch is the command that turns autoupdate off, for the help text and the
	// notice, ending in " off" so the notice can derive the " on" spelling:
	// "tchess config set autoupdate off". Empty means the tool offers no switch, and the
	// notices say only that autoupdate is off.
	AutoupdateSwitch string
	// AfterInstall prints the tool's own lines after the install, before the PATH advice:
	// which configuration it reads, or a pointer at a setup command.
	AfterInstall func(out *ui.Printer, paths *Paths)
	// NeverTouches names what the install leaves alone, for the help text. Defaults to the
	// tool's configuration directory.
	NeverTouches string
}

var (
	optMu sync.RWMutex
	opts  Options
)

// Configure sets the options. Call it once from main, after tool.Set and before any command
// runs.
func Configure(o Options) {
	optMu.Lock()
	opts = o
	optMu.Unlock()
}

func current() Options {
	optMu.RLock()
	defer optMu.RUnlock()
	o := opts
	if o.NeverTouches == "" {
		if tool.HasConfig() {
			o.NeverTouches = "~/.config/" + tool.Get().ConfigName
		} else {
			o.NeverTouches = "your configuration"
		}
	}
	return o
}
