package session

import (
	"slices"
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/registry"
	"tailchess/internal/match"
)

// The flags that the commands share. Each one but --bot and --resume stands for a setting.
var (
	FlagName   = registry.Flag{Long: "name", Short: "n", Arg: "name", Help: "Your name in this game"}
	FlagMode   = registry.Flag{Long: "mode", Short: "m", Arg: "mode", Help: "Game mode: " + strings.Join(config.Modes, ", ")}
	FlagTime   = registry.Flag{Long: "time", Short: "t", Arg: "M+S", Help: "Clock: minutes and seconds for each move, like 3+2"}
	FlagColor  = registry.Flag{Long: "color", Arg: "color", Help: "The host's side: " + strings.Join(config.Colors, ", ")}
	FlagLevel  = registry.Flag{Long: "level", Short: "l", Arg: "n", Help: "Strength of the computer, 1 to 8"}
	FlagPort   = registry.Flag{Long: "port", Short: "p", Arg: "port", Help: "TCP port of the game"}
	FlagFormat = registry.Flag{Long: "format", Short: "f", Arg: "format", Help: "What to host: " + strings.Join(config.Formats, ", ")}
	FlagRounds = registry.Flag{Long: "rounds", Arg: "n", Help: "Rounds of a swiss tournament; 0 counts from the players"}
	FlagBots   = registry.Flag{Long: "bots", Arg: "n", Help: "Computer players in a tournament"}
	FlagBot    = registry.Flag{Long: "bot", Help: "The computer plays the other side of a single game"}
	FlagResume = registry.Flag{Long: "resume", Short: "r", Arg: "id", Help: "Continue a saved game; the start of its id is enough"}
)

// keyOf is the setting that a flag stands for.
var keyOf = map[string]string{"name": "name", "mode": "mode", "time": "time", "color": "color", "level": "bot_level",
	"port": "port", "format": "format", "rounds": "rounds", "bots": "bots"}

func usage(format string, a ...any) error {
	return app.Errorf(app.CodeUsage, app.ExitUsage, format, a...)
}

// With is cfg with other values in force, as if they came from the command line. What the
// command line gave already stays.
func With(cfg *config.Config, values map[string]string) *config.Config {
	flags := map[string]string{}
	for _, v := range cfg.All() {
		if v.Source == config.FromFlag {
			flags[v.Key.Name] = v.Value
		}
	}
	for k, v := range values {
		flags[k] = v
	}
	return config.Load(cfg.FilePath(), flags)
}

// Settings is the configuration with the flags of a command over it. A value that a setting
// does not take is a usage error, not a warning: the user has just typed it.
func Settings(cfg *config.Config, a app.Args) (*config.Config, error) {
	values := map[string]string{}
	for flag, key := range keyOf {
		if !a.Has(flag) {
			continue
		}
		k, _ := config.Lookup(key)
		v, err := k.Check(a.String(flag, ""))
		if err == nil && v == "" {
			return nil, usage("--%s needs a value", flag)
		}
		if err != nil {
			return nil, usage("--%s: %v", flag, err)
		}
		values[key] = v
	}
	if clock, ok := values["time"]; ok {
		mode, chosen := values["mode"]
		switch {
		case !chosen:
			values["mode"] = modeOf(cfg.Mode(), clock)
		case mode == match.ModeUntimed:
			return nil, usage("an untimed game has no --time")
		case mode != match.ModeCustom && !slices.Contains(match.Presets(mode), clock):
			return nil, usage("%s has no %s: choose %s, or --mode custom", mode, clock, strings.Join(match.Presets(mode), ", "))
		}
	}
	return With(cfg, values), nil
}

// modeOf is the mode that offers a time: the one in force, else the first that does, else
// custom.
func modeOf(now, clock string) string {
	for _, m := range append([]string{now}, match.Modes...) {
		if slices.Contains(match.Presets(m), clock) {
			return m
		}
	}
	return match.ModeCustom
}

// HostFlags reads the arguments of host and serve.
func HostFlags(ctx *app.Context, args []string, flags []registry.Flag) (HostOptions, error) {
	a, err := app.ParseArgs(args, flags)
	if err != nil {
		return HostOptions{}, usage("%v", err)
	}
	if len(a.Pos) > 0 {
		return HostOptions{}, usage("%s takes no arguments, only flags", ctx.Command)
	}
	o := HostOptions{Bot: a.Bool("bot"), Resume: a.String("resume", "")}
	if err := resumeAlone(a, "bot", "mode", "time", "color", "level", "format", "rounds", "bots"); err != nil {
		return o, err
	}
	if o.Cfg, err = Settings(ctx.Cfg, a); err != nil {
		return o, err
	}
	single := o.Cfg.Format() == match.FormatSingle
	switch {
	case o.Bot && !single:
		return o, usage("--bot is for a single game: add --format single, or use --bots N")
	case a.Has("bots") && single:
		return o, usage("--bots is for a tournament: add --format, or use --bot")
	case a.Has("rounds") && o.Cfg.Format() != match.FormatSwiss:
		return o, usage("--rounds is for a tournament with --format swiss")
	}
	return o, nil
}

// SoloFlags reads the arguments of solo: the settings of the game, and the saved game to
// continue.
func SoloFlags(ctx *app.Context, args []string, flags []registry.Flag) (cfg *config.Config, resume string, err error) {
	a, err := app.ParseArgs(args, flags)
	if err != nil {
		return nil, "", usage("%v", err)
	}
	if len(a.Pos) > 0 {
		return nil, "", usage("%s takes no arguments, only flags", ctx.Command)
	}
	if err := resumeAlone(a, "mode", "time", "color", "level"); err != nil {
		return nil, "", err
	}
	cfg, err = Settings(ctx.Cfg, a)
	return cfg, a.String("resume", ""), err
}

// resumeAlone refuses --resume next to a flag that describes a new game.
func resumeAlone(a app.Args, others ...string) error {
	if !a.Has("resume") {
		return nil
	}
	if a.String("resume", "") == "" {
		return usage("--resume needs the id of a saved game")
	}
	for _, f := range others {
		if a.Has(f) {
			return usage("--%s is for a new game: a saved game keeps what it has", f)
		}
	}
	return nil
}
