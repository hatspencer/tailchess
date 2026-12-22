// The schema golden test: the JSON Schema of every --json command, compared with
// testdata/schema/<command>.json. A changed schema is a changed contract, so it should show
// up in review, and an incompatible one should come with a SchemaVersion bump.
//
// After an intended change: go test . -run TestSchemaGolden -update-schema
package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	schemacmd "tailchess/cmd/schema"
	"tailchess/internal/cli"
)

var updateSchema = flag.Bool("update-schema", false, "rewrite testdata/schema/*.json")

func TestSchemaGolden(t *testing.T) {
	dir := filepath.Join("testdata", "schema")
	names := cli.Table.JSONCommands()
	if *updateSchema {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// Stale files go, so a removed command does not leave a schema behind.
		old, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, f := range old {
			_ = os.Remove(f)
		}
	}
	for _, name := range names {
		got, err := schemacmd.For(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !json.Valid(got) {
			t.Errorf("%s: schema is not valid JSON", name)
		}
		path := filepath.Join(dir, name+".json")
		if *updateSchema {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%v (create with: go test . -run TestSchemaGolden -update-schema)", err)
			continue
		}
		if string(got) != string(want) {
			t.Errorf("%s: schema changed; if intended, run: go test . -run TestSchemaGolden -update-schema\n%s",
				name, lineDiff(string(want), string(got)))
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if !*updateSchema && len(files) != len(names) {
		t.Errorf("%d schema files for %d JSON commands; stale ones go with -update-schema", len(files), len(names))
	}
}

func TestSchemaCommandPrintsTheGoldenSchema(t *testing.T) {
	r := runTool(t, "schema", "config")
	want, _ := schemacmd.For("config")
	if r.code != 0 || r.stdout != string(want) {
		t.Errorf("exit %d\n%s", r.code, r.stdout)
	}
	if r := runTool(t, "schema", "guide"); r.code != 2 || !strings.Contains(r.stderr, "no --json output") {
		t.Errorf("schema of a prose command: exit %d %s", r.code, r.stderr)
	}
}
