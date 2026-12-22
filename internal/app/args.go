// Args parses a command's own arguments against the same []registry.Flag the command
// registers, so help, completion and parsing are one declaration and cannot disagree.
//
// Adapting the template: nothing to change. Commands call ParseArgs with their flag list and
// read the result with Bool, String and Int.
package app

import (
	"fmt"
	"strconv"
	"strings"

	"tailchess/internal/kit/registry"
)

// Args is a parsed argument list: the positional words in order, and the flags that were given
// keyed by their long name (or their short letter when there is no long form).
type Args struct {
	Pos   []string
	given map[string]string
}

// ParseArgs reads args against flags. Flags and positional words may come in any order;
// `--` ends flag parsing and a lone "-" is a positional word (conventionally stdin). A flag
// that takes a value accepts it as the next word or after "=". An unknown flag is an error
// rather than a positional, because a typo silently read as a value is the worse outcome.
func ParseArgs(args []string, flags []registry.Flag) (Args, error) {
	a := Args{given: map[string]string{}}
	find := func(tok string) (registry.Flag, bool) {
		for _, f := range flags {
			if (f.Long != "" && tok == "--"+f.Long) || (f.Short != "" && tok == "-"+f.Short) {
				return f, true
			}
		}
		return registry.Flag{}, false
	}
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			a.Pos = append(a.Pos, args[i+1:]...)
			break
		}
		if tok == "-" || !strings.HasPrefix(tok, "-") {
			a.Pos = append(a.Pos, tok)
			continue
		}
		name, value, hasValue := strings.Cut(tok, "=")
		f, ok := find(name)
		if !ok {
			return a, fmt.Errorf("unknown flag: %s", name)
		}
		key := f.Long
		if key == "" {
			key = f.Short
		}
		if f.Arg == "" {
			if hasValue {
				return a, fmt.Errorf("%s takes no value", name)
			}
			a.given[key] = "true"
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				return a, fmt.Errorf("%s needs a value <%s>", name, f.Arg)
			}
			i++
			value = args[i]
		}
		a.given[key] = value
	}
	return a, nil
}

// Bool reports whether a boolean flag was given.
func (a Args) Bool(name string) bool { return a.given[name] == "true" }

// Has reports whether a flag was given at all.
func (a Args) Has(name string) bool { _, ok := a.given[name]; return ok }

// String is a flag's value, or def when it was not given.
func (a Args) String(name, def string) string {
	if v, ok := a.given[name]; ok {
		return v
	}
	return def
}

// Int is a flag's value as an integer, or def when it was not given.
func (a Args) Int(name string, def int) (int, error) {
	v, ok := a.given[name]
	if !ok {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def, fmt.Errorf("--%s wants a number, got %q", name, v)
	}
	return n, nil
}
