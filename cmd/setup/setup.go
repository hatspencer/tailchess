// Package setupcmd is `tchess setup`, the first-run wizard: it walks the settings that matter,
// offers the current values as defaults, and saves them in one write at the end.
//
// The question for each key is derived from its type in the config key table (a yes/no for
// Bool, a choice for Enum). The keys not asked here have defaults that suit a newcomer.
//
// The rules: safe to re-run (existing values are the defaults) and safe to abort (answers are
// collected first and written once at the very end, so Ctrl-C halfway writes nothing). It
// needs a person at a terminal and says so rather than hanging on a question nobody sees.
package setupcmd

import (
	"fmt"
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
)

// steps are the keys the wizard asks for, in order. A tool with no animation (app.Layout) has
// no `animations` setting, so the wizard does not ask for it.
var steps = present("name", "mode", "time", "theme", app.AnimationSetting)

func present(names ...string) []string {
	var out []string
	for _, n := range names {
		if _, ok := config.Lookup(n); ok {
			out = append(out, n)
		}
	}
	return out
}

func init() {
	cli.Register(cli.Command{
		Name:    "setup",
		Summary: "First-run wizard: answer a few questions, save once",
		Details: []string{
			"Asks for each setting in turn, offering what you have now as the default, so",
			"pressing Enter throughout keeps everything. Nothing is written until the end:",
			"Ctrl-C at any point leaves the file as it was.",
			"",
			"It asks for your name, the game mode and time you usually play, the colour",
			"theme and the animations. You can play without it: every setting has a default.",
			"",
			"Re-run it any time. For one setting at a time use: " + app.Identity.Name + " config set",
		},
		Group:       cli.GroupStart,
		Order:       10,
		Interactive: true,
		Run:         run,
	})
}

func run(ctx *app.Context, args []string) int {
	if len(args) > 0 {
		return ctx.Usage("setup takes no arguments")
	}
	if !ctx.Terminal {
		return ctx.Fail(app.Errorf(app.CodeNotTerminal, app.ExitUsage, "setup asks questions and needs a terminal").
			WithHint("set values directly instead: %s config set <key> <value>", app.Identity.Name))
	}
	out := ctx.Out
	out.Banner("setup")
	out.Note("Press Enter to keep the value in brackets. Ctrl-C to stop; nothing is saved until the end.")
	out.Plain("")

	answers, err := Ask(ctx.Prompt(), ctx.Cfg, out)
	if prompt.Cancelled(err) {
		out.Plain("")
		out.Warn("setup aborted, nothing written")
		return app.ExitInterrupted
	}
	if err != nil {
		return ctx.Fail(err)
	}

	out.Plain("")
	rows := make([][2]string, 0, len(steps))
	for _, name := range steps {
		k, _ := config.Lookup(name)
		rows = append(rows, [2]string{name, config.Display(config.Value{Key: k, Value: answers[name]})})
	}
	out.Fields(rows)
	out.Plain("")
	save, err := ctx.Prompt().YesNo("Save these to "+ctx.Cfg.FilePath()+"?", true)
	if err != nil || !save {
		out.Warn("not saved, nothing written")
		if prompt.Cancelled(err) {
			return app.ExitInterrupted
		}
		return app.ExitOK
	}
	if err := config.WriteAll(ctx.Cfg.FilePath(), answers); err != nil {
		return ctx.Fail(err)
	}
	out.OK("saved %s", ctx.Cfg.FilePath())
	out.Plain("")
	out.Plain("  Next: %s checks everything is in place, then %s starts a game.",
		ui.StyleCyan.Render(app.Identity.Name+" doctor"), ui.StyleCyan.Render(app.Identity.Name))
	out.Plain("")
	return app.ExitOK
}

// Ask walks the steps and returns the answers, validated. It writes nothing. Exported so a
// test can drive it with a scripted reader.
func Ask(r app.Asker, cfg *config.Config, out *ui.Printer) (map[string]string, error) {
	answers := map[string]string{}
	for _, name := range steps {
		k, ok := config.Lookup(name)
		if !ok {
			return nil, fmt.Errorf("setup step %q is not a config key", name)
		}
		// The file's own value is the default, not the resolved one: offering an exported
		// variable's value as "your setting" would write it into the file.
		def := cfg.FileValue(name)
		if def == "" {
			def = k.Default
		}
		v, err := askKey(r, k, def, out)
		if err != nil {
			return nil, err
		}
		answers[name] = v
	}
	return answers, nil
}

// askKey asks one question in the form the key's type calls for, and asks again (up to three
// times) when the answer does not validate.
func askKey(r app.Asker, k config.Key, def string, out *ui.Printer) (string, error) {
	question := k.Help
	for try := 0; try < 3; try++ {
		var raw string
		var err error
		switch {
		case k.Type == config.Bool:
			d, _ := config.ParseBool(def)
			var yes bool
			yes, err = r.YesNo(question+"?", d)
			raw = map[bool]string{true: "on", false: "off"}[yes]
		case k.Type == config.Enum && k.Values != nil:
			raw, err = r.Ask(question+" ("+strings.Join(k.Values(), ", ")+")", def)
		default:
			raw, err = r.Ask(question, def)
		}
		if err != nil {
			return "", err
		}
		v, err := k.Check(raw)
		if err == nil {
			return v, nil
		}
		out.Warn("%v", err)
	}
	return "", fmt.Errorf("no valid answer for %s", k.Name)
}
