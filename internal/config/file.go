// The config file: reading KEY=VALUE lines, and rewriting one key in place.
//
// Adapting the template: nothing to change. The format is deliberately the smallest one a
// person can edit by hand: `key=value`, `#` comments, optional matching quotes, and an
// optional `export ` prefix so a file can double as a shell snippet.
package config

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/tool"
)

// file is the config file as lines, so a rewrite keeps every comment, blank line, unknown key
// and the order people chose.
type file struct {
	lines []string
}

type entry struct {
	key, value string
	line       int
}

// maxLine is the scanner's line limit. The default 64 KiB would stop reading at a long line
// and present as a silently truncated config.
const maxLine = 1 << 20

func readFile(path string) (*file, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &file{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), maxLine)
	for sc.Scan() {
		f.lines = append(f.lines, sc.Text())
	}
	return f, sc.Err()
}

// parseLine reads one `key=value` line. ok is false for blanks, comments and lines with no
// "=".
func parseLine(line string) (key, value string, ok bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") {
		return "", "", false
	}
	t = strings.TrimPrefix(t, "export ")
	k, v, found := strings.Cut(t, "=")
	if !found {
		return "", "", false
	}
	return strings.TrimSpace(k), trimQuotes(strings.TrimSpace(v)), true
}

// trimQuotes removes one pair of matching quotes. Only a matching pair: a value that merely
// ends in a quote is the value.
func trimQuotes(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func (f *file) entries() []entry {
	var out []entry
	for i, l := range f.lines {
		if k, v, ok := parseLine(l); ok {
			out = append(out, entry{key: k, value: v, line: i})
		}
	}
	return out
}

// set replaces the first line for key with key=value, drops any later duplicates, and appends
// the line when the key is new. An empty value removes the key.
func (f *file) set(key, value string) {
	var kept []string
	done := false
	for _, l := range f.lines {
		k, _, ok := parseLine(l)
		if ok {
			if lk, known := Lookup(k); known && lk.Name == key {
				if !done && value != "" {
					kept = append(kept, key+"="+quote(value))
				}
				done = true
				continue
			}
		}
		kept = append(kept, l)
	}
	if !done && value != "" {
		kept = append(kept, key+"="+quote(value))
	}
	f.lines = kept
}

// quote wraps a value in double quotes when it would not survive the parser bare.
func quote(v string) string {
	if strings.ContainsAny(v, " \t#'\"") || v != strings.TrimSpace(v) {
		return `"` + v + `"`
	}
	return v
}

// Set validates value for key and writes it to the file at path, creating the file when
// needed. An empty value is Unset.
//
// The file is rewritten in place (comments, order and unknown keys survive, so a newer
// version's setting survives an older binary writing the file) through a temporary file and a
// rename, at mode 0600: it may hold a secret, and an interrupted write must not leave a
// truncated or world-readable file.
func Set(path, name, value string) (Key, string, error) {
	k, ok := Lookup(name)
	if !ok {
		return Key{}, "", fmt.Errorf("unknown setting %q (see: %s config show)", name, tool.Name())
	}
	if strings.ContainsAny(value, "\r\n") {
		return k, "", fmt.Errorf("%s cannot contain a line break", k.Name)
	}
	if strings.Contains(value, `"`) {
		return k, "", fmt.Errorf("%s cannot contain a double quote", k.Name)
	}
	if k.Secret {
		return k, "", fmt.Errorf("%s is a secret and is kept in the secret store, not the file", k.Name)
	}
	v, err := k.Check(value)
	if err != nil {
		return k, "", err
	}
	return k, v, write(path, k.Name, v)
}

// Unset removes key from the file at path, so the layer below (the default) applies again.
func Unset(path, name string) (Key, error) {
	k, ok := Lookup(name)
	if !ok {
		return Key{}, fmt.Errorf("unknown setting %q (see: %s config show)", name, tool.Name())
	}
	return k, write(path, k.Name, "")
}

func write(path, key, value string) error {
	if path == "" {
		path = Path()
	}
	f, err := readFile(path)
	if os.IsNotExist(err) {
		f = &file{lines: []string{
			"# " + tool.Name() + " settings. Edit by hand or with: " + tool.Name() + " config set <key> <value>",
			"# Every key can also be set for one run with its environment variable, " + tool.Env("<KEY>") + ".",
		}}
	} else if err != nil {
		return err
	}
	f.set(key, value)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return fsx.WriteFile(path, []byte(strings.Join(f.lines, "\n")+"\n"), 0o600)
}

// WriteAll applies several settings in one write, for the setup wizard: collect every answer,
// then save once, so Ctrl-C halfway through writes nothing. Values are validated first; on any
// error nothing is written.
func WriteAll(path string, values map[string]string) error {
	if path == "" {
		path = Path()
	}
	checked := map[string]string{}
	for name, v := range values {
		k, ok := Lookup(name)
		if !ok {
			return fmt.Errorf("unknown setting %q", name)
		}
		if k.Secret {
			return fmt.Errorf("%s is a secret and is kept in the secret store, not the file", k.Name)
		}
		cv, err := k.Check(v)
		if err != nil {
			return err
		}
		checked[k.Name] = cv
	}
	f, err := readFile(path)
	if os.IsNotExist(err) {
		f = &file{lines: []string{"# " + tool.Name() + " settings, written by: " + tool.Name() + " setup"}}
	} else if err != nil {
		return err
	}
	for _, k := range Keys {
		if v, ok := checked[k.Name]; ok {
			f.set(k.Name, v)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return fsx.WriteFile(path, []byte(strings.Join(f.lines, "\n")+"\n"), 0o600)
}
