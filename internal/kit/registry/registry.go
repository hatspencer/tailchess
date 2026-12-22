// Package registry is a tool's command table: one entry per subcommand, carrying its name,
// summary, help prose, positional arguments, flags, completion candidates, capabilities and Run
// function.
//
// A command registers itself from an init function. The dispatcher, the help listing, the
// generated shell completion and a schema command are all derived from the same entries, so
// none of them can fall out of step with the others: declare the shape once, generate the rest.
//
// Rules it encodes:
//
//   - Run returns an exit code; the dispatcher owns os.Exit, so a command can be called from a
//     test without ending the test binary.
//   - Registering a duplicate name, or a command with no Run, panics: a programming error found
//     at startup, never a silently shadowed command.
//   - Capabilities are opt-in (JSON, Interactive, Writes): a command that forgets to declare one
//     is honest about not having it, and the dispatcher can refuse instead of guessing.
//   - Hidden commands run and resolve by name but are never listed or completed.
//
// The table is generic over the context a command runs with, C, so a tool keeps its own
// context type without the kit importing it. A tool keeps one table, normally behind a
// three-line wrapper:
//
//	type Command = registry.Command[*app.Context]
//	var Table = registry.New[*app.Context]()
//	func Register(c Command) { Table.Register(c) }
//
//	func init() {
//		Register(Command{
//			Name:    "hello",
//			Summary: "Say hello",
//			Pos:     []registry.Arg{{Name: "name", Optional: true}},
//			JSON:    true,
//			Run:     func(c *app.Context, args []string) int { return 0 },
//		})
//	}
package registry

import (
	"fmt"
	"sort"
	"strings"
)

// Group is a heading in the help listing. A tool names its own groups and their print order
// with Table.SetGroups.
type Group string

// Arg describes one positional argument, so completion, the argument sketch and the
// help all derive from one declaration.
//
// Arguments described in three places (the dispatcher's parsing, the completion function and
// the help prose) drift apart. A command that declares Pos gets the sketch, the help values
// block and per-position completion from it; a command whose arguments do not fit a flat
// declaration keeps a Complete function instead.
type Arg struct {
	// Name is what the argument is called in the usage sketch and help, without
	// brackets: "id", "topic", "widget".
	Name string
	// Values lists the completion candidates. Nil means free-form: completion offers
	// nothing rather than guessing. A function rather than a slice because most of
	// these are only knowable at runtime (profiles from a config file, names read from a
	// directory), and it must stay cheap, because completion calls it on every TAB and an
	// interactive shell calls it while the user types.
	Values func() []string
	// Optional marks an argument the command runs without. It changes the sketch from
	// <name> to [name] and nothing else.
	Optional bool
	// Closed means Values is the whole set: the command rejects anything else. An open
	// list (known names, while any name that resolves is accepted) still completes from
	// Values but does not claim to be exhaustive, and the help says so.
	Closed bool
	// Directory marks an argument that names a path. The generated scripts complete it
	// from the filesystem, because a list baked in at install time would be the files
	// of that day.
	Directory bool
	// Repeats marks the last argument as one that may be given any number of times:
	// `widgets show alpha beta gamma`. Completion and the sketch treat every position from
	// its own onwards as this argument.
	Repeats bool
}

// Flag describes one option shown in help and offered by completion. A flag that takes a
// value (-n 5, --path DIR) names it in Arg, so help shows it and completion knows the token
// after it is a value, not another flag.
type Flag struct {
	// Long is the long form without the dashes, e.g. "full", "user". May be empty for
	// a short-only flag.
	Long string
	// Short is the single letter without the dash, e.g. "u". May be empty.
	Short string
	// Help is the one-line description in the Options block.
	Help string
	// Arg names the value the flag takes, e.g. "n", "uuid". Empty for a boolean flag.
	// Shown in help as "-u, --user <uuid>".
	Arg string
	// NoComplete keeps the flag out of shell completion while it stays in help: for a
	// dangerous switch (--purge-all) that should be typed on purpose, never offered by TAB.
	NoComplete bool
}

// Names is the flag's forms as they appear on the command line, long and short, for
// completion. "--user" and "-u", never the bare letters.
func (f Flag) Names() []string {
	out := make([]string, 0, 2)
	if f.Long != "" {
		out = append(out, "--"+f.Long)
	}
	if f.Short != "" {
		out = append(out, "-"+f.Short)
	}
	return out
}

// Command is one subcommand of a tool whose commands run with a C.
type Command[C any] struct {
	// Name is what the user types.
	Name string

	// Summary is the one-line description in the help listing. Keep it under about
	// 56 characters so the listing does not wrap at 80 columns.
	Summary string

	// Pos are the positional arguments, in order. When set, the argument sketch, the
	// per-position completion and the values block in the help are all derived from it.
	// A command whose arguments do not fit leaves it nil and uses Args and Complete.
	Pos []Arg

	// Flags are the options this command accepts. When set they render as the Options
	// block in the help and are offered by completion, including the value a flag takes.
	Flags []Flag
	// Deprecated is old long flags, as typed (--old-name), the command still parses after its
	// name and answers with a note. Kept out of help and completion; the dispatcher leaves them to
	// the command rather than reading them as global flags.
	Deprecated []string

	// Details is the prose shown by `<tool> help <name>`, below the summary and the
	// sketch and above the argument-value and Options blocks. Written as plain lines: the
	// renderer indents them, a blank string is a blank line. Samples go here as lines
	// beginning with two spaces.
	Details []string

	// Args is a free-form argument sketch shown next to Name in the listing, for example
	// "<id|-u uuid>", for arguments Pos cannot express. Sketch prefers Pos when it is set.
	Args string

	// Help is free-form help text as one string, an alternative to Details. HelpLines
	// prefers Details when it is set.
	Help string

	// Group places the command in the help listing.
	Group Group

	// Order breaks ties within a group. Lower sorts first; equal values sort by
	// name.
	Order int

	// NeedsConfig marks a command the dispatcher must not run without a loaded, valid
	// configuration. Left false for the commands that must work on a machine with none at
	// all: version, doctor, install, update, purge, completion, and setup itself.
	NeedsConfig bool

	// Hidden keeps a command out of the help listing and the completion scripts while
	// leaving it fully runnable and looked up by name. It is for a command kept for
	// development or testing that would only confuse someone reading the listing, such as
	// a `demo` that draws the live views on fixture data.
	Hidden bool

	// Subcommands routes a first positional word to another registered command, so
	// `tchess widgets list` runs `widgets-list` with the rest of the line: its own help, its own
	// flags, its own JSON contract. The word is resolved before the command runs, so it never
	// reaches a Closed positional that would refuse it.
	Subcommands map[string]string

	// Lean marks a command that runs inside something else's hot path, a shell prompt
	// segment for one: the dispatcher does nothing before it that could cost time or touch
	// the terminal (no background-colour query, no effects). Such a command must not print
	// on error either; a prompt that shows an error message on every line is broken.
	Lean bool

	// Interactive marks a command that reads from the keyboard rather than only
	// writing output: the wizard, and an editor session.
	//
	// It exists for an interactive shell that captures a command's output into a pane
	// instead of letting it write to the terminal. That is right for everything that
	// reports, and impossible for anything that asks a question — a captured child has
	// no stdin, so a prompt would hang on an answer that cannot be typed. The session
	// hands the terminal over for these and takes it back afterwards.
	Interactive bool

	// JSON marks a command that honours the global --json flag by emitting a single
	// machine-readable document on stdout.
	//
	// It exists because --json is global: every command accepts the flag, so without a
	// per-command capability a command that does not implement it prints decorated prose
	// and exits 0. That is the worst available outcome. A caller gets no error at
	// the point of the mistake and fails later at parse time, or worse screen-scrapes the
	// prose and appears to work until the wording changes. The dispatcher refuses --json
	// for a command that has not set this, which turns a silent wrong answer into an
	// immediate one.
	//
	// Deliberately opt-in rather than opt-out: a new command that forgets the flag is
	// then honest about not supporting it, whereas a default of true would make it lie.
	JSON bool

	// Writes marks a command that mutates state: it deletes, overwrites or sends something,
	// as opposed to one that only reads and reports. The dispatcher can use it as a guard:
	// ask for confirmation (or require --yes) before running a writer, refuse writers under
	// a --dry-run or read-only switch, and say which commands are safe to script freely.
	//
	// Worth classifying every command on purpose: a test in the tool that lists the writers
	// explicitly makes a new command fail that test until someone decides which it is.
	Writes bool
	// Result is a zero value of the type this command hands to EmitJSON, for a schema command to
	// derive its output contract from.
	//
	// A zero value rather than a schema written by hand, because a hand-maintained schema
	// drifts, and a schema that has drifted is worse than none because a consumer trusts it. Derived from the type, a renamed
	// field changes the schema in the same commit, and the golden files under testdata/schema
	// turn that into a diff someone reviews.
	//
	// Nil for a command that emits a map rather than a struct. That is not a gap to paper over
	// with a description: it means the contract is not typed, so nothing can check it, and the
	// fix is to give the result a type. A schema command can say which commands are in that
	// state.
	Result any

	// Complete offers completion candidates for this command's own arguments. It is the
	// fallback for a command that declares no Pos: when Pos is set, every completer derives
	// the candidates for each position from it (ArgAt) and never calls this.
	//
	// Words is the command line so far with the program name and the command itself removed.
	// The interactive shell passes the words typed; the generated bash, zsh and fish scripts
	// are static, so they call it once with nil when the script is generated and offer the
	// result at every position.
	Complete func(words []string) []string

	// Run is the command. It returns the process exit code, so the dispatcher owns
	// os.Exit and a command can be called from a test without ending the test
	// binary.
	Run func(ctx C, args []string) int
}

// Static is a Values function for a fixed candidate list, so a command can write
// Values: registry.Static("bash", "zsh", "fish") rather than a closure returning a slice.
func Static(values ...string) func() []string {
	return func() []string { return values }
}

// Sketch is the argument sketch shown after the name in the listing and the help
// header: "<topic> [-n N]". It is derived from Pos when the command declares it, so the
// sketch cannot disagree with what completes; otherwise it is the free-form Args string.
func (c Command[C]) Sketch() string {
	if len(c.Pos) == 0 {
		return c.Args
	}
	parts := make([]string, 0, len(c.Pos))
	for _, a := range c.Pos {
		name := a.Name
		if a.Repeats {
			name += "..."
		}
		if a.Optional {
			parts = append(parts, "["+name+"]")
		} else {
			parts = append(parts, "<"+name+">")
		}
	}
	return strings.Join(parts, " ")
}

// ArgAt is the positional argument at a zero-based position, allowing for a last
// argument that repeats. False when the command declares nothing there. The completion
// scripts and the interactive shell use it to offer each word its own argument's values:
// after `config ` the verbs, after `config set ` the keys.
func (c Command[C]) ArgAt(position int) (Arg, bool) {
	if position < len(c.Pos) {
		return c.Pos[position], true
	}
	if n := len(c.Pos); n > 0 && c.Pos[n-1].Repeats {
		return c.Pos[n-1], true
	}
	return Arg{}, false
}

// Candidates is every completion token a command offers anywhere on its line, in a stable
// order: the values of each declared positional argument (or, with no Pos, what Complete
// returns for no words), then every flag form. It is a summary for tests and listings; the
// completers themselves work by position (ArgAt) so that each word is offered only what fits
// there.
//
// Pos wins over Complete, as everywhere: Complete is the fallback for a command whose
// arguments a Pos declaration cannot express. A command that declares neither and has no
// Complete offers only its flags.
func (c Command[C]) Candidates() []string {
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(c.Pos) == 0 && c.Complete != nil {
		for _, v := range c.Complete(nil) {
			add(v)
		}
	}
	for i := range c.Pos {
		for _, v := range c.ValuesAt(i) {
			add(v)
		}
	}
	for _, f := range c.FlagWords() {
		add(f)
	}
	return out
}

// ValuesAt is what completes the positional word at a zero-based position: the values of the
// argument declared there (ArgAt), or with no Pos at all, what Complete returns for no words.
// Nil when nothing is known, which a completer takes as "offer nothing".
func (c Command[C]) ValuesAt(position int) []string {
	if len(c.Pos) == 0 {
		if c.Complete != nil {
			var out []string
			for _, v := range c.Complete(nil) {
				if !strings.HasPrefix(v, "-") {
					out = append(out, v)
				}
			}
			return out
		}
		return nil
	}
	if a, ok := c.ArgAt(position); ok && a.Values != nil {
		return a.Values()
	}
	return nil
}

// FlagWords is every flag form the command offers for completion, NoComplete flags left out.
func (c Command[C]) FlagWords() []string {
	var out []string
	for _, f := range c.Flags {
		if !f.NoComplete {
			out = append(out, f.Names()...)
		}
	}
	return out
}

// ValueFlags is every flag form that takes a value, so a completer can tell that the word
// after it is that value rather than a positional argument.
func (c Command[C]) ValueFlags() []string {
	var out []string
	for _, f := range c.Flags {
		if f.Arg != "" {
			out = append(out, f.Names()...)
		}
	}
	return out
}

// WantsDirectory reports whether any of a command's positional arguments names a path,
// so the generated scripts fall through to filename completion for it.
func (c Command[C]) WantsDirectory() bool {
	for _, a := range c.Pos {
		if a.Directory {
			return true
		}
	}
	return false
}

// HelpLines is the prose body of the help: Details when the command declares it, else
// the free-form Help block split into lines. The argument-value and Options blocks are
// rendered separately by the help printer from Pos and Flags.
func (c Command[C]) HelpLines() []string {
	if len(c.Details) > 0 {
		return c.Details
	}
	if c.Help == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(c.Help, "\n"), "\n")
}

// Table is a tool's command table.
type Table[C any] struct {
	commands map[string]*Command[C]
	aliases  map[string]string
	order    []Group
}

// New is an empty table.
func New[C any]() *Table[C] {
	return &Table[C]{commands: map[string]*Command[C]{}, aliases: map[string]string{}}
}

// SetGroups sets the help groups' print order. Kept explicit rather than alphabetical,
// because the order is a reading order: everyday commands before setup before maintenance.
// A group not named here sorts after every named one.
func (t *Table[C]) SetGroups(order ...Group) { t.order = append([]Group(nil), order...) }

// Groups is the print order SetGroups set.
func (t *Table[C]) Groups() []Group { return append([]Group(nil), t.order...) }

// SetAliases sets alternative names, alias to command: an old name kept after a rename so
// muscle memory and existing notes keep working, or a short form.
func (t *Table[C]) SetAliases(aliases map[string]string) {
	t.aliases = map[string]string{}
	for k, v := range aliases {
		t.aliases[k] = v
	}
}

// Aliases returns the alternative names, sorted.
//
// Exported so an interactive shell can offer them for completion. Someone who learned an old
// name should find that it completes rather than concluding it was removed, and reading the
// real map is the only way to say that without keeping a second copy of it somewhere.
func (t *Table[C]) Aliases() []string {
	out := make([]string, 0, len(t.aliases))
	for name := range t.aliases {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Register adds a command. It panics on a duplicate name, because that is a programming
// error discoverable at startup rather than a runtime condition, and a silently shadowed
// command would be a genuinely confusing bug.
func (t *Table[C]) Register(c Command[C]) {
	if c.Name == "" {
		panic("registry: command with no name")
	}
	if _, dup := t.commands[c.Name]; dup {
		panic(fmt.Sprintf("registry: duplicate command %q", c.Name))
	}
	if c.Run == nil {
		panic(fmt.Sprintf("registry: command %q has no Run", c.Name))
	}
	cp := c
	t.commands[c.Name] = &cp
}

// Lookup finds a command by name or by alias.
func (t *Table[C]) Lookup(name string) *Command[C] {
	if c, ok := t.commands[name]; ok {
		return c
	}
	if target, ok := t.aliases[name]; ok {
		return t.commands[target]
	}
	return nil
}

// Route resolves a subcommand word: the command it names and the arguments after it, or the
// command and args unchanged when the first argument is not one of its subcommands.
func (t *Table[C]) Route(c *Command[C], args []string) (*Command[C], []string) {
	if c == nil || len(args) == 0 || c.Subcommands == nil {
		return c, args
	}
	name, ok := c.Subcommands[args[0]]
	if !ok {
		return c, args
	}
	if sub := t.Lookup(name); sub != nil {
		return sub, args[1:]
	}
	return c, args
}

// All returns every command sorted by group, then Order, then name. Hidden commands are
// included: this is the complete table, used by tests and by a schema command.
func (t *Table[C]) All() []*Command[C] {
	out := make([]*Command[C], 0, len(t.commands))
	for _, c := range t.commands {
		out = append(out, c)
	}
	groupIndex := func(g Group) int {
		for i, x := range t.order {
			if x == g {
				return i
			}
		}
		return len(t.order)
	}
	sort.Slice(out, func(i, j int) bool {
		gi, gj := groupIndex(out[i].Group), groupIndex(out[j].Group)
		if gi != gj {
			return gi < gj
		}
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Visible is All without the hidden commands: what the help listing and the completion
// scripts show. A hidden command is still runnable and still resolves through Lookup; it
// just does not appear in a list of what to run.
func (t *Table[C]) Visible() []*Command[C] {
	all := t.All()
	out := make([]*Command[C], 0, len(all))
	for _, c := range all {
		if !c.Hidden {
			out = append(out, c)
		}
	}
	return out
}

// Names returns every visible command name, sorted. Used by the completion generator and by
// the "unknown command" message, neither of which should offer a hidden command.
func (t *Table[C]) Names() []string {
	var out []string
	for _, c := range t.Visible() {
		out = append(out, c.Name)
	}
	sort.Strings(out)
	return out
}

// InGroup returns the visible commands in one group, in print order.
func (t *Table[C]) InGroup(g Group) []*Command[C] {
	var out []*Command[C]
	for _, c := range t.Visible() {
		if c.Group == g {
			out = append(out, c)
		}
	}
	return out
}

// JSONCommands is the sorted names of every command that honours --json.
//
// Used by the dispatcher when refusing the flag, so the error names the alternatives instead
// of leaving the caller to guess or read the source.
func (t *Table[C]) JSONCommands() []string {
	var out []string
	for name, cmd := range t.commands {
		if cmd.JSON {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Writers is the sorted names of every command that declares Writes, for a guard's message
// ("these commands change state: ...") and for the test that pins each command's class.
func (t *Table[C]) Writers() []string {
	var out []string
	for name, cmd := range t.commands {
		if cmd.Writes {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
