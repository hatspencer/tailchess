// Help: the grouped listing, one command's help, and "did you mean".
//
// Adapting the template: change the footer lines in Usage to point at your own first steps.
// Everything else is rendered from the command table.
package cli

import (
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/kit/ui"
)

// nameColumn is the widest `name <args>` cell that still shares the summary column. A longer
// one gets a line of its own, so one long sketch does not push every summary right.
const nameColumn = 26

// Help is `tchess help [command]`: the listing, or one command in detail.
func Help(ctx *app.Context, words []string) int {
	if len(words) == 0 || words[0] == "help" && len(words) == 1 {
		Usage(ctx)
		return app.ExitOK
	}
	if words[0] == "help" {
		words = words[1:]
	}
	cmd := Table.Lookup(words[0])
	if cmd == nil {
		e := app.Errorf(app.CodeUnknownCommand, app.ExitUsage, "no such command: %s", words[0])
		if guess := nearest(words[0]); guess != "" {
			e = e.WithHint("did you mean: %s help %s?", app.Identity.Name, guess)
		} else {
			e = e.WithHint("try: %s help", app.Identity.Name)
		}
		return ctx.Fail(e)
	}
	cmd, _ = Table.Route(cmd, words[1:])
	PrintHelp(ctx.Out, cmd)
	return app.ExitOK
}

// pad pads plain text to width cells. Padding is done before styling, because %-*s counts
// bytes and a styled string is mostly escape codes.
func pad(s string, width int) string {
	if n := len([]rune(s)); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// Usage prints the banner, the grouped command listing and the global flags.
func Usage(ctx *app.Context) {
	out := ctx.Out
	name := app.Identity.Name
	out.Banner("")
	out.Plain("%s", ui.ContextLine(ctx.Version))
	out.Plain("")
	out.Plain("Usage: %s %s", ui.StyleCyan.Render(name), "[global flags] <command> [args]")

	for _, g := range Table.Groups() {
		cmds := Table.InGroup(g)
		if len(cmds) == 0 {
			continue
		}
		out.Plain("\n%s", ui.StyleBold.Render(string(g)))
		for _, c := range cmds {
			left := strings.TrimSpace(c.Name + " " + c.Sketch())
			if len([]rune(left)) > nameColumn {
				out.Plain("  %s", left)
				out.Plain("  %s %s", strings.Repeat(" ", nameColumn), c.Summary)
				continue
			}
			out.Plain("  %s %s", pad(left, nameColumn), c.Summary)
		}
	}

	out.Plain("\n%s", ui.StyleBold.Render("Global flags (before or after the command)"))
	for _, g := range globals {
		out.Plain("  %s %s", pad(globalLeft(g), nameColumn), g.Help)
	}
	out.Plain("")
	out.Plain("  Run %s for a command's details, %s when something misbehaves.",
		ui.StyleCyan.Render(name+" help <command>"), ui.StyleCyan.Render(name+" doctor"))
	out.Plain("")
}

func globalLeft(g globalFlag) string {
	s := "    "
	if g.Short != "" {
		s = "-" + g.Short + ", "
	}
	s += "--" + g.Long
	if g.Arg != "" {
		s += " <" + g.Arg + ">"
	}
	return s
}

// PrintHelp prints one command's help: name and sketch, summary, the prose, the values each
// positional argument takes, the options, and what the command promises (--json,
// confirmation, interactive).
func PrintHelp(out *ui.Printer, c *Command) {
	out.Plain("")
	head := ui.StyleBold.Render(app.Identity.Name + " " + routeName(c))
	if sk := c.Sketch(); sk != "" {
		head += " " + ui.StyleDim.Render(sk)
	}
	out.Plain("  %s", head)
	out.Plain("  %s", ui.StyleGreen.Render(c.Summary))

	if lines := c.HelpLines(); len(lines) > 0 {
		out.Plain("")
		for _, line := range lines {
			if line == "" {
				out.Plain("")
				continue
			}
			out.Plain("  %s", line)
		}
	}

	// One block per positional argument with known values, so the reader sees what <shell>
	// accepts without running it and reading an error. An open list says so, because listing
	// values that are not the whole set silently teaches them as the only ones.
	for _, arg := range c.Pos {
		if arg.Values == nil {
			continue
		}
		values := arg.Values()
		if len(values) == 0 {
			continue
		}
		label := arg.Name + ":"
		if !arg.Closed {
			label = arg.Name + " (other values work too):"
		}
		out.Plain("")
		out.Plain("  %s", ui.StyleBold.Render(label))
		out.Plain("    %s", ui.StyleCyan.Render(strings.Join(values, "  ")))
	}

	if len(c.Flags) > 0 {
		out.Plain("")
		out.Plain("  %s", ui.StyleBold.Render("Options"))
		width := 0
		for _, f := range c.Flags {
			width = max(width, len(flagLeft(f)))
		}
		for _, f := range c.Flags {
			out.Plain("    %s  %s", ui.StyleCyan.Render(pad(flagLeft(f), width)), f.Help)
		}
	}

	var notes []string
	if c.JSON {
		notes = append(notes, "Supports --json: one document on stdout (see: "+app.Identity.Name+" schema "+c.Name+").")
	}
	if c.Writes {
		notes = append(notes, "Changes things: asks first on a terminal; elsewhere needs --yes.")
	}
	if c.Interactive {
		notes = append(notes, "Interactive: needs a terminal.")
	}
	if len(notes) > 0 {
		out.Plain("")
		for _, n := range notes {
			out.Plain("  %s", ui.StyleDim.Render(n))
		}
	}
	out.Plain("")
}

// routeName is the words that reach a routed command ("config show" for a hidden
// config-show), or its own name.
func routeName(c *Command) string {
	for _, p := range Table.All() {
		for word, target := range p.Subcommands {
			if target == c.Name {
				return p.Name + " " + word
			}
		}
	}
	return c.Name
}

// flagLeft is the left column of an Options row: "-n, --count <n>".
func flagLeft(f Flag) string {
	// Long-only flags are indented past where "-x, " would be, so the long names line up.
	name := "    "
	if f.Short != "" {
		name = "-" + f.Short
		if f.Long != "" {
			name += ", "
		}
	}
	if f.Long != "" {
		name += "--" + f.Long
	}
	if f.Arg != "" {
		name += " <" + f.Arg + ">"
	}
	return name
}

// nearest is the closest command to a mistyped one, or "" when nothing is close enough. A wrong
// suggestion is worse than none, so the bar is a prefix match or at most two edits. Aliases
// count, resolved to the command they name, so the hint always names something `help`
// documents.
func nearest(typed string) string {
	if typed == "" {
		return ""
	}
	candidates := append(Table.Names(), Table.Aliases()...)
	best, bestDist := "", 1<<31-1
	for _, name := range candidates {
		if strings.HasPrefix(name, typed) {
			return resolve(name)
		}
		if d := distance(typed, name); d < bestDist {
			best, bestDist = name, d
		}
	}
	if bestDist > 2 {
		return ""
	}
	return resolve(best)
}

func resolve(name string) string {
	if c := Table.Lookup(name); c != nil {
		return c.Name
	}
	return name
}

// distance is the Levenshtein edit distance.
func distance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			curr[j] = min(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}

// HelpText renders a command's help as text, for tests and for the shell.
func HelpText(c *Command) string {
	var b strings.Builder
	PrintHelp(ui.New(&b), c)
	return b.String()
}
