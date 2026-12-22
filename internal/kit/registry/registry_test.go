package registry

import (
	"testing"
)

type ctx struct{}

type cmd = Command[*ctx]

const (
	groupEveryday    Group = "Everyday"
	groupSetup       Group = "Setup and health"
	groupWidgets     Group = "Widgets"
	groupMaintenance Group = "Maintenance"
)

func noop(*ctx, []string) int { return 0 }

func stub(name string, group Group) cmd {
	return cmd{Name: name, Summary: "stub", Group: group, Run: noop}
}

func table() *Table[*ctx] {
	t := New[*ctx]()
	t.SetGroups(groupSetup, groupEveryday, groupWidgets, groupMaintenance)
	return t
}

func TestRegisterAndLookup(t *testing.T) {
	tb := table()
	tb.Register(stub("doctor", groupSetup))

	if c := tb.Lookup("doctor"); c == nil {
		t.Fatal("Lookup did not find a registered command")
	}
	if c := tb.Lookup("nope"); c != nil {
		t.Error("Lookup invented a command")
	}
}

// Aliases keep an old name working after a rename, and give short forms.
func TestAliases(t *testing.T) {
	tb := table()
	for _, name := range []string{"widgets", "hello", "doctor"} {
		tb.Register(stub(name, groupEveryday))
	}
	aliases := map[string]string{"list-widgets": "widgets", "greet": "hello", "check": "doctor"}
	tb.SetAliases(aliases)

	for alias, want := range aliases {
		c := tb.Lookup(alias)
		if c == nil {
			t.Errorf("the alias %q does not resolve", alias)
			continue
		}
		if c.Name != want {
			t.Errorf("%q resolved to %q, want %q", alias, c.Name, want)
		}
	}
	if got := tb.Aliases(); len(got) != 3 || got[0] != "check" {
		t.Errorf("Aliases() = %v, want the three names sorted", got)
	}
}

// Two tables do not share commands: two tools linked into one test binary must not collide.
func TestTablesAreIndependent(t *testing.T) {
	a, b := table(), table()
	a.Register(stub("doctor", groupSetup))
	if b.Lookup("doctor") != nil {
		t.Fatal("a command registered in one table appeared in another")
	}
}

// A duplicate name is a programming error discoverable at startup. A silently shadowed
// command would be a genuinely confusing bug, so it panics rather than being ignored.
func TestDuplicateRegistrationPanics(t *testing.T) {
	tb := table()
	tb.Register(stub("doctor", groupSetup))

	defer func() {
		if recover() == nil {
			t.Error("registering a duplicate name did not panic")
		}
	}()
	tb.Register(stub("doctor", groupSetup))
}

func TestRegisterRejectsIncompleteCommands(t *testing.T) {
	for _, tc := range []struct {
		name string
		cmd  cmd
	}{
		{"no name", cmd{Run: noop}},
		{"no run", cmd{Name: "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := table()
			defer func() {
				if recover() == nil {
					t.Errorf("Register accepted a command with %s", tc.name)
				}
			}()
			tb.Register(tc.cmd)
		})
	}
}

// Help groups print in reading order, as SetGroups gave it, not alphabetically.
func TestAllSortsByGroupThenOrder(t *testing.T) {
	tb := table()
	tb.Register(cmd{Name: "zulu", Group: groupSetup, Order: 20, Run: noop})
	tb.Register(cmd{Name: "alpha", Group: groupSetup, Order: 10, Run: noop})
	tb.Register(cmd{Name: "mike", Group: groupEveryday, Order: 10, Run: noop})
	tb.Register(cmd{Name: "bravo", Group: groupWidgets, Order: 10, Run: noop})
	tb.Register(cmd{Name: "aaa", Group: groupSetup, Order: 20, Run: noop})
	tb.Register(cmd{Name: "stray", Group: "Unlisted", Order: 0, Run: noop})

	got := make([]string, 0, 6)
	for _, c := range tb.All() {
		got = append(got, c.Name)
	}
	want := []string{"alpha", "aaa", "zulu", "mike", "bravo", "stray"}
	if len(got) != len(want) {
		t.Fatalf("All() returned %d commands, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("All()[%d] = %q, want %q (full order: %v)", i, got[i], want[i], got)
		}
	}
}

func TestNamesIsSortedAndSkipsHidden(t *testing.T) {
	tb := table()
	for _, n := range []string{"zulu", "alpha", "mike"} {
		tb.Register(stub(n, groupSetup))
	}
	h := stub("demo", groupSetup)
	h.Hidden = true
	tb.Register(h)
	got := tb.Names()
	if len(got) != 3 {
		t.Fatalf("Names() = %v, want the three visible commands", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1] > got[i] {
			t.Errorf("Names() is not sorted: %v", got)
			break
		}
	}
	if tb.Lookup("demo") == nil {
		t.Error("a hidden command must still resolve")
	}
}

func TestInGroup(t *testing.T) {
	tb := table()
	tb.Register(stub("a", groupSetup))
	tb.Register(stub("b", groupWidgets))
	tb.Register(stub("c", groupSetup))

	if got := len(tb.InGroup(groupSetup)); got != 2 {
		t.Errorf("InGroup(setup) returned %d commands, want 2", got)
	}
	if got := len(tb.InGroup(groupMaintenance)); got != 0 {
		t.Errorf("InGroup(maintenance) returned %d commands, want 0", got)
	}
}

func TestRouteFollowsASubcommandWord(t *testing.T) {
	tb := table()
	parent := stub("widgets", groupWidgets)
	parent.Subcommands = map[string]string{"list": "widgets-list"}
	tb.Register(parent)
	tb.Register(stub("widgets-list", groupWidgets))

	c, rest := tb.Route(tb.Lookup("widgets"), []string{"list", "--json"})
	if c == nil || c.Name != "widgets-list" || len(rest) != 1 || rest[0] != "--json" {
		t.Fatalf("Route = %v %v, want widgets-list [--json]", c, rest)
	}
	c, rest = tb.Route(tb.Lookup("widgets"), []string{"other"})
	if c.Name != "widgets" || len(rest) != 1 {
		t.Fatalf("Route moved off the command for a word that is not a subcommand: %v %v", c.Name, rest)
	}
}

func TestJSONCommandsListsOnlyTheOptedIn(t *testing.T) {
	tb := table()
	j := stub("version", groupMaintenance)
	j.JSON = true
	tb.Register(j)
	tb.Register(stub("update", groupMaintenance))
	if got := tb.JSONCommands(); len(got) != 1 || got[0] != "version" {
		t.Fatalf("JSONCommands = %v, want [version]", got)
	}
}

func TestWritersListsOnlyTheMutating(t *testing.T) {
	tb := table()
	for _, name := range []string{"widgets-delete", "widgets-add"} {
		w := stub(name, groupWidgets)
		w.Writes = true
		tb.Register(w)
	}
	tb.Register(stub("widgets-list", groupWidgets))
	if got := tb.Writers(); len(got) != 2 || got[0] != "widgets-add" || got[1] != "widgets-delete" {
		t.Fatalf("Writers = %v", got)
	}
}
