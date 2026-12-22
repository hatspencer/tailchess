package playcmd

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/tui/menu"
)

// The view of a generated tool must be the tool's own. While it still shows the starter note,
// nobody wrote it: do the layout interview, then write the view for what the tool does.
func TestTheViewIsNotTheStarter(t *testing.T) {
	if app.Template() {
		t.Skip("the kit keeps the starter view")
	}
	o := menu.Options{Cfg: config.Load(t.TempDir()+"/config", nil)}
	for _, view := range menu.Views {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			frame := ansi.Strip(menu.Frame(o, size[0], size[1], view))
			if strings.TrimSpace(frame) == "" {
				t.Errorf("%s at %v is empty", view, size)
			}
			if strings.Contains(frame, app.StarterNote) {
				t.Fatalf("the view is still the starter of the kit.\n"+
					"Write it for this tool: its items, the detail of one item, the keys that act on it.\n"+
					"Then remove the line %q. The skill's references/layout.md tells you how.\n\n%s",
					app.StarterNote, frame)
			}
		}
	}
}
