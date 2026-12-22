package shell

import (
	"context"
	"sort"
	"strings"

	"tailchess/internal/kit/registry"
)

// FromTable is the shell's command list derived from a registry table, so the shell offers
// exactly what the command line has: the visible commands in help order, their aliases, their
// sketches and summaries, completion from their subcommands, positional values and flags, the
// mutating guard from Writes (resolved through subcommands, so a `delete` subcommand asks while a
// `list` beside it does not), and Interactive commands as Screen commands.
//
// run, when not nil, runs each command in this process (Command.Run) and is handed the command
// the line resolved to, subcommand routing done. Nil runs every command as a child of this
// binary. Commands named in skip are left out: the command that opens the shell, for one.
func FromTable[C any](t *registry.Table[C], run func(ctx context.Context, cmd *registry.Command[C], args []string, io IO) int, skip ...string) []Command {
	aliases := map[string][]string{}
	for _, a := range t.Aliases() {
		if c := t.Lookup(a); c != nil {
			aliases[c.Name] = append(aliases[c.Name], a)
		}
	}
	var out []Command
	for _, c := range t.Visible() {
		if contains(skip, c.Name) {
			continue
		}
		c := c
		sc := Command{
			Name:     c.Name,
			Aliases:  aliases[c.Name],
			Args:     c.Sketch(),
			Summary:  c.Summary,
			Screen:   c.Interactive,
			Complete: tableCompleter(t, c),
			Writes: func(args []string) bool {
				sub, _ := t.Route(c, args)
				return sub.Writes
			},
		}
		if run != nil {
			sc.Run = func(ctx context.Context, io IO, args []string) int {
				sub, rest := t.Route(c, args)
				return run(ctx, sub, rest, io)
			}
		}
		out = append(out, sc)
	}
	return out
}

// tableCompleter completes a command's words from its registry entry: the subcommand word
// first, then flags when the word starts with a dash, nothing after a flag that takes a value,
// and otherwise the positional argument at that position (or the command's own Complete).
func tableCompleter[C any](t *registry.Table[C], c *registry.Command[C]) func(words []string, partial string) []string {
	return func(words []string, partial string) []string {
		cmd := c
		if len(cmd.Subcommands) > 0 {
			if len(words) == 0 && !strings.HasPrefix(partial, "-") {
				names := make([]string, 0, len(cmd.Subcommands))
				for w := range cmd.Subcommands {
					names = append(names, w)
				}
				sort.Strings(names)
				return names
			}
			if sub, rest := t.Route(cmd, words); sub != cmd {
				cmd, words = sub, rest
			}
		}
		if strings.HasPrefix(partial, "-") {
			var out []string
			for _, f := range cmd.Flags {
				if !f.NoComplete {
					out = append(out, f.Names()...)
				}
			}
			return out
		}
		pos := 0
		for i := 0; i < len(words); i++ {
			if !strings.HasPrefix(words[i], "-") || words[i] == "-" {
				pos++
				continue
			}
			if f, ok := flagNamed(cmd.Flags, words[i]); ok && f.Arg != "" && !strings.Contains(words[i], "=") {
				if i == len(words)-1 {
					// The word being typed is this flag's value: nothing to offer.
					return nil
				}
				i++
			}
		}
		if cmd.Complete != nil && len(cmd.Pos) == 0 {
			return cmd.Complete(words)
		}
		if a, ok := cmd.ArgAt(pos); ok && a.Values != nil {
			return a.Values()
		}
		return nil
	}
}

func flagNamed(flags []registry.Flag, word string) (registry.Flag, bool) {
	word, _, _ = strings.Cut(word, "=")
	for _, f := range flags {
		for _, n := range f.Names() {
			if n == word {
				return f, true
			}
		}
	}
	return registry.Flag{}, false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
