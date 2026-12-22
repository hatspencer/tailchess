// Package completion generates the shell completion scripts.
//
// It is generated from the registry rather than maintained as a file, which closes the gap a
// hand-written script has: it carries its own list of command names and per-command flags, so
// adding a command means remembering to edit it, and forgetting produces a command that works
// but cannot be completed. Here the list cannot be wrong, because it is the same table the
// dispatcher routes on.
//
// It is a library rather than part of a command because the installer writes the script too,
// and having the command own it would make install depend on a command package.
//
// What it generates:
//
//   - Bash: one script that also serves zsh through bashcompinit (a native zsh completion
//     would be a second thing to keep in step).
//   - Fish: a native script (fish has no bashcompinit), with each command's summary as its
//     description.
//
// Both complete by position. They walk the words before the cursor the way the dispatcher
// reads them: global flags and the values of those that take one are skipped wherever they
// stand, so `tchess --theme paper <TAB>` still offers commands; the first other word is the
// command (an alias resolved); a subcommand word right after it switches to that command; the
// command's own flags, and the value after one that takes a value, are skipped; every other
// word is a positional argument. The word under the cursor is then offered only what its
// position declares (registry.Command.ArgAt): after `tchess config ` the verbs, after
// `tchess config set ` the keys. After a flag that takes a value nothing is offered, a dash
// offers the command's flags and the globals, and a Directory argument completes paths.
//
// Candidates are baked in when the script is generated (Values functions run then, and a
// Complete function once with no words), so the installer regenerates it on every install and
// update. Hidden commands and NoComplete flags are never offered.
//
//	spec := completion.Spec[*app.Context]{Table: cli.Table, Globals: []completion.Global{
//		{Long: "json", Help: "Machine-readable output"},
//	}}
//	fmt.Print(completion.Bash(spec))
package completion

import (
	"fmt"
	"sort"
	"strings"

	"tailchess/internal/kit/registry"
	"tailchess/internal/kit/tool"
)

// Global is one flag the dispatcher reads wherever it appears, such as -p/--profile or --json.
// Completion offers it anywhere and skips its value when it scans back for the command word.
type Global struct {
	// Long and Short are the forms without dashes.
	Long  string
	Short string
	// Help is the fish description.
	Help string
	// Values completes the flag's value. Nil with Directory false means a boolean flag.
	Values func() []string
	// Directory completes the value from the filesystem as a directory.
	Directory bool
}

func (g Global) takesValue() bool { return g.Values != nil || g.Directory }

func (g Global) forms() []string {
	var out []string
	if g.Short != "" {
		out = append(out, "-"+g.Short)
	}
	if g.Long != "" {
		out = append(out, "--"+g.Long)
	}
	return out
}

// Standard is the globals every kit tool takes: --no-color, -h/--help and -v/--version.
func Standard() []Global {
	return []Global{
		{Long: "no-color", Help: "Plain output, no ANSI escapes"},
		{Long: "help", Short: "h", Help: "Help"},
		{Long: "version", Short: "v", Help: "Print the version"},
	}
}

// Spec is what a script is generated from.
type Spec[C any] struct {
	// Name is the binary; defaults to tool.Name().
	Name string
	// Table is the tool's command table.
	Table *registry.Table[C]
	// Globals are the flags read before the command, in the order offered. Standard() is
	// appended when Globals does not already name --help.
	Globals []Global
}

func (s Spec[C]) name() string {
	if s.Name != "" {
		return s.Name
	}
	return tool.Name()
}

func (s Spec[C]) globals() []Global {
	out := append([]Global(nil), s.Globals...)
	for _, g := range out {
		if g.Long == "help" {
			return out
		}
	}
	return append(out, Standard()...)
}

func (s Spec[C]) sorted() []*registry.Command[C] {
	cmds := s.Table.Visible()
	sort.Slice(cmds, func(i, j int) bool { return cmds[i].Name < cmds[j].Name })
	return cmds
}

// funcName is the bash function: _tchess_completions. A dash is not valid in a bash name.
func funcName(name string) string {
	return "_" + strings.ReplaceAll(name, "-", "_") + "_completions"
}

// slot is what one position of one command completes to.
type slot struct {
	cmd string
	// pos is the position as a pattern: "0", "1", or "*" for every position from a repeating
	// argument on (and for a command that completes from Complete at every position).
	pos       string
	words     []string
	directory bool
	// from is where a "*" slot starts: the position after a repeating argument's own, or 0.
	from int
}

// model is everything both generators need, computed once from the table.
type model struct {
	name     string
	commands []string
	globals  []Global
	// globalValued is every form of a global flag that takes a value.
	globalValued []string
	// aliases maps an alias to the command it runs.
	aliases [][2]string
	// valued is "cmd flag" for every command flag that takes a value.
	valued []string
	// subs is "parent word" -> target, for subcommand routing.
	subs [][3]string
	// flags is each command's flag forms.
	flags map[string][]string
	slots []slot
	// order is the commands that have flags or slots, sorted.
	order []string
}

func build[C any](s Spec[C]) model {
	m := model{name: s.name(), commands: s.Table.Names(), globals: s.globals(), flags: map[string][]string{}}
	for _, g := range m.globals {
		if g.takesValue() {
			m.globalValued = append(m.globalValued, g.forms()...)
		}
	}
	for _, a := range s.Table.Aliases() {
		if c := s.Table.Lookup(a); c != nil && !c.Hidden {
			m.aliases = append(m.aliases, [2]string{a, c.Name})
		}
	}
	// Subcommand targets are usually hidden (they are reached through their parent), so the
	// whole table is walked, not only the visible commands.
	seen := map[string]bool{}
	for _, c := range s.Table.All() {
		if c.Hidden && !isTarget(s, c.Name) {
			continue
		}
		for _, f := range c.ValueFlags() {
			m.valued = append(m.valued, c.Name+" "+f)
		}
		if fw := c.FlagWords(); len(fw) > 0 {
			m.flags[c.Name] = fw
		}
		words := sortedKeys(c.Subcommands)
		for _, w := range words {
			m.subs = append(m.subs, [3]string{c.Name, w, c.Subcommands[w]})
		}
		switch {
		case len(c.Pos) == 0 && c.Complete != nil:
			m.slots = append(m.slots, slot{cmd: c.Name, pos: "*", words: append(words, c.ValuesAt(0)...)})
		case len(c.Pos) == 0 && len(words) > 0:
			m.slots = append(m.slots, slot{cmd: c.Name, pos: "0", words: words})
		}
		for i, a := range c.Pos {
			sl := slot{cmd: c.Name, pos: fmt.Sprint(i), words: c.ValuesAt(i), directory: a.Directory}
			if i == 0 {
				sl.words = append(append([]string(nil), words...), sl.words...)
			}
			if len(sl.words) == 0 && !sl.directory {
				continue
			}
			m.slots = append(m.slots, sl)
			if a.Repeats && i == len(c.Pos)-1 {
				// The specific positions come first in the generated case, so this arm only
				// catches the repeats.
				sl.pos, sl.from = "*", i+1
				m.slots = append(m.slots, sl)
			}
		}
		if len(m.flags[c.Name]) > 0 && !seen[c.Name] {
			seen[c.Name] = true
			m.order = append(m.order, c.Name)
		}
	}
	sort.Strings(m.order)
	return m
}

func isTarget[C any](s Spec[C], name string) bool {
	for _, c := range s.Table.All() {
		for _, t := range c.Subcommands {
			if t == name {
				return true
			}
		}
	}
	return false
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Bash returns the bash completion script, which zsh also loads through bashcompinit. One
// implementation, both shells: a native zsh completion would be a second thing to keep in step.
func Bash[C any](s Spec[C]) string {
	m := build(s)
	var b strings.Builder
	fn := funcName(m.name)
	var globalForms []string
	for _, g := range m.globals {
		globalForms = append(globalForms, g.forms()...)
	}

	fmt.Fprintf(&b, `# %[1]s CLI tab-completion (bash and zsh).
#
# Generated by: %[1]s completion bash
# Do not edit: regenerate it after an update so newly added commands complete.
#
# In zsh this goes through bashcompinit, which is why it is written as a bash
# completion function rather than a native zsh one.

if [ -n "${ZSH_VERSION:-}" ]; then
  autoload -Uz compinit && compinit -u 2>/dev/null
  autoload -Uz bashcompinit && bashcompinit
fi

%[2]s() {
  local cur prev
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  local commands=%[3]q
  local globals=%[4]q

  # The value of a global flag immediately to the left.
  case "$prev" in
`, m.name, fn, strings.Join(m.commands, " "), strings.Join(globalForms, " "))
	for _, g := range m.globals {
		if !g.takesValue() {
			continue
		}
		arm := strings.Join(g.forms(), "|")
		if g.Directory {
			fmt.Fprintf(&b, "    %s)\n      COMPREPLY=($(compgen -d -- \"$cur\")); return ;;\n", arm)
			continue
		}
		fmt.Fprintf(&b, "    %s)\n      COMPREPLY=($(compgen -W %q -- \"$cur\")); return ;;\n",
			arm, strings.Join(g.Values(), " "))
	}
	b.WriteString(`  esac

  # Walk the words before the cursor as the dispatcher reads them: skip global flags and
  # their values, take the first other word as the command, follow a subcommand word, skip
  # the command's own flags and their values, and count what is left as positional words.
  local i w cmd="" pos=0 skip=0
  for (( i=1; i<COMP_CWORD; i++ )); do
    w="${COMP_WORDS[i]}"
    if [ "$skip" = 1 ]; then skip=0; continue; fi
`)
	if len(m.globalValued) > 0 {
		fmt.Fprintf(&b, "    case \"$w\" in\n      %s) skip=1; continue ;;\n    esac\n", strings.Join(m.globalValued, "|"))
	}
	b.WriteString(`    if [ -z "$cmd" ]; then
      case "$w" in
        -*) ;;
        *) cmd="$w" ;;
      esac
      continue
    fi
`)
	if len(m.valued) > 0 {
		fmt.Fprintf(&b, "    case \"$cmd $w\" in\n      %s) skip=1; continue ;;\n    esac\n", bashAlternatives(m.valued))
	}
	b.WriteString(`    case "$w" in
      -*) continue ;;
    esac
`)
	if len(m.subs) > 0 {
		b.WriteString("    if [ \"$pos\" = 0 ]; then\n      case \"$cmd $w\" in\n")
		for _, sub := range m.subs {
			fmt.Fprintf(&b, "        %q) cmd=%s; continue ;;\n", sub[0]+" "+sub[1], sub[2])
		}
		b.WriteString("      esac\n    fi\n")
	}
	b.WriteString("    pos=$((pos + 1))\n  done\n")
	if len(m.aliases) > 0 {
		b.WriteString("  case \"$cmd\" in\n")
		for _, a := range m.aliases {
			fmt.Fprintf(&b, "    %s) cmd=%s ;;\n", a[0], a[1])
		}
		b.WriteString("  esac\n")
	}
	b.WriteString(`
  # The word being typed is the value of a command flag: nothing to offer.
  if [ "$skip" = 1 ]; then
    COMPREPLY=()
    return
  fi
  if [ -z "$cmd" ]; then
    case "$cur" in
      -*) COMPREPLY=($(compgen -W "$globals" -- "$cur")) ;;
      *) COMPREPLY=($(compgen -W "$commands" -- "$cur")) ;;
    esac
    return
  fi

  local words=""
  case "$cur" in
    -*)
      case "$cmd" in
`)
	for _, c := range m.order {
		if fw := m.flags[c]; len(fw) > 0 {
			fmt.Fprintf(&b, "        %s) words=%q ;;\n", c, strings.Join(fw, " "))
		}
	}
	b.WriteString(`      esac
      COMPREPLY=($(compgen -W "$words $globals" -- "$cur"))
      return ;;
  esac

  case "$cmd:$pos" in
`)
	for _, sl := range m.slots {
		pat := sl.cmd + ":" + sl.pos
		if sl.directory {
			fmt.Fprintf(&b, "    %s) COMPREPLY=($(compgen -f -- \"$cur\")); return ;;\n", pat)
			continue
		}
		fmt.Fprintf(&b, "    %s) words=%q ;;\n", pat, strings.Join(sl.words, " "))
	}
	fmt.Fprintf(&b, `  esac
  COMPREPLY=($(compgen -W "$words" -- "$cur"))
}

complete -F %s %s
`, fn, m.name)
	return b.String()
}

// bashAlternatives is a case pattern matching any of the words exactly, each quoted.
func bashAlternatives(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = fmt.Sprintf("%q", w)
	}
	return strings.Join(out, "|")
}

// Fish returns the fish completion script.
//
// Fish gets a native script rather than a bash shim because it has no bashcompinit
// equivalent. Its conditions all go through one generated function, __<tool>_complete_at, which
// walks the line the same way the bash script does and answers "is the cursor at position N of
// command C".
func Fish[C any](s Spec[C]) string {
	m := build(s)
	at := "__" + m.name + "_complete_at"
	var b strings.Builder
	fmt.Fprintf(&b, "# %s CLI completion for fish.\n", m.name)
	fmt.Fprintf(&b, "#\n# Generated by: %s completion fish\n", m.name)
	fmt.Fprintf(&b, "# Install with: %[1]s completion fish > ~/.config/fish/completions/%[1]s.fish\n\n", m.name)

	fmt.Fprintf(&b, `# %[1]s C [N]: the line names command C ('' for none yet) and the cursor is at its
# positional word N (N+ for N or later). The walk matches the bash script's.
function %[1]s
    set -l tokens (commandline -opc)
    set -e tokens[1]
    set -l cmd ''
    set -l pos 0
    set -l skip 0
    for w in $tokens
        if test $skip -eq 1
            set skip 0
            continue
        end
`, at)
	if len(m.globalValued) > 0 {
		fmt.Fprintf(&b, "        switch $w\n            case %s\n                set skip 1\n                continue\n        end\n",
			fishWords(m.globalValued))
	}
	b.WriteString(`        if test -z "$cmd"
            if not string match -q -- '-*' $w
                set cmd $w
            end
            continue
        end
`)
	if len(m.valued) > 0 {
		fmt.Fprintf(&b, "        switch \"$cmd $w\"\n            case %s\n                set skip 1\n                continue\n        end\n",
			fishWords(m.valued))
	}
	b.WriteString(`        if string match -q -- '-*' $w
            continue
        end
`)
	if len(m.subs) > 0 {
		b.WriteString("        if test $pos -eq 0\n            switch \"$cmd $w\"\n")
		for _, sub := range m.subs {
			fmt.Fprintf(&b, "                case %s\n                    set cmd %s\n                    continue\n",
				fishQuote(sub[0]+" "+sub[1]), sub[2])
		}
		b.WriteString("            end\n        end\n")
	}
	b.WriteString("        set pos (math $pos + 1)\n    end\n")
	if len(m.aliases) > 0 {
		b.WriteString("    switch $cmd\n")
		for _, a := range m.aliases {
			fmt.Fprintf(&b, "        case %s\n            set cmd %s\n", fishQuote(a[0]), a[1])
		}
		b.WriteString("    end\n")
	}
	b.WriteString(`    test $skip -eq 0; or return 1
    test "$cmd" = "$argv[1]"; or return 1
    set -q argv[2]; or return 0
    switch $argv[2]
        case '*+'
            test $pos -ge (string trim -r -c + -- $argv[2])
        case '*'
            test $pos -eq $argv[2]
    end
end

`)

	fmt.Fprintf(&b, "complete -c %s -f\n", m.name)
	for _, g := range m.globals {
		line := "complete -c " + m.name
		if g.Short != "" {
			line += " -s " + g.Short
		}
		if g.Long != "" {
			line += " -l " + g.Long
		}
		if g.Help != "" {
			line += " -d " + fishQuote(g.Help)
		}
		switch {
		case g.Directory:
			line += " -x -a '(__fish_complete_directories)'"
		case g.Values != nil:
			line += " -x -a " + fishQuote(strings.Join(g.Values(), " "))
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")

	for _, cmd := range s.sorted() {
		fmt.Fprintf(&b, "complete -c %s -n %s -a %s -d %s\n",
			m.name, fishQuote(at+" ''"), fishQuote(cmd.Name), fishQuote(cmd.Summary))
	}
	b.WriteString("\n")
	for _, c := range s.Table.All() {
		if c.Hidden && !isTarget(s, c.Name) {
			continue
		}
		in := fishQuote(at + " " + c.Name)
		for _, f := range c.Flags {
			if f.NoComplete {
				continue
			}
			line := fmt.Sprintf("complete -c %s -n %s", m.name, in)
			if f.Short != "" {
				line += " -s " + f.Short
			}
			if f.Long != "" {
				line += " -l " + f.Long
			}
			if f.Arg != "" {
				line += " -x"
			}
			if f.Help != "" {
				line += " -d " + fishQuote(f.Help)
			}
			b.WriteString(line + "\n")
		}
	}
	for _, sl := range m.slots {
		pos := sl.pos
		if pos == "*" {
			pos = fmt.Sprint(sl.from) + "+"
		}
		cond := fishQuote(at + " " + sl.cmd + " " + pos)
		if sl.directory {
			fmt.Fprintf(&b, "complete -c %s -n %s -a '(__fish_complete_path)'\n", m.name, cond)
			continue
		}
		if len(sl.words) > 0 {
			fmt.Fprintf(&b, "complete -c %s -n %s -a %s\n", m.name, cond, fishQuote(strings.Join(sl.words, " ")))
		}
	}
	return b.String()
}

// fishWords is a fish case list matching any of the words exactly, each quoted.
func fishWords(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = fishQuote(w)
	}
	return strings.Join(out, " ")
}

func fishQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}
