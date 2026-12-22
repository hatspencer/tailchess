package reel

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tool"
)

// Image is VHS with ffmpeg and fonts. The tag is a release of VHS, never latest, so a new
// release cannot change the recordings of an old binary.
const Image = "ghcr.io/charmbracelet/vhs:v2.0.1"

// ErrNoVHS is the error of Export when this machine has no way to run VHS.
var ErrNoVHS = errors.New("VHS is not available: no vhs on the PATH and no container engine that can run it")

// The places of the mounted directories in the container.
const (
	boxBin  = "/reel/bin"
	boxData = "/reel/data"
	boxOut  = "/reel/out"
)

// stopTime is how long VHS has to remove its frames after an interrupt.
const stopTime = 5 * time.Second

// host is what Export asks of the machine. A test replaces it.
type host struct {
	goos     string
	lookPath func(string) (string, bool)
	engine   func() (string, bool) // a container engine that answers
	rootless func(ctx context.Context, engine string) bool
	run      func(*exec.Cmd) error
}

var thisHost = host{
	goos:     runtime.GOOS,
	lookPath: platform.LookPath,
	engine:   platform.ContainerEngine,
	rootless: rootless,
	run:      (*exec.Cmd).Run,
}

// Available names what Export uses: "vhs", or the container engine. It asks the engine for an
// answer, which can take some seconds. It does not say whether the image is on this machine:
// the first export in a container downloads it.
func Available() (how string, ok bool) { return thisHost.available() }

func (h host) available() (string, bool) {
	if _, ok := h.lookPath("vhs"); ok {
		return "vhs", true
	}
	// Elsewhere a container cannot run this binary, because the container is Linux.
	if h.goos != "linux" {
		return "", false
	}
	return h.engine()
}

// Export records o with VHS. VHS writes to a new directory beside o.Out, and the finished file
// then replaces o.Out. Thus a failure or an interrupt leaves an earlier recording as it was.
// The output of VHS goes to stdout and stderr; each can be nil.
func Export(ctx context.Context, o TapeOptions, stdout, stderr io.Writer) error {
	return thisHost.export(ctx, o, stdout, stderr)
}

func (h host) export(ctx context.Context, o TapeOptions, stdout, stderr io.Writer) error {
	if _, err := Tape(o); err != nil {
		return err
	}
	how, ok := h.available()
	if !ok {
		return ErrNoVHS
	}
	work, err := os.MkdirTemp(filepath.Dir(o.Out), "."+tool.Name()+"-reel-*")
	if err != nil {
		return fmt.Errorf("cannot write beside the recording: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	final := o.Out
	o.Out = filepath.Join(work, "reel"+filepath.Ext(final))
	made := o.Out

	argv := []string{how}
	box := ""
	if how != "vhs" {
		// A link to the binary points out of the directory that the container gets.
		if o.Command, err = resolved(o.Command); err != nil {
			return err
		}
		box = strings.TrimPrefix(filepath.Base(work), ".")
		var m mounts
		o, m = inBox(o)
		user := "0:0" // the user of the host, in a rootless engine
		if !h.rootless(ctx, how) {
			user = fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
		}
		argv = boxArgv(how, box, user, m)
	}
	tape, err := Tape(o)
	if err != nil {
		return err
	}

	// VHS reads the tape from its stdin, so no temporary tape can stay behind.
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(tape)
	cmd.Stdout = stdout
	var kept tail
	cmd.Stderr = &kept
	if stderr != nil {
		cmd.Stderr = io.MultiWriter(stderr, &kept)
	}
	// The user can have VHS_PUBLISH set, which uploads each recording.
	cmd.Env = append(os.Environ(), "VHS_PUBLISH=false")
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = stopTime
	err = h.run(cmd)
	if ctx.Err() != nil {
		if box != "" {
			h.removeBox(how, box)
		}
		return ctx.Err()
	}
	if err != nil {
		if line := kept.lastLine(); line != "" {
			return fmt.Errorf("vhs: %s (%w)", line, err)
		}
		return fmt.Errorf("vhs: %w", err)
	}
	if _, err := os.Stat(made); err != nil {
		if line := kept.lastLine(); line != "" {
			return fmt.Errorf("vhs wrote no recording: %s", line)
		}
		return errors.New("vhs wrote no recording")
	}
	return os.Rename(made, final)
}

// removeBox stops the container after an interrupt: it can continue without its client.
func (h host) removeBox(engine, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*stopTime)
	defer cancel()
	_ = h.run(exec.CommandContext(ctx, engine, "rm", "-f", name))
}

// resolved is command with the links in the path of its binary followed.
func resolved(command []string) ([]string, error) {
	bin, err := filepath.EvalSymlinks(command[0])
	if err != nil {
		return nil, err
	}
	return append([]string{bin}, command[1:]...), nil
}

// mounts are the directories of the host that the container gets. data is "" for none.
type mounts struct{ bin, data, out string }

// inBox changes the paths of o to the paths in the container. An argument or a variable that
// is a path in the data directory changes also.
func inBox(o TapeOptions) (TapeOptions, mounts) {
	m := mounts{
		bin:  filepath.Dir(o.Command[0]),
		data: o.Env[tool.Env("DATA_DIR")],
		out:  filepath.Dir(o.Out),
	}
	move := func(s string) string {
		if m.data == "" || !filepath.IsAbs(s) {
			return s
		}
		rel, err := filepath.Rel(m.data, s)
		if err != nil || !filepath.IsLocal(rel) {
			return s
		}
		return filepath.Join(boxData, rel)
	}
	argv := []string{boxBin + "/" + filepath.Base(o.Command[0])}
	for _, a := range o.Command[1:] {
		argv = append(argv, move(a))
	}
	env := make(map[string]string, len(o.Env))
	for k, v := range o.Env {
		env[k] = move(v)
	}
	o.Command, o.Env, o.Out = argv, env, boxOut+"/"+filepath.Base(o.Out)
	return o, m
}

// boxArgv runs VHS in a container that reads the tape from stdin. The container has no network
// and no privileges, and it can write only to the output directory.
func boxArgv(engine, name, user string, m mounts) []string {
	argv := []string{
		engine, "run", "--rm", "-i", "--name", name,
		"--user", user,
		"--network", "none",
		"--cap-drop", "all",
		"--security-opt", "no-new-privileges",
		// The mount option :z of SELinux would change the labels of the user's directories
		// for good, and Podman refuses it for some. This option changes no file.
		"--security-opt", "label=disable",
		"-e", "HOME=/tmp",
		"-e", "LANG=C.UTF-8", // else bash damages typed text that is not ASCII
		"-e", "VHS_PUBLISH=false",
		"--mount", bind(m.bin, boxBin, true),
	}
	if m.data != "" {
		argv = append(argv, "--mount", bind(m.data, boxData, true))
	}
	return append(argv, "--mount", bind(m.out, boxOut, false), Image)
}

// bind is the value of --mount. The engine reads it as a CSV record, so a path can hold a comma
// or a colon. The -v option cannot do that.
func bind(src, dst string, readOnly bool) string {
	fields := []string{"type=bind", "source=" + src, "target=" + dst}
	if readOnly {
		fields = append(fields, "readonly")
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(fields) // a strings.Builder does not fail
	w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}

// rootless reports whether root in a container of the engine is the user of the host. Then the
// files that the container writes belong to the user only when root writes them. The engine is
// asked in the words of Podman and of Docker, because a docker command can be Podman.
func rootless(ctx context.Context, engine string) bool {
	ask := func(format string) string {
		ctx, cancel := context.WithTimeout(ctx, platform.EngineProbeTimeout)
		defer cancel()
		out, _ := exec.CommandContext(ctx, engine, "info", "--format", format).Output()
		return string(out)
	}
	return strings.TrimSpace(ask("{{.Host.Security.Rootless}}")) == "true" ||
		strings.Contains(ask("{{.SecurityOptions}}"), "name=rootless")
}

// tail keeps the end of what is written to it.
type tail struct{ b []byte }

const tailSize = 8 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if n := len(t.b) - tailSize; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
	return len(p), nil
}

// lastLine is the last line with text, without colours.
func (t *tail) lastLine() string {
	last := ""
	for line := range bytes.Lines(t.b) {
		if s := strings.TrimSpace(ansi.Strip(string(line))); s != "" {
			last = s
		}
	}
	return last
}
