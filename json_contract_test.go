// The JSON contract: every command that supports --json emits exactly one object on stdout
// carrying schemaVersion and command first, encodes deterministically and does not
// HTML-escape. Run against the real commands, offline.
//
// Adapting the template: give a new JSON command an invocation in jsonRuns that needs no
// network and no prior state.
package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/app"
	"tailchess/internal/cli"
)

// jsonRuns is how each JSON command is invoked here.
var jsonRuns = map[string][]string{
	"config":  {"config", "show"},
	"doctor":  {"doctor", "--offline"},
	"games":   {"games"},
	"keys":    {"keys"},
	"ls":      {"ls", "--port", "1024"},
	"version": {"version", "--offline"},
}

func TestEveryJSONCommandHasAnInvocation(t *testing.T) {
	for _, name := range cli.Table.JSONCommands() {
		if _, ok := jsonRuns[name]; !ok {
			t.Errorf("%s supports --json but is not in jsonRuns", name)
		}
	}
}

func TestEveryJSONCommandEmitsOneEnvelope(t *testing.T) {
	for name, args := range jsonRuns {
		r := runTool(t, append(args, "--json")...)
		// doctor may exit 1 on a machine where a check fails; the document must still be valid.
		if r.code != 0 && !(name == "doctor" && r.code == 1) {
			t.Errorf("%s: exit %d\n%s", name, r.code, r.stderr)
		}
		dec := json.NewDecoder(strings.NewReader(r.stdout))
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			t.Errorf("%s: stdout is not JSON: %v\n%s", name, err, r.stdout)
			continue
		}
		if dec.More() {
			t.Errorf("%s: more than one document on stdout", name)
		}
		if v, _ := doc["schemaVersion"].(float64); int(v) != app.SchemaVersion {
			t.Errorf("%s: schemaVersion = %v", name, doc["schemaVersion"])
		}
		if doc["command"] != name {
			t.Errorf("%s: command = %v", name, doc["command"])
		}
		if !strings.HasPrefix(r.stdout, "{\n  \"schemaVersion\": ") {
			t.Errorf("%s: schemaVersion is not the first field", name)
		}
	}
}

func TestJSONIsDeterministic(t *testing.T) {
	for _, args := range [][]string{{"version", "--offline", "--json"}, {"config", "--json"}} {
		a, b := runTool(t, args...), runTool(t, args...)
		if a.stdout != b.stdout {
			t.Errorf("%v: two runs differ", args)
		}
	}
}

func TestJSONIsNotHTMLEscaped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	r := runTool(t, "--config", path, "config", "set", "name", "<a&b>", "--json")
	if !strings.Contains(r.stdout, `"value": "<a&b>"`) {
		t.Errorf("HTML-escaped or missing:\n%s", r.stdout)
	}
}

func TestErrorsAreDocumentsToo(t *testing.T) {
	for args, code := range map[string]string{
		"guide --json":         app.CodeNoJSON,
		"nosuch --json":        app.CodeUnknownCommand,
		"config show x --json": app.CodeUsage,
		"config get x --json":  app.CodeNotFound,
	} {
		r := runTool(t, strings.Fields(args)...)
		var doc struct {
			Command string    `json:"command"`
			Error   app.Error `json:"error"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
			t.Errorf("%s: not JSON: %v\n%s", args, err, r.stdout)
			continue
		}
		if doc.Error.Code != code || doc.Error.Message == "" {
			t.Errorf("%s: error = %+v, want code %s", args, doc.Error, code)
		}
		if r.code == 0 {
			t.Errorf("%s: exit 0 on an error", args)
		}
	}
}

// purge deletes things; off a terminal and without --yes it must refuse
// before it touches anything.
func TestPurgeRefusesWithoutATerminalOrYes(t *testing.T) {
	r := runTool(t, "purge")
	if r.code != 2 || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("exit %d\n%s", r.code, r.stderr)
	}
}
