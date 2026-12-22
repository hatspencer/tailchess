package reel

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tailchess/internal/kit/tool"
)

func sample() TapeOptions {
	return TapeOptions{
		Command: []string{"/opt/my games/tchess", "highlights", "it's"},
		Out:     "/home/u/out/best.gif",
		Cols:    100, Rows: 34,
		Length: 12 * time.Second,
		Env:    map[string]string{tool.Env("THEME"): "midnight", tool.Env("DATA_DIR"): "/home/u/data"},
	}
}

func TestTape(t *testing.T) {
	o := sample()
	o.Theme = "Catppuccin Mocha"
	got, err := Tape(o)
	if err != nil {
		t.Fatal(err)
	}
	want := `Output "/home/u/out/best.gif"
Set Shell bash
Set FontSize 14
Set Width 946
Set Height 642
Set Padding 10
Set Framerate 25
Set PlaybackSpeed 1
Set TypingSpeed 1ms
Set Theme "Catppuccin Mocha"

Hide
Type "unset NO_COLOR CI COLUMNS LINES TCHESS_NO_ANIM"
Enter
Type "export COLORTERM=truecolor PS1="
Enter
Type "export TCHESS_DATA_DIR='/home/u/data'"
Enter
Type "export TCHESS_THEME='midnight'"
Enter
Type "clear; '/opt/my games/tchess' 'highlights' 'it'\''s'"
Enter
Sleep 200ms
Show

Sleep 12300ms
`
	want = strings.ReplaceAll(want, "TCHESS_", tool.Env(""))
	if got != want {
		t.Errorf("tape:\n%s\nwant:\n%s", got, want)
	}
}

func TestTapeQuote(t *testing.T) {
	for in, want := range map[string]string{
		`plain $x \n`: `"plain $x \n"`,
		`a "b"`:       `'a "b"'`,
		`a "b" 'c'`:   "`a \"b\" 'c'`",
		"Zoë ♞":       `"Zoë ♞"`,
	} {
		if got, err := tapeQuote(in); err != nil || got != want {
			t.Errorf("tapeQuote(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"a\nb", "a\tb", "\x1b[2J", "a\u009bb", "\xff", "\"'`"} {
		if got, err := tapeQuote(in); err == nil {
			t.Errorf("tapeQuote(%q) = %q, want a refusal", in, got)
		}
	}
}

func TestTapeRefuses(t *testing.T) {
	for name, change := range map[string]func(*TapeOptions){
		"extension":           func(o *TapeOptions) { o.Out = "/tmp/best.png" },
		"no extension":        func(o *TapeOptions) { o.Out = "/tmp/gif" },
		"relative output":     func(o *TapeOptions) { o.Out = "best.gif" },
		"no command":          func(o *TapeOptions) { o.Command = nil },
		"relative command":    func(o *TapeOptions) { o.Command = []string{"tchess"} },
		"few columns":         func(o *TapeOptions) { o.Cols = MinCols - 1 },
		"many columns":        func(o *TapeOptions) { o.Cols = MaxCols + 1 },
		"few rows":            func(o *TapeOptions) { o.Rows = MinRows - 1 },
		"many rows":           func(o *TapeOptions) { o.Rows = MaxRows + 1 },
		"font size":           func(o *TapeOptions) { o.FontSize = MaxFontSize + 1 },
		"no length":           func(o *TapeOptions) { o.Length = 0 },
		"length":              func(o *TapeOptions) { o.Length = MaxLength + 1 },
		"variable name":       func(o *TapeOptions) { o.Env = map[string]string{"A;rm": "x"} },
		"variable value":      func(o *TapeOptions) { o.Env = map[string]string{"A": "x\ny"} },
		"argument":            func(o *TapeOptions) { o.Command = append(o.Command, "a\rb") },
		"argument, 3 quotes":  func(o *TapeOptions) { o.Command = append(o.Command, "\"`") },
		"output, 3 quotes":    func(o *TapeOptions) { o.Out = "/tmp/\"'`.gif" },
		"theme with new line": func(o *TapeOptions) { o.Theme = "a\nb" },
	} {
		o := sample()
		change(&o)
		if tape, err := Tape(o); err == nil {
			t.Errorf("%s: want a refusal, got\n%s", name, tape)
		}
	}
}

// TestPixels makes sure that VHS gets the cells back from the pixels, in its own arithmetic
// (fitGrid in vhs.go of VHS 2.0.1).
func TestPixels(t *testing.T) {
	for size := MinFontSize; size <= MaxFontSize; size++ {
		cellW, cellH := size*6/10+1, (size*102+50)/100+(size*3+5)/10
		for _, c := range [][2]int{{MinCols, MinRows}, {81, 25}, {MaxCols, MaxRows}} {
			w, h := pixels(c[0], c[1], size)
			cols, rows := (w-2*tapePadding-25)/cellW, (h-2*tapePadding-10)/cellH
			if cols != c[0] || rows != c[1] || w%2 != 0 || h%2 != 0 {
				t.Errorf("size %d, %v: %dx%d pixels hold %dx%d cells", size, c, w, h, cols, rows)
			}
		}
	}
}

func TestBox(t *testing.T) {
	o := sample()
	o.Command = append(o.Command, "/home/u/data/games/a.pgn", "/home/u/database")
	got, m := inBox(o)
	if want := []string{"/reel/bin/tchess", "highlights", "it's", "/reel/data/games/a.pgn", "/home/u/database"}; !slices.Equal(got.Command, want) {
		t.Errorf("command %q, want %q", got.Command, want)
	}
	if got.Out != "/reel/out/best.gif" || got.Env[tool.Env("DATA_DIR")] != "/reel/data" || got.Env[tool.Env("THEME")] != "midnight" {
		t.Errorf("out %q, env %q", got.Out, got.Env)
	}
	if o.Env[tool.Env("DATA_DIR")] != "/home/u/data" {
		t.Error("inBox changed the variables of its caller")
	}

	want := []string{
		"podman", "run", "--rm", "-i", "--name", "box", "--user", "0:0",
		"--network", "none", "--cap-drop", "all",
		"--security-opt", "no-new-privileges", "--security-opt", "label=disable",
		"-e", "HOME=/tmp", "-e", "LANG=C.UTF-8", "-e", "VHS_PUBLISH=false",
		"--mount", "type=bind,source=/opt/my games,target=/reel/bin,readonly",
		"--mount", "type=bind,source=/home/u/data,target=/reel/data,readonly",
		"--mount", "type=bind,source=/home/u/out,target=/reel/out",
		"ghcr.io/charmbracelet/vhs:v2.0.1",
	}
	if argv := boxArgv("podman", "box", "0:0", m); !slices.Equal(argv, want) {
		t.Errorf("argv\n%q\nwant\n%q", argv, want)
	}

	m.data = ""
	if argv := strings.Join(boxArgv("docker", "box", "1000:1000", m), " "); strings.Contains(argv, boxData) {
		t.Errorf("a data mount without a data directory: %s", argv)
	}
	if got, want := bind(`/a,b:c"d`, "/x", false), `type=bind,"source=/a,b:c""d",target=/x`; got != want {
		t.Errorf("bind = %s, want %s", got, want)
	}
}

// fake is a machine with the given programs, on which run takes the place of each process.
func fake(goos string, vhs bool, engine string, run func(*exec.Cmd) error) host {
	return host{
		goos:     goos,
		lookPath: func(name string) (string, bool) { return "/bin/" + name, vhs },
		engine:   func() (string, bool) { return engine, engine != "" },
		rootless: func(context.Context, string) bool { return true },
		run:      run,
	}
}

func TestAvailable(t *testing.T) {
	for _, c := range []struct {
		h    host
		want string
	}{
		{fake("linux", true, "podman", nil), "vhs"},
		{fake("linux", false, "podman", nil), "podman"},
		{fake("linux", false, "", nil), ""},
		{fake("darwin", true, "", nil), "vhs"},
		{fake("darwin", false, "docker", nil), ""},
	} {
		if how, ok := c.h.available(); how != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, %v; want %q", c.h.goos, how, ok, c.want)
		}
	}
}

// scratch is a recording into a new directory that has an earlier recording.
func scratch(t *testing.T) TapeOptions {
	t.Helper()
	dir := t.TempDir()
	o := sample()
	o.Command = []string{filepath.Join(dir, "tchess"), "version"}
	o.Out = filepath.Join(dir, "best.gif")
	for _, f := range []string{o.Command[0], o.Out} {
		if err := os.WriteFile(f, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

// checkDir fails if o.Out does not hold want or if Export left another file beside it.
func checkDir(t *testing.T, o TapeOptions, want string) {
	t.Helper()
	if b, _ := os.ReadFile(o.Out); string(b) != want {
		t.Errorf("the recording holds %q, want %q", b, want)
	}
	if files, _ := os.ReadDir(filepath.Dir(o.Out)); len(files) != 2 {
		t.Errorf("files left behind: %v", files)
	}
}

func TestExportWithoutVHS(t *testing.T) {
	o := scratch(t)
	h := fake("linux", false, "", func(*exec.Cmd) error { t.Error("a process ran"); return nil })
	if err := h.export(t.Context(), o, nil, nil); !errors.Is(err, ErrNoVHS) {
		t.Errorf("err = %v, want ErrNoVHS", err)
	}
	checkDir(t, o, "old")
}

func TestExportWithVHS(t *testing.T) {
	o := scratch(t)
	h := fake("linux", true, "", func(cmd *exec.Cmd) error {
		tape, _ := io.ReadAll(cmd.Stdin)
		first, _, _ := strings.Cut(string(tape), "\n")
		out := strings.Trim(strings.TrimPrefix(first, "Output "), `"`)
		if !slices.Equal(cmd.Args, []string{"vhs"}) || filepath.Dir(filepath.Dir(out)) != filepath.Dir(o.Out) {
			t.Errorf("args %q, output %q", cmd.Args, out)
		}
		return os.WriteFile(out, []byte("new"), 0o644)
	})
	if err := h.export(t.Context(), o, nil, nil); err != nil {
		t.Fatal(err)
	}
	checkDir(t, o, "new")
}

func TestExportInAContainer(t *testing.T) {
	o := scratch(t)
	h := fake("linux", false, "podman", func(cmd *exec.Cmd) error {
		tape, _ := io.ReadAll(cmd.Stdin)
		if !strings.HasPrefix(string(tape), `Output "/reel/out/reel.gif"`) || !strings.Contains(string(tape), "'/reel/bin/tchess' 'version'") {
			t.Errorf("tape:\n%s", tape)
		}
		_, out, _ := strings.Cut(cmd.Args[len(cmd.Args)-2], "source=")
		out, _, _ = strings.Cut(out, ",")
		return os.WriteFile(filepath.Join(out, "reel.gif"), []byte("new"), 0o644)
	})
	if err := h.export(t.Context(), o, nil, nil); err != nil {
		t.Fatal(err)
	}
	checkDir(t, o, "new")
}

func TestExportFails(t *testing.T) {
	o := scratch(t)
	h := fake("linux", true, "", func(cmd *exec.Cmd) error {
		_, _ = io.WriteString(cmd.Stderr, "first\n\x1b[31mffmpeg is not installed\x1b[0m\n\n")
		return errors.New("exit status 1")
	})
	var stderr strings.Builder
	err := h.export(t.Context(), o, nil, &stderr)
	if err == nil || !strings.Contains(err.Error(), "vhs: ffmpeg is not installed (") {
		t.Errorf("err = %v", err)
	}
	if !strings.HasPrefix(stderr.String(), "first\n") {
		t.Errorf("stderr = %q", stderr.String())
	}
	checkDir(t, o, "old")

	h.run = func(*exec.Cmd) error { return nil }
	if err := h.export(t.Context(), o, nil, nil); err == nil {
		t.Error("no error when VHS writes no file")
	}
	checkDir(t, o, "old")
}

func TestExportInterrupted(t *testing.T) {
	o := scratch(t)
	ctx, cancel := context.WithCancel(t.Context())
	var name string
	var removed []string
	h := fake("linux", false, "podman", func(cmd *exec.Cmd) error {
		if cmd.Args[1] == "run" {
			name = cmd.Args[slices.Index(cmd.Args, "--name")+1]
			cancel()
			return errors.New("signal: interrupt")
		}
		removed = cmd.Args
		return nil
	})
	if err := h.export(ctx, o, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if want := []string{"podman", "rm", "-f", name}; name == "" || !slices.Equal(removed, want) {
		t.Errorf("removed with %q, want %q", removed, want)
	}
	checkDir(t, o, "old")
}
