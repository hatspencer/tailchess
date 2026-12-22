// Package schemacmd is `tchess schema [command]`: the JSON Schema of what a command prints
// under --json, generated from the Go type it encodes.
//
// Adapting the template: nothing to change. Give each new JSON command a Result value in its
// registration and it appears here and in the schema golden test.
package schemacmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/cli"
)

func init() {
	cli.Register(cli.Command{
		Name:    "schema",
		Summary: "Print the JSON Schema of a command's --json output",
		Pos:     []cli.Arg{{Name: "command", Optional: true, Closed: true, Values: cli.Table.JSONCommands}},
		Details: []string{
			"Every command that supports --json prints one object with two fields in common:",
			"\"schemaVersion\" (bumped on any incompatible change) and \"command\". The rest is",
			"described by the schema printed here, generated from the Go type that is encoded,",
			"so it cannot fall out of step with the output.",
			"",
			"With no argument, lists the commands that have one.",
		},
		Group: cli.GroupSettings,
		Order: 30,
		Run:   run,
	})
}

func run(ctx *app.Context, args []string) int {
	if len(args) == 0 {
		for _, name := range cli.Table.JSONCommands() {
			ctx.Out.Plain("  %-12s %s", name, cli.Table.Lookup(name).Summary)
		}
		return app.ExitOK
	}
	if len(args) > 1 {
		return ctx.Usage("schema takes one command name")
	}
	b, err := For(args[0])
	if err != nil {
		return ctx.Fail(app.Errorf(app.CodeNotFound, app.ExitUsage, "%v", err).
			WithHint("commands with a schema: %s", strings.Join(cli.Table.JSONCommands(), ", ")))
	}
	_, _ = ctx.Stdout.Write(b)
	return app.ExitOK
}

// For is the schema document of one command's --json output, encoded and newline-terminated.
func For(name string) ([]byte, error) {
	c := cli.Table.Lookup(name)
	if c == nil || !c.JSON || c.Result == nil {
		return nil, fmt.Errorf("%s has no --json output", name)
	}
	s := Of(c.Result)
	if s.Properties == nil {
		// A document that is not an object is emitted under "result"; describe it so.
		s = &Schema{Type: "object", AdditionalProperties: false, Required: []string{"result"},
			Properties: &Properties{Names: []string{"result"}, Values: map[string]*Schema{"result": s}}}
	}
	s.Schema = "https://json-schema.org/draft/2020-12/schema"
	s.Title = app.Identity.Name + " " + c.Name + " --json"
	// The envelope fields every document carries, first, as they are emitted.
	s.Properties.Names = append([]string{"schemaVersion", "command"}, s.Properties.Names...)
	s.Properties.Values["schemaVersion"] = &Schema{Type: "integer"}
	s.Properties.Values["command"] = &Schema{Type: "string"}
	s.Required = append([]string{"schemaVersion", "command"}, s.Required...)
	return marshalIndent(s)
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func marshalIndent(v any) ([]byte, error) {
	raw, err := marshal(v)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}
