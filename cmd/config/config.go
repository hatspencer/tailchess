// Package configcmd is `tchess config`: show every setting with where its value came from,
// read one, set or unset one, open the file in an editor, or print its path.
//
// Adapting the template: nothing to change; the keys come from internal/config.Keys.
//
// "Where it came from" is the point. A value nobody can account for is what sends someone
// editing the wrong file, so show names the flag, the variable or the file behind each value,
// and set warns when something above the file still overrides what it just wrote.
package configcmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/secrets"
	"tailchess/internal/kit/ui"
)

var verbs = []string{"show", "get", "set", "unset", "edit", "path"}

// Setting is one key in the JSON document. A secret's value is never included; Set says
// whether it has one.
type Setting struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Set     bool   `json:"set"`
	Source  string `json:"source"`
	Origin  string `json:"origin"`
	Env     string `json:"env"`
	Default string `json:"default"`
	Secret  bool   `json:"secret"`
	Help    string `json:"help"`
}

// Result is `config --json`, whichever verb ran.
type Result struct {
	Path     string    `json:"path"`
	Exists   bool      `json:"exists"`
	Values   []Setting `json:"values"`
	Problems []string  `json:"problems"`
}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "config",
		Summary: "Show, get, set or edit settings",
		Pos: []cli.Arg{
			{Name: "verb", Values: func() []string { return verbs }, Closed: true, Optional: true},
			{Name: "key", Values: config.Names, Closed: true, Optional: true},
		},
		Details: []string{
			name + " config                   every setting, its value and where it came from",
			name + " config get <key>         one value, bare, for scripts",
			name + " config set <key> <value> write it to the file",
			name + " config unset <key>       remove it; the default applies again",
			name + " config edit              open the file in $VISUAL or $EDITOR",
			name + " config path              print the file's location",
			"",
			"Precedence, highest first: a flag, the environment (" + config.Keys[0].Env() + " and so on),",
			"the file, the built-in default. What each key does: " + name + " guide configuration",
		},
		Group:  cli.GroupSettings,
		Order:  10,
		JSON:   true,
		Result: Result{},
		Run:    run,
	})
}

func run(ctx *app.Context, args []string) int {
	verb := "show"
	if len(args) > 0 {
		verb, args = args[0], args[1:]
	}
	switch verb {
	case "show":
		if len(args) > 0 {
			return ctx.Usage("config show takes no arguments")
		}
		return show(ctx)
	case "get":
		if len(args) != 1 {
			return ctx.Usage("usage: %s config get <key>", app.Identity.Name)
		}
		return get(ctx, args[0])
	case "set":
		return set(ctx, args)
	case "unset":
		if len(args) != 1 {
			return ctx.Usage("usage: %s config unset <key>", app.Identity.Name)
		}
		return unset(ctx, args[0])
	case "edit":
		return edit(ctx)
	case "path":
		if ctx.JSON() {
			return ctx.EmitJSON(Result{Path: ctx.Cfg.FilePath(), Exists: ctx.Cfg.Exists(), Values: []Setting{}, Problems: []string{}})
		}
		_, _ = fmt.Fprintln(ctx.Stdout, ctx.Cfg.FilePath())
		return app.ExitOK
	}
	return ctx.Usage("unknown verb %q: choose %s", verb, strings.Join(verbs, ", "))
}

func setting(v config.Value) Setting {
	s := Setting{Key: v.Key.Name, Value: v.Value, Set: v.Value != "", Source: string(v.Source),
		Origin: v.Origin, Env: v.Key.Env(), Default: v.Key.Default, Secret: v.Key.Secret, Help: v.Key.Help}
	if v.Key.Secret {
		s.Value = ""
	}
	return s
}

func result(cfg *config.Config, values []config.Value) Result {
	r := Result{Path: cfg.FilePath(), Exists: cfg.Exists(), Values: []Setting{}, Problems: cfg.Problems()}
	if r.Problems == nil {
		r.Problems = []string{}
	}
	if err := cfg.Err(); err != nil {
		r.Problems = append(r.Problems, err.Error())
	}
	for _, v := range values {
		r.Values = append(r.Values, setting(v))
	}
	return r
}

func show(ctx *app.Context) int {
	cfg := ctx.Cfg
	if ctx.JSON() {
		return ctx.EmitJSON(result(cfg, cfg.All()))
	}
	out := ctx.Out
	caption := cfg.FilePath()
	if !cfg.Exists() {
		caption += " (not created yet)"
	}
	out.Section("Settings", caption)
	rows := [][]string{}
	for _, v := range cfg.All() {
		src := string(v.Source)
		switch v.Source {
		case config.FromEnv, config.FromFlag, config.FromStore:
			src += " " + v.Origin
		}
		val := config.Display(v)
		if v.Source == config.FromDefault {
			val = ui.StyleDim.Render(val)
		} else {
			val = ui.StyleBold.Render(val)
		}
		rows = append(rows, []string{v.Key.Name, val, ui.StyleDim.Render(src)})
	}
	out.Listing(rows)
	if err := cfg.Err(); err != nil {
		out.Plain("")
		out.Warn("could not read the file, defaults in force: %v", err)
	}
	for _, p := range cfg.Problems() {
		out.Warn("ignored: %s", p)
	}
	out.Plain("")
	out.Note("set one with: %s config set <key> <value>   (what each key does: %s guide configuration)", app.Identity.Name, app.Identity.Name)
	return app.ExitOK
}

func lookup(ctx *app.Context, name string) (config.Key, int, bool) {
	k, ok := config.Lookup(name)
	if !ok {
		return k, ctx.Fail(app.Errorf(app.CodeNotFound, app.ExitFailure, "unknown setting %q", name).
			WithHint("settings: %s", strings.Join(config.Names(), ", "))), false
	}
	return k, 0, true
}

func get(ctx *app.Context, name string) int {
	k, code, ok := lookup(ctx, name)
	if !ok {
		return code
	}
	v := ctx.Cfg.Value(k.Name)
	if ctx.JSON() {
		return ctx.EmitJSON(result(ctx.Cfg, []config.Value{v}))
	}
	if k.Secret {
		// Bare for scripts, except a secret: printing it is how it ends up in a transcript.
		_, _ = fmt.Fprintln(ctx.Stdout, config.Display(v))
		return app.ExitOK
	}
	_, _ = fmt.Fprintln(ctx.Stdout, v.Value)
	return app.ExitOK
}

func set(ctx *app.Context, args []string) int {
	if len(args) == 0 {
		return ctx.Usage("usage: %s config set <key> <value>", app.Identity.Name)
	}
	k, code, ok := lookup(ctx, args[0])
	if !ok {
		return code
	}
	var value string
	switch {
	case k.Secret && len(args) > 1:
		return ctx.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "%s is a secret and is never taken from the command line", k.Name).
			WithHint("run %s config set %s and type it at the prompt, or pipe it in", app.Identity.Name, k.Name))
	case k.Secret:
		v, err := readSecret(ctx, k)
		if err != nil {
			return ctx.Fail(app.Errorf(app.CodeAborted, app.ExitFailure, "nothing written: %v", err))
		}
		value = v
	case len(args) == 2:
		value = args[1]
	default:
		return ctx.Usage("usage: %s config set %s <value>", app.Identity.Name, k.Name)
	}
	path := ctx.Cfg.FilePath()
	if k.Secret {
		if _, err := config.SetSecret(k, value); err != nil {
			return ctx.Fail(app.Errorf(app.CodeConfig, app.ExitFailure, "%s not stored: %v", k.Name, err))
		}
		return report(ctx, k, path, "set")
	}
	if _, _, err := config.Set(path, k.Name, value); err != nil {
		return ctx.Fail(app.Errorf(app.CodeConfig, app.ExitFailure, "%v", err))
	}
	return report(ctx, k, path, "set")
}

// readSecret reads a secret without echo when someone is answering, or the whole of stdin
// from a pipe, so `pass show token | tchess config set <key>` works.
func readSecret(ctx *app.Context, k config.Key) (string, error) {
	var a secrets.Asker
	if ctx.Terminal || ctx.Ask != nil {
		a = ctx.Prompt()
	}
	return secrets.ReadSecret(a, ctx.Stdin, k.Help)
}

func unset(ctx *app.Context, name string) int {
	k, code, ok := lookup(ctx, name)
	if !ok {
		return code
	}
	path := ctx.Cfg.FilePath()
	if k.Secret {
		if err := config.UnsetSecret(k); err != nil {
			return ctx.Fail(err)
		}
		if ctx.Cfg.FileValue(k.Name) == "" {
			return report(ctx, k, path, "unset")
		}
		// A stray copy in the file (from before secrets moved out of it) goes too.
	}
	if _, err := config.Unset(path, k.Name); err != nil {
		return ctx.Fail(err)
	}
	return report(ctx, k, path, "unset")
}

// report re-reads the file and says what is now in force, warning when a flag or the
// environment still overrides what was written.
func report(ctx *app.Context, k config.Key, path, did string) int {
	cfg := config.Load(path, map[string]string{"theme": ctx.Flags.Theme})
	v := cfg.Value(k.Name)
	if ctx.JSON() {
		return ctx.EmitJSON(result(cfg, []config.Value{v}))
	}
	ctx.Out.OK("%s %s, now %s (%s)", did, k.Name, config.Display(v), v.Source)
	if v.Source == config.FromEnv || v.Source == config.FromFlag {
		ctx.Out.Warn("%s still overrides it in this shell", v.Origin)
	}
	return app.ExitOK
}

func edit(ctx *app.Context) int {
	if !ctx.Terminal {
		return ctx.Fail(app.Errorf(app.CodeNotTerminal, app.ExitUsage, "config edit opens an editor and needs a terminal").
			WithHint("use: %s config set <key> <value>", app.Identity.Name))
	}
	path := ctx.Cfg.FilePath()
	if !ctx.Cfg.Exists() {
		if err := config.WriteAll(path, nil); err != nil {
			return ctx.Fail(err)
		}
	}
	editor, err := platform.Editor()
	if err != nil {
		return ctx.Fail(err)
	}
	cmd := exec.CommandContext(ctx.Ctx, editor[0], append(editor[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return ctx.Fail(fmt.Errorf("%s: %v", editor[0], err))
	}
	// An editor may write a new file with its own default mode; the file can hold a secret.
	_ = os.Chmod(path, 0o600)
	cfg := config.Load(path, nil)
	if err := cfg.Err(); err != nil {
		ctx.Out.Warn("cannot read it back: %v", err)
		return app.ExitFailure
	}
	for _, p := range cfg.Problems() {
		ctx.Out.Warn("ignored: %s", p)
	}
	if len(cfg.Problems()) == 0 {
		ctx.Out.OK("saved, every value valid")
	}
	return app.ExitOK
}
