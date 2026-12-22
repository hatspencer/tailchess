// Package config is the tool's settings: one typed key table, resolved with the precedence
// flag > environment > file > default, with the source of every value recorded so
// `tchess config show` can say where each one came from.
//
// Secret keys are the exception: they never live in the file, which is plain text that gets
// copied between machines, pasted into bug reports and committed to dotfile repositories.
// Their layers are flag > environment > the secret store (internal/kit/secrets: the OS
// keyring, or 0600 files where there is none), under the key's upper-case name (api_token would
// be stored as API_TOKEN). tchess has no secret key today. The store is read on first use of the
// value, not at load, so a command that never needs the token never touches the keyring. A
// secret found in the file anyway is ignored and reported, never used.
//
// To add a setting, edit Keys. Each key gets an environment variable (TCHESS_<NAME>), a
// line in `config show`, completion for `config get/set`, and validation on both the file read
// and `config set`, from its one entry. The typed accessors for the game's keys are in game.go.
//
// The file is KEY=VALUE lines under the XDG config directory (the XDG path on macOS too, so
// there is one documented place on both). It is hand-editable, so a broken line or an invalid
// value never stops the tool: the value falls back to the layer below and the problem is
// reported by `config show` and `doctor`. Refusing to start over a typo in a preferences file
// has its priorities wrong.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"sync"

	"tailchess/internal/kit/secrets"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

// Type is what kind of value a key holds.
type Type string

const (
	String Type = "string"
	Bool   Type = "bool"
	Int    Type = "int"
	Enum   Type = "enum"
)

// Key is one setting.
type Key struct {
	// Name is what people type: `config set bot_level 5`. Lower case with underscores.
	Name string
	Type Type
	// Default is the value in force when nothing else sets it.
	Default string
	// Values lists an Enum key's accepted values. A function because some are only known at
	// runtime (the installed themes).
	Values func() []string
	// Min and Max bound an Int key, when Max > Min.
	Min, Max int
	// Help is the one-line description shown by `config show`.
	Help string
	// Secret keys are masked on display, kept in the secret store rather than the file, and
	// never accepted as an argument, where they would land in shell history and the process
	// list: `config set` reads them without echo, or from stdin.
	Secret bool
	// Flag is the option that sets the key for one run, when it is not the name with dashes.
	Flag string
	// Validate is an extra check after the type check, for rules a type cannot express.
	Validate func(string) error
}

// Env is the key's environment variable: TCHESS_BOT_LEVEL for bot_level.
func (k Key) Env() string { return tool.Env(strings.ToUpper(k.Name)) }

// StoreName is a secret key's name in the secret store: API_TOKEN for api_token.
func (k Key) StoreName() string { return strings.ToUpper(k.Name) }

// OpenSecrets opens the store secret keys are read from and written to. A variable so a test
// can substitute secrets.NewMemory().
var OpenSecrets = func() secrets.Store { return secrets.Open() }

// Remove takes a key out of Keys. A tool with no animation calls it for "animations", so the
// tool does not show a setting that does nothing. Call it before a command reads Keys.
func Remove(name string) {
	for i, k := range Keys {
		if k.Name == name {
			Keys = append(Keys[:i:i], Keys[i+1:]...)
			return
		}
	}
}

// Keys is every setting, and the only list `config`, doctor and the readers use.
var Keys = []Key{
	{Name: "name", Type: String, Help: "Your name, as the opponent sees it; empty uses your Tailscale or system user", Validate: validName},
	{Name: "mode", Type: Enum, Default: "rapid", Values: fixed(Modes), Help: "Game mode a new game starts with"},
	{Name: "time", Type: String, Default: "10+5", Help: "Clock as minutes+increment seconds, like 3+2; a time the mode does not have uses the mode's own", Validate: validTime},
	{Name: "color", Type: Enum, Default: "random", Values: fixed(Colors), Help: "Side you play when you host"},
	{Name: "bot_level", Flag: "level", Type: Int, Default: "3", Min: 1, Max: 8, Help: "Strength of the computer opponent, 1 to 8"},
	{Name: "format", Type: Enum, Default: "single", Values: fixed(Formats), Help: "What you host: a single game, or a tournament (roundrobin, knockout, swiss)"},
	{Name: "rounds", Type: Int, Default: "0", Min: 0, Max: 15, Help: "Rounds of a swiss tournament; 0 picks them from the number of players"},
	{Name: "bots", Type: Int, Default: "0", Min: 0, Max: 15, Help: "Computer players that fill a tournament you host"},
	{Name: "port", Type: Int, Default: "6464", Min: 1024, Max: 65535, Help: "Port a host listens on, and the one the search for games looks at"},
	{Name: "autosave", Type: Bool, Default: "on", Help: "Save a hosted game after every move, so it can be continued later"},
	{Name: "board_theme", Type: Enum, Default: "classic", Values: fixed(BoardThemes), Help: "Colours of the board"},
	{Name: "pieces", Type: Enum, Default: "auto", Values: fixed(PieceStyles), Help: "How pieces are drawn; auto picks what fits the terminal"},
	{Name: "blocks", Type: Enum, Default: "quadrant", Values: fixed(BlockSets), Help: "Characters the board is drawn with; octant is finer and needs a terminal with Unicode 16, half is for a font without quadrants"},
	{Name: "sound", Type: Bool, Default: "on", Help: "Ring the terminal bell when the opponent moves"},
	{Name: "splash", Type: Bool, Default: "on", Help: "Show the splash at start-up"},
	{Name: "theme", Type: Enum, Values: themeNames, Help: "Colour theme; empty follows the tool's default"},
	{Name: "animations", Flag: "no-anim", Type: Bool, Default: "on", Help: "Animations: the splash, gliding pieces, captures, spinners"},
	{Name: "fps", Type: Enum, Default: "auto", Values: fixed(FrameRates), Help: "Most frames each second while pieces move; auto follows the terminal, 30, 20 or 15 fix the rate"},
	{Name: "autoupdate", Type: Bool, Default: "on", Help: "Install updates in the background; off only reports them"},
	{Name: "branch", Type: String, Help: "Branch updates follow; empty follows the install's own", Validate: validBranch},
}

// themeNames is the installed themes, for the theme key. An empty value means the default.
func themeNames() []string { return ui.ThemeNames() }

func validBranch(v string) error {
	if strings.ContainsAny(v, " \t~^:?*[\\") || strings.HasPrefix(v, "-") {
		return fmt.Errorf("%q is not a branch name", v)
	}
	return nil
}

// Lookup finds a key by name, ignoring case and accepting dashes for underscores.
func Lookup(name string) (Key, bool) {
	n := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "-", "_")
	for _, k := range Keys {
		if k.Name == n {
			return k, true
		}
	}
	return Key{}, false
}

// Names is every key name, in table order, for completion.
func Names() []string {
	out := make([]string, len(Keys))
	for i, k := range Keys {
		out[i] = k.Name
	}
	return out
}

// Check validates v for k and returns it in canonical form: a boolean becomes "on" or "off",
// an integer loses its padding. The empty string is always accepted and means "unset".
func (k Key) Check(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	switch k.Type {
	case Bool:
		b, ok := ParseBool(v)
		if !ok {
			return "", fmt.Errorf("%s wants on or off, got %q", k.Name, v)
		}
		if b {
			v = "on"
		} else {
			v = "off"
		}
	case Int:
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", fmt.Errorf("%s wants a whole number, got %q", k.Name, v)
		}
		if k.Max > k.Min && (n < k.Min || n > k.Max) {
			return "", fmt.Errorf("%s must be between %d and %d, got %d", k.Name, k.Min, k.Max, n)
		}
		v = strconv.Itoa(n)
	case Enum:
		if k.Values != nil {
			allowed := k.Values()
			found := false
			for _, a := range allowed {
				if strings.EqualFold(a, v) {
					v, found = a, true
					break
				}
			}
			if !found {
				return "", fmt.Errorf("%s must be one of %s, got %q", k.Name, strings.Join(allowed, ", "), v)
			}
		}
	}
	if k.Validate != nil {
		if err := k.Validate(v); err != nil {
			return "", err
		}
	}
	return v, nil
}

// ParseBool reads the forgiving booleans people type: on/off, yes/no, true/false, 1/0.
func ParseBool(v string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "yes", "true", "1", "y":
		return true, true
	case "off", "no", "false", "0", "n":
		return false, true
	}
	return false, false
}

// Source is where a value came from.
type Source string

const (
	FromFlag    Source = "flag"
	FromEnv     Source = "env"
	FromFile    Source = "file"
	FromStore   Source = "store"
	FromDefault Source = "default"
)

// Value is one resolved setting.
type Value struct {
	Key    Key
	Value  string
	Source Source
	// Origin names the source precisely: the flag, the variable, or the file path.
	Origin string
}

// Config is the resolved settings.
type Config struct {
	path   string
	file   map[string]string
	values map[string]Value
	// pending are secret keys no flag or variable set, read from the store on first use.
	pending  map[string]bool
	mu       sync.Mutex
	problems []string
	err      error
	exists   bool
}

// Path is the config file: $TCHESS_CONFIG_FILE, else <config dir>/config, where the config dir
// is $TCHESS_CONFIG_DIR, else $XDG_CONFIG_HOME/tchess, else ~/.config/tchess.
func Path() string {
	if p := tool.Getenv("CONFIG_FILE"); p != "" {
		return p
	}
	return filepath.Join(tool.ConfigDir(), "config")
}

// Load reads the file at path (Path() when empty) and resolves every key. flags holds values
// given on the command line, by key name. It never fails: a file that cannot be read leaves
// the defaults in force and is reported through Err.
func Load(path string, flags map[string]string) *Config {
	if path == "" {
		path = Path()
	}
	c := &Config{path: path, file: map[string]string{}, values: map[string]Value{}, pending: map[string]bool{}}
	f, err := readFile(path)
	switch {
	case err == nil:
		c.exists = true
		for _, e := range f.entries() {
			if _, ok := Lookup(e.key); !ok {
				// Kept on write, never read: a newer version's setting survives an older
				// binary writing the file.
				continue
			}
			k, _ := Lookup(e.key)
			c.file[k.Name] = e.value
		}
	case os.IsNotExist(err):
	default:
		c.err = err
	}
	for _, k := range Keys {
		c.values[k.Name] = c.resolve(k, flags)
	}
	return c
}

// resolve walks the layers from the top. A layer whose value does not validate is reported
// and skipped, so a typo never silently switches a feature off: the layer below stands in.
func (c *Config) resolve(k Key, flags map[string]string) Value {
	type layer struct {
		src    Source
		origin string
		raw    string
		set    bool
	}
	fv, fset := flags[k.Name]
	ev, eset := os.LookupEnv(k.Env())
	filev, fileset := c.file[k.Name]
	layers := []layer{
		{FromFlag, "--" + cmp.Or(k.Flag, strings.ReplaceAll(k.Name, "_", "-")), fv, fset && fv != ""},
		{FromEnv, k.Env(), ev, eset && ev != ""},
		{FromFile, c.path, filev, fileset && filev != ""},
	}
	if k.Secret {
		if fileset && filev != "" {
			c.problems = append(c.problems, fmt.Sprintf("%s is in %s, which is not read for secrets: move it with `%s config set %s` and delete the line",
				k.Name, c.path, tool.Name(), k.Name))
		}
		layers = layers[:2]
	}
	for _, l := range layers {
		if !l.set {
			continue
		}
		v, err := k.Check(l.raw)
		if err != nil {
			c.problems = append(c.problems, fmt.Sprintf("%s (from %s): %v", k.Name, l.origin, err))
			continue
		}
		return Value{Key: k, Value: v, Source: l.src, Origin: l.origin}
	}
	if k.Secret {
		c.pending[k.Name] = true
	}
	return Value{Key: k, Value: k.Default, Source: FromDefault, Origin: "default"}
}

// fromStore resolves a pending secret key from the store, once. A store that cannot be read
// leaves the default in force and is reported, like any other layer that failed.
func (c *Config) fromStore(k Key) Value {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.pending[k.Name] {
		return c.values[k.Name]
	}
	delete(c.pending, k.Name)
	store := OpenSecrets()
	v, err := store.Get(k.StoreName())
	switch {
	case err == nil && v != "":
		c.values[k.Name] = Value{Key: k, Value: v, Source: FromStore, Origin: "secret store (" + store.Backend() + ")"}
	case err != nil && !errors.Is(err, secrets.ErrNotFound):
		c.problems = append(c.problems, fmt.Sprintf("%s (from the secret store): %v", k.Name, err))
	}
	return c.values[k.Name]
}

// Get is the resolved value of a key ("" for an unknown key).
func (c *Config) Get(name string) string { return c.Value(name).Value }

// Value is the resolved value of a key with its source.
func (c *Config) Value(name string) Value {
	k, ok := Lookup(name)
	if !ok {
		return Value{}
	}
	if k.Secret {
		return c.fromStore(k)
	}
	return c.values[k.Name]
}

// Bool reads a Bool key.
func (c *Config) Bool(name string) bool {
	b, _ := ParseBool(c.Get(name))
	return b
}

// Int reads an Int key; the default when it does not parse (it always does after Check).
func (c *Config) Int(name string) int {
	n, err := strconv.Atoi(c.Get(name))
	if err != nil {
		k, _ := Lookup(name)
		n, _ = strconv.Atoi(k.Default)
	}
	return n
}

// All is every key's resolved value, in table order.
func (c *Config) All() []Value {
	out := make([]Value, 0, len(Keys))
	for _, k := range Keys {
		out = append(out, c.Value(k.Name))
	}
	return out
}

// FileValue is what the file itself says for a key, ignoring env and flags, for the wizard's
// defaults: offering an exported variable's value as "your setting" would write it into the
// file.
func (c *Config) FileValue(name string) string {
	k, _ := Lookup(name)
	return c.file[k.Name]
}

// FilePath is the file this configuration was read from (and `config set` writes to).
func (c *Config) FilePath() string { return c.path }

// Exists reports whether the file was there.
func (c *Config) Exists() bool { return c.exists }

// Err is the error reading the file, if any. The defaults are in force when it is set.
func (c *Config) Err() error { return c.err }

// Problems are values that did not validate and were skipped, one line each.
func (c *Config) Problems() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.problems...)
}

// Display is a value as people see it: secrets masked (secrets.Mask), empty as "(unset)".
func Display(v Value) string {
	switch {
	case v.Value == "":
		return "(unset)"
	case v.Key.Secret:
		return secrets.Mask(v.Value)
	}
	return v.Value
}

// SetSecret stores a secret key's value in the secret store and returns the backend it went
// to. value has been read safely (secrets.ReadSecret), never taken from argv.
func SetSecret(k Key, value string) (string, error) {
	v, err := k.Check(value)
	if err != nil {
		return "", err
	}
	store := OpenSecrets()
	if err := store.Set(k.StoreName(), v); err != nil {
		return "", err
	}
	return store.Backend(), nil
}

// UnsetSecret removes a secret key's value from the secret store.
func UnsetSecret(k Key) error { return OpenSecrets().Delete(k.StoreName()) }
