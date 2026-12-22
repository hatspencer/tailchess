// Machine mode: the JSON document a command emits under --json, and the error contract.
//
// Adapting the template: bump SchemaVersion when a field of any command's result changes
// meaning or disappears (adding a field does not need a bump), and add error codes to the
// list below rather than renaming one. Codes and field names are a contract with scripts.
package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"tailchess/internal/kit/ui"
)

// SchemaVersion is the version of every document EmitJSON writes.
//
// One number for the whole tool rather than one per command: a consumer talks to one tool,
// and per-command versions are numbers nobody remembers to bump. Bumped when a field changes
// meaning or disappears, not when one is added, because an added field cannot break a reader
// that ignores it.
const SchemaVersion = 1

// Stable error codes. Scripts branch on these, so add new ones and never rename one.
const (
	CodeUsage          = "usage"                 // bad arguments or flags; exit 2
	CodeUnknownCommand = "unknown_command"       // no such command; exit 2
	CodeNoJSON         = "json_unsupported"      // --json on a command without a document; exit 2
	CodeConfirm        = "confirmation_required" // a mutating command off a terminal without --yes; exit 2
	CodeNotTerminal    = "not_a_terminal"        // an interactive command with no terminal; exit 2
	CodeNotConfigured  = "not_configured"        // a command that needs setup first; exit 1
	CodeConfig         = "config_invalid"        // a setting that does not validate; exit 1
	CodeNotFound       = "not_found"             // the thing asked for does not exist; exit 1
	CodeAborted        = "aborted"               // the user said no; exit 1
	CodeFailed         = "failed"                // anything else; exit 1
)

// Exit codes. 130 is the conventional 128+SIGINT for an interrupted command.
const (
	ExitOK          = 0
	ExitFailure     = 1
	ExitUsage       = 2
	ExitInterrupted = 130
)

// Error is a failure with a stable code, a human message, an optional hint naming the next
// command to run, and the exit code it maps to.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Exit    int    `json:"-"`
}

func (e *Error) Error() string { return e.Message }

// Errorf builds a coded error. exit 0 means ExitFailure.
func Errorf(code string, exit int, format string, a ...any) *Error {
	if exit == 0 {
		exit = ExitFailure
	}
	return &Error{Code: code, Message: fmt.Sprintf(format, a...), Exit: exit}
}

// WithHint returns e with a hint line.
func (e *Error) WithHint(format string, a ...any) *Error {
	cp := *e
	cp.Hint = fmt.Sprintf(format, a...)
	return &cp
}

// classify turns any error into a coded one: a coded error keeps its code, anything else is
// "failed" with exit 1.
func classify(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		if e.Exit == 0 {
			cp := *e
			cp.Exit = ExitFailure
			return &cp
		}
		return e
	}
	return &Error{Code: CodeFailed, Message: err.Error(), Exit: ExitFailure}
}

// Fail reports err and returns its exit code. Under --json the error is the document on
// stdout, so a script always has something to parse; otherwise it is an ERROR line and a dim
// hint on stderr.
func (c *Context) Fail(err error) int {
	e := classify(err)
	if c.JSON() {
		writeError(c, e)
		return e.Exit
	}
	PrintError(c.Stderr, e)
	return e.Exit
}

// Usage reports a usage error, exit 2, with a hint pointing at the command's help.
func (c *Context) Usage(format string, a ...any) int {
	return c.Fail(Errorf(CodeUsage, ExitUsage, format, a...).WithHint("try: %s help %s", Identity.Name, c.Command))
}

// PrintError writes the human form of e: an ERROR line and its hint.
func PrintError(w io.Writer, e *Error) {
	_, _ = fmt.Fprintf(w, "%s %s\n", ui.StyleFail.Render("ERROR"), e.Message)
	if e.Hint != "" {
		_, _ = fmt.Fprintf(w, "  %s\n", ui.StyleDim.Render(e.Hint))
	}
}

// errorDoc is the document an error becomes under --json.
type errorDoc struct {
	Error *Error `json:"error"`
}

func writeError(c *Context, e *Error) {
	raw, err := MarshalStable(errorDoc{Error: e})
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(c.Stdout, string(WithEnvelope(raw, c.Command)))
}

// EmitJSON writes v as the command's one document on stdout and returns 0, or reports the
// encoding failure and returns 1.
//
// It is a serialisation of the command's typed result rather than a second model built beside
// the prose, so the two cannot drift: a command computes its data once and either renders it
// or emits it.
//
// schemaVersion and command are spliced in as top-level siblings rather than wrapping the
// result, so `jq .name` keeps working: an envelope is tidier and breaks every caller.
//
// HTML escaping is off. Go's default turns < > & into < > &, which is right for
// a document embedded in a page and wrong for one a person or an agent reads: it mangles every
// URL with two query parameters.
func (c *Context) EmitJSON(v any) int {
	raw, err := MarshalStable(v)
	if err != nil {
		return c.Fail(Errorf(CodeFailed, ExitFailure, "could not encode JSON: %v", err))
	}
	_, _ = fmt.Fprintln(c.Stdout, string(WithEnvelope(raw, c.Command)))
	return ExitOK
}

// MarshalStable encodes v deterministically, indented by two spaces, without HTML escaping.
// Struct fields keep declaration order and map keys are sorted, both guaranteed by
// encoding/json; this adds the indentation and the escaping decision in one place.
func MarshalStable(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// WithEnvelope inserts schemaVersion and command at the top of an object document. A document
// that is not an object (an array or a bare value) cannot carry them, so it is wrapped under
// "result" instead: a top-level array is the wrong shape for a versioned contract.
func WithEnvelope(raw []byte, command string) []byte {
	header := fmt.Sprintf("{\n  %q: %d,\n  %q: %q", "schemaVersion", SchemaVersion, "command", command)
	trimmed := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(trimmed, []byte("{")) {
		return []byte(header + ",\n  \"result\": " + indentBy(string(trimmed), "  ") + "\n}")
	}
	if bytes.Equal(trimmed, []byte("{}")) {
		return []byte(header + "\n}")
	}
	// The body is already indented for its place in the object: fields at two spaces, the
	// closing brace at none. Indenting it again would still be valid JSON, so nothing that
	// parses it would notice, and everyone who reads it would.
	body := bytes.TrimSpace(trimmed[1:])
	return []byte(header + ",\n  " + string(body))
}

func indentBy(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}
