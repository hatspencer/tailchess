package highlightscmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/tool"
	"tailchess/internal/match"
	"tailchess/internal/reel"
	"tailchess/internal/session"
	"tailchess/internal/tui/showreel"
)

// setup gives a test a home of its own with one saved game, and a search that does not depend
// on the speed of the machine. It gives the data directory. The current directory is empty.
func setup(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/0opera1.json")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	data := filepath.Join(home, "data")
	for k, v := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": home, "XDG_DATA_HOME": home, "XDG_STATE_HOME": home,
		"XDG_CACHE_HOME": home, "NO_COLOR": "1", tool.Env("DATA_DIR"): data, tool.Env("CONFIG_DIR"): home,
		tool.Env("SECRETS"): "file", tool.Env("TAILSCALE"): filepath.Join(home, "no-tailscale")} {
		t.Setenv(k, v)
	}
	for _, k := range config.Keys {
		t.Setenv(k.Env(), "")
	}
	save(t, data, "0opera1", string(b))
	t.Chdir(t.TempDir())

	find, run, full, rec := session.FindHighlights, session.RunProgram, session.FullScreen, Recorder
	t.Cleanup(func() {
		session.FindHighlights, session.RunProgram, session.FullScreen, Recorder = find, run, full, rec
	})
	session.FindHighlights = func(ctx context.Context, s match.State, o highlights.Options) ([]highlights.Moment, error) {
		o.Nodes = 1500
		return find(ctx, s, o)
	}
	session.FullScreen = func() bool { return true }
	session.RunProgram = func(context.Context, tea.Model) error { t.Error("a program ran"); return nil }
	Recorder.Available = func() (string, bool) { return "vhs", true }
	Recorder.Export = func(context.Context, reel.TapeOptions, io.Writer, io.Writer) error {
		t.Error("a recording ran")
		return nil
	}
	return data
}

func save(t *testing.T, data, id, text string) {
	t.Helper()
	dir := filepath.Join(data, "games")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// run runs the tool. With terminal, a user is at the other end.
func run(terminal bool, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = cli.Run(args, app.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Terminal: terminal})
	return code, out.String(), errb.String()
}

func TestList(t *testing.T) {
	setup(t)
	code, out, errs := run(false, "highlights", "0op")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"16. Qb8+", "sacrifice", "17. Rd8#", "Checkmate"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Index(out, "16. Qb8+") > strings.Index(out, "17. Rd8#") {
		t.Errorf("not in the order of the game:\n%s", out)
	}

	code, out, errs = run(false, "highlights", "0opera1", "--top", "2", "--json")
	var doc Result
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 {
		t.Fatalf("exit %d, %v: %s%s", code, err, out, errs)
	}
	if doc.ID != "0opera1" || doc.White != "Ada" || doc.Black != "Grace" || doc.Result != "1-0" || len(doc.Moments) != 2 {
		t.Errorf("document %+v", doc)
	}
	if m := doc.Moments[1]; m.Ply != 33 || m.Number != "17." || m.SAN != "Rd8#" || m.By != "white" || m.Kind != "mate" || m.Note == "" || m.Score <= 0 {
		t.Errorf("the mate is %+v", m)
	}
}

// A game with no moves is not an error for the list and the reel. There is nothing to record.
func TestNoMoves(t *testing.T) {
	data := setup(t)
	save(t, data, "0empty1", `{"version":1,"id":"0empty1","time_control":{"mode":"untimed"},"host":"white","game_no":1,`+
		`"seats":[{"name":"Ada","token":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},{"name":"Grace","token":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}],`+
		`"start_fen":"","moves":[],"result":"*","reason":"","seq":1,"created":"2026-01-02T12:00:00Z","updated":"2026-01-02T12:00:00Z"}`)
	for _, args := range [][]string{{"highlights", "0empty1"}, {"highlights", "play", "0empty1"}} {
		if code, out, errs := run(true, args...); code != 0 || !strings.Contains(out, "no moves yet") {
			t.Errorf("%v: exit %d: %s%s", args, code, out, errs)
		}
	}
	if code, out, _ := run(false, "highlights", "0empty1", "--json"); code != 0 || !strings.Contains(out, `"moments": []`) {
		t.Errorf("exit %d: %s", code, out)
	}
	if code, _, errs := run(false, "highlights", "export", "0empty1", "--yes"); code != 1 || !strings.Contains(errs, "no moves yet") {
		t.Errorf("export: exit %d: %s", code, errs)
	}
}

func TestRefusals(t *testing.T) {
	setup(t)
	for args, want := range map[string]string{
		"highlights":                                       "one saved game",
		"highlights 0op 0op":                               "one saved game",
		"highlights 0op --top 0":                           "--top is a number",
		"highlights 0op --top 21":                          "--top is a number",
		"highlights play 0op --speed warp":                 "--speed is one of",
		"highlights play 0op --moments 99:0:x":             "--moments",
		"highlights export 0op --yes --out a.png":          "--out must end in",
		"highlights export 0op --yes --out gif":            "--out must end in",
		"highlights export 0op --yes --cols 5":             "--cols is a number",
		"highlights export 0op --yes --rows 5000":          "--rows is a number",
		"highlights export 0op --yes --board-theme velvet": "--board-theme is one of",
		"highlights export 0op":                            "--yes",
	} {
		if code, _, errs := run(false, strings.Fields(args)...); code != app.ExitUsage || !strings.Contains(errs, want) {
			t.Errorf("%s: exit %d, want 2 and %q: %s", args, code, want, errs)
		}
	}
	if code, _, _ := run(false, "highlights", "0zz"); code == 0 {
		t.Error("an unknown game gives exit 0")
	}
	if code, _, errs := run(false, "highlights", "play", "0op"); code != app.ExitUsage || !strings.Contains(errs, "highlights 0opera1") {
		t.Errorf("no terminal: exit %d: %s", code, errs)
	}
}

func TestPlay(t *testing.T) {
	data := setup(t)
	// The reel writes nothing: a recording has a data directory that is read-only.
	before := files(t, data)
	var got *showreel.Model
	session.RunProgram = func(_ context.Context, m tea.Model) error {
		got = m.(*showreel.Model)
		got.Init()
		return nil
	}
	if code, _, errs := run(true, "highlights", "play", "0op", "--moments", "30:2:The queen;32:1:Mate", "--speed", "fast"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if f := got.Frame(); !strings.Contains(f, "The 2 best moves") || strings.Contains(f, "space pause") {
		t.Errorf("a recording shows\n%s", f)
	}
	if code, _, errs := run(true, "highlights", "play", "0op"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if f := got.Frame(); !strings.Contains(f, "finding the best moves") || !strings.Contains(f, "space pause") {
		t.Errorf("a user sees\n%s", f)
	}
	session.RunProgram = func(_ context.Context, m tea.Model) error {
		m.Init()
		m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		return nil
	}
	if code, _, _ := run(true, "highlights", "play", "0op"); code != app.ExitInterrupted {
		t.Errorf("ctrl+c gives exit %d", code)
	}
	if after := files(t, data); !slices.Equal(before, after) {
		t.Errorf("the reel changed the data directory: %v, then %v", before, after)
	}
}

func files(t *testing.T, dir string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		out = append(out, fmt.Sprint(path, info.Size(), info.ModTime()))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTapeOf(t *testing.T) {
	data := setup(t)
	id, snap, err := session.SavedGame("0op")
	if err != nil {
		t.Fatal(err)
	}
	moments, err := showreel.Decode(snap, "30:2:Queen sacrifice;32:1:Checkmate")
	if err != nil {
		t.Fatal(err)
	}
	args, err := app.ParseArgs([]string{"--board-theme", "green"}, exportFlags)
	if err != nil {
		t.Fatal(err)
	}
	r := request{args: args, id: id, snap: snap, speed: showreel.Fast}
	cfg := config.Load("", map[string]string{"pieces": "letter", "blocks": "half", "board_theme": "blue"})
	got := tapeOf(reel.TapeOptions{Out: "/tmp/x.gif", Cols: 100, Rows: 34}, "/bin/tool", cfg, r, moments, 9*time.Second)
	want := []string{"/bin/tool", "highlights", "play", "0opera1", "--speed", "fast", "--moments", "30:2:Queen sacrifice;32:1:Checkmate"}
	if !slices.Equal(got.Command, want) {
		t.Errorf("command %q", got.Command)
	}
	if got.Length != 9*time.Second || got.Out != "/tmp/x.gif" || got.Cols != 100 || got.Rows != 34 {
		t.Errorf("tape %+v", got)
	}
	for k, v := range map[string]string{"DATA_DIR": data, "BOARD_THEME": "green", "PIECES": "letter", "BLOCKS": "half"} {
		if got.Env[tool.Env(k)] != v {
			t.Errorf("%s = %q, want %q", k, got.Env[tool.Env(k)], v)
		}
	}
	if _, err := reel.Tape(got); err != nil {
		t.Errorf("the tape is not valid: %v", err)
	}
	cfg = config.Load("", map[string]string{"blocks": "octant"})
	got = tapeOf(reel.TapeOptions{}, "/bin/tool", cfg, r, moments, time.Second)
	if v := got.Env[tool.Env("BLOCKS")]; v != "quadrant" {
		t.Errorf("BLOCKS = %q in the tape, and VHS has no octants", v)
	}
}

func TestExport(t *testing.T) {
	setup(t)
	var tape reel.TapeOptions
	runs := 0
	Recorder.Export = func(_ context.Context, o reel.TapeOptions, _, _ io.Writer) error {
		tape = o
		runs++
		return nil
	}
	dir, _ := os.Getwd()
	code, out, errs := run(false, "highlights", "export", "0op", "--yes")
	if want := filepath.Join(dir, "tchess-0opera1-highlights.gif"); code != 0 || tape.Out != want || !strings.Contains(out, want) {
		t.Fatalf("exit %d, file %s: %s%s", code, tape.Out, out, errs)
	}
	if strings.Contains(out, "1.45 GB") {
		t.Errorf("a word about the download with a vhs on PATH:\n%s", out)
	}

	Recorder.Available = func() (string, bool) { return "podman", true }
	if _, out, _ = run(false, "highlights", "export", "0op", "--yes"); !strings.Contains(out, "1.45 GB") {
		t.Errorf("no word about the download:\n%s", out)
	}
	code, out, _ = run(false, "highlights", "export", "0op", "--yes", "--json", "-o", "x.webm")
	var doc Export
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 {
		t.Fatalf("exit %d, %v: %s", code, err, out)
	}
	if doc.ID != "0opera1" || doc.Out != filepath.Join(dir, "x.webm") || doc.Seconds != tape.Length.Seconds() || len(doc.Moments) == 0 {
		t.Errorf("document %+v", doc)
	}

	// The command of the tape plays the moments of the document.
	list := tape.Command[slices.Index(tape.Command, "--moments")+1]
	_, snap, err := session.SavedGame("0op")
	if err != nil {
		t.Fatal(err)
	}
	moments, err := showreel.Decode(snap, list)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range moments {
		if m.Ply+1 != doc.Moments[i].Ply || m.SAN != doc.Moments[i].SAN || m.Number != doc.Moments[i].Number {
			t.Errorf("moment %d is %+v in the tape and %+v in the document", i, m, doc.Moments[i])
		}
	}
	if n, err := showreel.Length(snap, moments, showreel.Normal); err != nil || n != tape.Length {
		t.Errorf("the reel takes %v (%v), and the tape %v", n, err, tape.Length)
	}
	if runs != 3 {
		t.Errorf("%d recordings", runs)
	}
}

func TestExportErrors(t *testing.T) {
	setup(t)
	hint := func(errs string) bool {
		return strings.Contains(errs, "github.com/charmbracelet/vhs") && strings.Contains(errs, "podman or docker")
	}
	Recorder.Available = func() (string, bool) { return "", false }
	if code, _, errs := run(false, "highlights", "export", "0op", "--yes"); code != 1 || !hint(errs) {
		t.Errorf("no VHS: exit %d: %s", code, errs)
	}
	Recorder.Available = func() (string, bool) { return "vhs", true }
	for _, err := range []error{reel.ErrNoVHS, fmt.Errorf("export: %w", reel.ErrNoVHS)} {
		Recorder.Export = func(context.Context, reel.TapeOptions, io.Writer, io.Writer) error { return err }
		code, out, _ := run(false, "highlights", "export", "0op", "--yes", "--json")
		if code != 1 || !hint(out) || !strings.Contains(out, `"not_found"`) {
			t.Errorf("%v: exit %d: %s", err, code, out)
		}
	}
	Recorder.Export = func(context.Context, reel.TapeOptions, io.Writer, io.Writer) error {
		return errors.New("the disk is full")
	}
	if code, _, errs := run(false, "highlights", "export", "0op", "--yes"); code != 1 || !strings.Contains(errs, "the disk is full") {
		t.Errorf("exit %d: %s", code, errs)
	}
}

// Only --yes replaces a file. The answer to the question of the dispatcher is not enough.
func TestExportKeepsAFile(t *testing.T) {
	setup(t)
	if err := os.WriteFile("old.gif", []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	runs := 0
	Recorder.Export = func(context.Context, reel.TapeOptions, io.Writer, io.Writer) error { runs++; return nil }
	ctx := app.New(context.Background(), app.IO{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}, app.Flags{}, config.Load("", nil))
	ctx.Command = "highlights-export"
	if code := export(ctx, []string{"0op", "--out", "old.gif"}); code != 1 || runs != 0 {
		t.Errorf("exit %d after %d recordings", code, runs)
	}
	if code, _, errs := run(false, "highlights", "export", "0op", "--out", "old.gif", "--yes"); code != 0 || runs != 1 {
		t.Errorf("--yes: exit %d after %d recordings: %s", code, runs, errs)
	}
}

func TestCompletionHasTheGames(t *testing.T) {
	setup(t)
	if got := ids(); !reflect.DeepEqual(got, []string{"0opera1"}) {
		t.Errorf("ids %q", got)
	}
}
