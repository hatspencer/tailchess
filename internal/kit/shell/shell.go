package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/install"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/tool"
	kittui "tailchess/internal/kit/tui"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

// Command is one of the tool's commands as the shell offers it. FromTable builds these from the
// registry; a tool may also write them by hand.
type Command struct {
	// Name is the word typed. Completion, help and the dispatch all come from it.
	Name string
	// Aliases are other words that run it, offered by completion too.
	Aliases []string
	// Args is the usage after the name, for help: "<name> [--loud]".
	Args string
	// Summary is one line for help and the session card.
	Summary string

	// Run, when set, runs the command in this process: its output streams into the tab and
	// it can ask questions on the prompt line through IO.Ask. When nil the command runs as a
	// child: this binary with the typed words (or Argv) on a pseudo-terminal.
	Run func(ctx context.Context, io IO, args []string) int
	// Argv, for a child, is what runs instead of the name, with the typed arguments after it:
	// []string{} runs the bare tool.
	Argv []string

	// Complete offers candidates for the word being typed after the name: words are the
	// finished words after the name, partial the start of the one under the cursor. The shell
	// filters by partial, so returning every candidate is fine. Nil completes nothing.
	Complete func(words []string, partial string) []string
	// Writes reports whether this command line changes state. The shell asks before running
	// one, unless the line carries the confirm flag (Spec.ConfirmFlag) already. Nil never does.
	Writes func(args []string) bool

	// Screen marks a command that takes the whole terminal: an editor, a wizard, a full-screen
	// view. The shell steps aside while it runs and comes back when it exits.
	Screen bool
	// Tab gives a long command a tab of its own, which outlives it so the output and the exit
	// line stay readable. Other commands print into the tool's tab.
	Tab bool
	// Hidden runs when typed but is not listed or completed.
	Hidden bool
}

// IO is what an in-process command is handed.
type IO struct {
	// Stdout and Stderr stream into the command's tab, a line at a time, colour kept. They are
	// the same writer, so the two interleave in the order they were written.
	Stdout, Stderr io.Writer
	// Ask asks on the shell's prompt line. A Screen command gets a prompt.Reader on the real
	// terminal instead.
	Ask Asker
	// Cols is the width of the pane the output lands in.
	Cols int
	// Confirmed is true when the shell asked for and got confirmation for a mutating command
	// line, so the command need not ask again.
	Confirmed bool
}

// Card is one box on the home page.
type Card struct {
	Title string
	// Tag is drawn at the right end of the top edge, styled by the tool: "3/3 up".
	Tag   string
	Lines []string
	// Fill puts the card under the card rows at full width, taking the rest of the page, and
	// shows its last lines: the transcript.
	Fill bool
}

// Status is what the home page shows. Lines are styled by the tool with ui.
type Status struct {
	// Header is up to three rows beside the wordmark. A third row left out is the shell's:
	// the jobs and the version.
	Header []string
	// Verdict is the first line under the hero's title: the one-line state of the tool.
	Verdict string
	// Facts are the hero lines under the verdict, a few at most.
	Facts []string
	// Cards are the tool's cards; the shell adds its session card after them and the
	// transcript under them.
	Cards []Card
}

// Spec is a tool's shell.
type Spec struct {
	// Word is the name in the header font, Short the narrow mark when the full one would
	// crowd the facts out. Both default from the tool's name.
	Word, Short string
	// Logo is the tool's own mark, in place of Word in the box font: one to three unstyled
	// rows of equal width. Its own art, or one row with the plain name. A single empty row
	// draws no mark, and the header is one row of facts. ShortLogo is the narrow form.
	Logo, ShortLogo []string
	// Title is the hero's spaced title, default Word; Tagline the dim words after it.
	Title, Tagline string
	// Commands are the tool's commands. The shell's own words (Builtins) take precedence.
	Commands []Command
	// Quick names the commands the session card lists, in order.
	Quick []string
	// Status says what the home page shows. Called off the screen's goroutine every Refresh
	// and after every job, so it may read files; it must not print.
	Status func() Status
	// Refresh is how often Status is asked, default two seconds.
	Refresh time.Duration
	// Art is the hero's animation, w cells by h rows at elapsed; nil draws none.
	Art func(w, h int, elapsed time.Duration) []string
	// Greeting replaces the tool tab's opening lines.
	Greeting []string
	// Updater is the background self-update the interactive surface runs; nil runs none.
	Updater *install.AutoUpdater
	// OneBand draws the home page as one band, art, wordmark, header facts, verdict and facts
	// together, instead of the header above a hero that spells the name out again.
	OneBand bool

	// History is the history file: "" is HistoryPath(), "-" keeps none on disk.
	History string
	// ConfirmFlag is the flag that says a mutating command line is confirmed: the shell
	// skips its question when the line carries it, and adds it to a child's arguments after
	// the user said yes, so the child's own guard does not ask a question it cannot. Default
	// "--yes"; "-" adds nothing.
	ConfirmFlag string
	// NoMouse starts with mouse reporting off: the wheel does not scroll, the terminal's own
	// selection works, alt+m turns it on.
	NoMouse bool
}

// Builtins are the shell's own words. They are things that cannot work as a command of the
// tool: they change the session itself.
var Builtins = []string{"clear", "close", "exit", "help", "history", "mouse", "quit"}

// ErrNoTerminal is Run's refusal when there is no terminal to take over.
var ErrNoTerminal = errors.New("the shell needs an interactive terminal")

// tab is a transcript: the tool's, or one job's.
type tab struct {
	name    string
	lines   []string
	live    string
	off     int
	job     job
	command string
	started time.Time
	state   int
}

const (
	tabIdle = iota
	tabRunning
	tabOK
	tabFailed
)

// transcriptMax is how many lines a tab keeps.
const transcriptMax = 10000

func (t *tab) add(lines ...string) {
	t.lines = append(t.lines, lines...)
	if t.off > 0 {
		t.off += len(lines)
	}
	if over := len(t.lines) - transcriptMax; over > 0 {
		t.lines = append([]string(nil), t.lines[over:]...)
	}
}

func (t *tab) all() []string {
	if t.live == "" {
		return t.lines
	}
	return append(append([]string(nil), t.lines...), t.live)
}

func (t *tab) running() bool { return t.job != nil && t.state == tabRunning }

type model struct {
	spec    Spec
	name    string
	version string
	w, h    int
	start   time.Time
	clock   time.Duration
	// frozen holds the clock still, for Frame. headless means no terminal: no ticks, Screen
	// commands run as ordinary jobs, the clock is the harness's.
	frozen   bool
	headless bool
	nowFn    func() time.Time

	tabs   []*tab
	active int

	ed     Editor
	hist   *History
	menu   menu
	search *search
	asks   []*ask
	stash  string

	status      Status
	refreshedAt time.Time
	toast       string
	toastTone   lipgloss.Style
	toastAt     time.Time
	// armed is set by a ctrl+c or ctrl+d that would leave if pressed again.
	armed     string
	armedAt   time.Time
	animating bool
	quitting  bool
	// blurred is set while the terminal reports it does not have focus: nothing animates
	// for a window nobody is looking at.
	blurred bool

	mouse  bool
	sel    selection
	clicks clicks
	layout layout
	copy   func(string) tea.Cmd
}

type (
	tickMsg   time.Time
	frameMsg  time.Time
	statusMsg Status
	jobMsg    struct {
		t  *tab
		ev event
	}
	screenMsg struct {
		name string
		err  error
		// said is the last of what it wrote to stderr, kept when it failed.
		said []string
	}
)

func newModel(s Spec) *model {
	name := tool.Name()
	if s.Word == "" {
		s.Word = strings.ToUpper(name)
	}
	if s.Short == "" {
		s.Short = ui.ShortMark(s.Word)
	}
	if s.Title == "" {
		s.Title = s.Word
	}
	if s.Refresh <= 0 {
		s.Refresh = 2 * time.Second
	}
	if s.ConfirmFlag == "" {
		s.ConfirmFlag = "--yes"
	}
	m := &model{spec: s, name: name, version: version.Current(), start: time.Now(), nowFn: time.Now,
		mouse: !s.NoMouse, copy: copyToClipboard, w: 100, h: 30}
	m.tabs = []*tab{{name: HomeTab}, {name: name}}
	path := s.History
	switch path {
	case "":
		path = HistoryPath()
	case "-":
		path = ""
	}
	m.hist = LoadHistory(path)
	m.greet()
	return m
}

func (m *model) now() time.Time { return m.nowFn() }

func (m *model) greet() {
	t := m.tabs[1]
	if len(m.spec.Greeting) > 0 {
		t.add(m.spec.Greeting...)
		return
	}
	dim := ui.StyleDim.Render
	if m.spec.Tagline != "" {
		t.add(ui.StyleBold.Render(strings.ToLower(m.spec.Tagline)))
	}
	t.add(dim("type a command without the "+m.name+" prefix, ")+ui.StyleInfo.Render("help")+dim(" lists them, ")+
		ui.StyleInfo.Render("exit")+dim(" leaves"), "")
}

// Run opens the shell and returns when it is left. Without a terminal that can host a
// full-screen program it refuses with an error wrapping ErrNoTerminal that says what to run
// instead; the caller prints it and exits non-zero, or falls back to its usage.
func Run(s Spec) error {
	switch {
	case !platform.CanHostFullscreen():
		return fmt.Errorf("%w; every command in it runs on its own: %s help", ErrNoTerminal, tool.Name())
	case os.Getenv("TERM") == "dumb":
		return fmt.Errorf("%w, and TERM=dumb cannot draw one: %s help lists the commands", ErrNoTerminal, tool.Name())
	case ui.InShellPane():
		// A shell inside a pane of the shell would draw a full screen into a line buffer.
		return fmt.Errorf("already inside the %s shell", tool.Name())
	}
	m := newModel(s)
	// The ui package already decided how much colour this run gets (NO_COLOR, --no-color,
	// <PREFIX>_FORCE_COLOR); the program must not decide differently. Floored at ASCII rather
	// than NoTTY: with colour off the selection and the menu are still drawn in raw reverse
	// video, which is not a colour, and NoTTY would strip it with every other attribute.
	p := tea.NewProgram(m, tea.WithColorProfile(ui.ProgramProfile()))
	// The theme's background travels in the View while the program runs (ui.ThemeColors);
	// a theme change made inside the session must not write OSC 11 behind the renderer.
	ui.SetViewPaints(true)
	defer ui.ResetTerminal()
	_, err := p.Run()
	ui.SetViewPaints(false)
	m.stopAll()
	if errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return err
}

// Frame renders one frame w by h at elapsed, with no terminal, as the terminal would show it
// (escapes included; ansi.Strip it for text). Status is asked once, synchronously. For
// screenshots and layout tests; the Harness drives a whole session.
func Frame(s Spec, w, h int, elapsed time.Duration) string {
	if s.History == "" {
		s.History = "-"
	}
	m := newModel(s)
	m.w, m.h, m.clock, m.frozen, m.headless = w, h, elapsed, true, true
	if s.Status != nil {
		m.status = s.Status()
	}
	return m.render()
}

func (m *model) stopAll() {
	for _, t := range m.tabs {
		if t.running() {
			t.job.stop()
		}
	}
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.refresh(), m.tick(), tea.RequestWindowSize}
	if m.spec.Updater != nil && !m.headless {
		cmds = append(cmds, kittui.CheckCmd(m.spec.Updater))
	}
	if ui.SurfaceMotion() && !m.headless {
		m.animating = true
		cmds = append(cmds, frame())
	}
	return tea.Batch(cmds...)
}

func (m *model) tick() tea.Cmd {
	if m.headless {
		return nil
	}
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func frame() tea.Cmd {
	return tea.Tick(ui.TickInterval(), func(t time.Time) tea.Msg { return frameMsg(t) })
}

func (m *model) refresh() tea.Cmd {
	f := m.spec.Status
	if f == nil {
		return nil
	}
	m.refreshedAt = m.now()
	return func() tea.Msg { return statusMsg(f()) }
}

func (m *model) busy() bool {
	for _, t := range m.tabs {
		if t.running() {
			return true
		}
	}
	return false
}

// moving is whether anything on screen animates now.
func (m *model) moving() bool {
	return !m.headless && !m.blurred && ui.SurfaceMotion() && (m.active == 0 || m.busy())
}

func (m *model) wake() tea.Cmd {
	if m.animating || !m.moving() {
		return nil
	}
	m.animating = true
	return frame()
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.clearSelection()
		for _, t := range m.tabs {
			if t.running() {
				t.job.setSize(m.paneWidth())
			}
		}
	case tickMsg:
		now := m.now()
		if !m.toastAt.IsZero() && now.Sub(m.toastAt) > 6*time.Second {
			m.toast, m.toastAt = "", time.Time{}
		}
		if m.armed != "" && now.Sub(m.armedAt) > 4*time.Second {
			m.armed = ""
		}
		m.clock = now.Sub(m.start)
		cmds := []tea.Cmd{m.tick(), m.wake()}
		if now.Sub(m.refreshedAt) >= m.spec.Refresh {
			cmds = append(cmds, m.refresh())
		}
		return m, tea.Batch(cmds...)
	case frameMsg:
		m.clock = m.now().Sub(m.start)
		if m.moving() {
			return m, frame()
		}
		m.animating = false
	case statusMsg:
		m.status = Status(msg)
	case jobMsg:
		return m, m.onJob(msg)
	case screenMsg:
		line := ui.StylePass.Render("✔ " + msg.name + " closed")
		if msg.err != nil {
			line = ui.StyleFail.Render("✘ "+msg.name+": ") + ui.StyleDim.Render(msg.err.Error())
		}
		for _, s := range msg.said {
			m.tabs[1].add("   " + ui.StyleDim.Render(s))
		}
		m.tabs[1].add(line, "")
		// The renderer puts the View's background, mouse mode and the rest back itself
		// after an Exec; only the size and the status may have changed meanwhile.
		return m, tea.Batch(m.refresh(), tea.RequestWindowSize)
	case tea.ResumeMsg:
		// Back from ctrl+z: the window may have been resized and the status moved on while
		// the process was stopped. The renderer has restored the terminal modes already.
		return m, tea.Batch(m.refresh(), tea.RequestWindowSize, m.wake())
	case tea.BlurMsg:
		// The frame ticks stop at the next frame (moving is false); the second tick keeps
		// the status and the toasts current.
		m.blurred = true
	case tea.FocusMsg:
		m.blurred = false
		return m, m.wake()
	case kittui.SelfCheckedMsg:
		m.notices(msg.Notices)
		return m, msg.Start
	case kittui.SelfUpdatedMsg:
		m.notices([]install.Notice{msg.Notice})
	case tea.PasteMsg:
		m.clearSelection()
		m.menu = menu{}
		if m.search != nil {
			m.search.query += strings.ReplaceAll(msg.Content, "\n", " ")
			m.searchAgain(len(m.hist.items))
			return m, nil
		}
		m.ed.Insert(msg.Content)
	case tea.KeyPressMsg:
		return m, m.key(tea.Key(msg))
	case tea.MouseMsg:
		if !m.mouse {
			return m, nil
		}
		return m, m.mouseMsg(msg)
	}
	return m, nil
}

func (m *model) notices(ns []install.Notice) {
	for _, n := range ns {
		if n.Text == "" {
			continue
		}
		tone := ui.StyleDim
		switch n.Level {
		case install.LevelWarn:
			tone = ui.StyleWarn
		case install.LevelError:
			tone = ui.StyleFail
		}
		text := n.Text
		if n.Hint != "" {
			text += "  ·  " + n.Hint
		}
		m.say(text, tone)
		m.tabs[1].add(tone.Render(text))
	}
}

func (m *model) say(text string, tone lipgloss.Style) {
	m.toast, m.toastTone, m.toastAt = text, tone, m.now()
}

func (m *model) quit() tea.Cmd {
	m.quitting = true
	m.stopAll()
	for len(m.asks) > 0 {
		m.resolve("", prompt.ErrAborted)
	}
	return tea.Quit
}

func (m *model) selectTab(i int) {
	if i >= 0 && i < len(m.tabs) && i != m.active {
		m.active = i
		m.clearSelection()
		m.menu = menu{}
	}
}

func (m *model) closeTab(i int) {
	if i < 2 || i >= len(m.tabs) {
		m.say("home and the "+m.name+" tab stay", ui.StyleDim)
		return
	}
	if m.tabs[i].running() {
		m.say(m.tabs[i].name+" is still running: ctrl+c stops it", ui.StyleWarn)
		return
	}
	m.tabs = append(m.tabs[:i], m.tabs[i+1:]...)
	if m.active >= len(m.tabs) {
		m.active = len(m.tabs) - 1
	}
}

// words is every first word: the shell's, the commands' and their aliases, hidden ones left out.
func (m *model) words() []string {
	out := append([]string(nil), Builtins...)
	for _, c := range m.spec.Commands {
		if !c.Hidden {
			out = append(out, c.Name)
			out = append(out, c.Aliases...)
		}
	}
	return out
}

func (m *model) commandNames() []string {
	var out []string
	for _, c := range m.spec.Commands {
		if !c.Hidden {
			out = append(out, c.Name)
		}
	}
	return out
}

func (m *model) ghost() string {
	if m.asking() != nil || m.search != nil {
		return ""
	}
	return m.hist.Suggest(m.ed.Text())
}

func (m *model) command(name string) (Command, bool) {
	for _, c := range m.spec.Commands {
		if c.Name == name {
			return c, true
		}
	}
	for _, c := range m.spec.Commands {
		for _, a := range c.Aliases {
			if a == name {
				return c, true
			}
		}
	}
	return Command{}, false
}

func (m *model) echo(t *tab, line string) {
	t.add(ui.StyleInfo.Render(glyph+" ") + ui.StyleBold.Render(line))
}

func (m *model) submit(line string) tea.Cmd {
	line = strings.TrimSpace(line)
	m.menu = menu{}
	if line == "" {
		m.hist.Reset()
		return nil
	}
	m.hist.Add(line)
	words, err := Split(line)
	if err != nil {
		m.echo(m.tabs[1], line)
		m.tabs[1].add(ui.StyleFail.Render("✘ "+err.Error()), "")
		m.selectTab(1)
		return nil
	}
	if words[0] == m.name {
		words = words[1:]
		if len(words) == 0 {
			words = []string{"help"}
		}
	}
	switch words[0] {
	case "exit", "quit":
		return m.quit()
	case "help":
		m.help(words[1:])
		return nil
	case "clear":
		if m.active > 0 {
			m.tabs[m.active].lines, m.tabs[m.active].off = nil, 0
		}
		return nil
	case "close":
		i := m.active
		if len(words) > 1 {
			i = m.indexOf(words[1])
		}
		m.closeTab(i)
		return nil
	case "mouse":
		on := !m.mouse
		if len(words) > 1 {
			on = words[1] == "on"
		}
		m.setMouse(on)
		return nil
	case "history":
		m.showHistory(words[1:])
		return nil
	}
	c, ok := m.command(words[0])
	if !ok {
		m.echo(m.tabs[1], line)
		m.tabs[1].add(ui.StyleFail.Render("✘ "+words[0]+" is not a "+m.name+" command")+ui.StyleDim.Render(", ")+
			ui.StyleInfo.Render("help")+ui.StyleDim.Render(" lists them"), "")
		m.selectTab(1)
		return nil
	}
	args := words[1:]
	if c.Writes != nil && c.Writes(args) && !m.confirmedLine(args) {
		return m.guard(c, line, args)
	}
	return m.run(c, line, args, false)
}

// confirmedLine reports whether the line already says yes.
func (m *model) confirmedLine(args []string) bool {
	if m.spec.ConfirmFlag == "-" {
		return false
	}
	for _, a := range args {
		if a == m.spec.ConfirmFlag || (m.spec.ConfirmFlag == "--yes" && a == "-y") {
			return true
		}
	}
	return false
}

// guard asks before a command line that changes state, on the prompt line, with the line in
// the transcript above the question so it is clear what is being agreed to.
func (m *model) guard(c Command, line string, args []string) tea.Cmd {
	t := m.tabs[1]
	m.selectTab(1)
	m.echo(t, line)
	what := strings.ToLower(strings.TrimSuffix(c.Summary, "."))
	if what == "" {
		what = "it changes things"
	}
	m.enqueue(&ask{kind: askYesNo, question: c.Name + ": " + what + ". Run it?", tab: t,
		then: func(text string, err error) tea.Cmd {
			if err != nil || !yesNo(text, false) {
				t.add(ui.StyleDim.Render("  nothing ran"), "")
				return nil
			}
			return m.run(c, "", args, true)
		}})
	return nil
}

// run runs a command line that has passed every check. line is echoed unless empty, which
// the guard uses because it echoed it already.
func (m *model) run(c Command, line string, args []string, confirmed bool) tea.Cmd {
	if c.Screen && !m.headless {
		return m.screen(c, args, confirmed)
	}
	return m.launch(c, line, args, confirmed)
}

func (m *model) childArgv(c Command, args []string, confirmed bool) []string {
	argv := append([]string{selfPath(m.name), c.Name}, args...)
	if c.Argv != nil {
		argv = append(append([]string{selfPath(m.name)}, c.Argv...), args...)
	}
	if confirmed && m.spec.ConfirmFlag != "-" {
		argv = append(argv, m.spec.ConfirmFlag)
	}
	return argv
}

func (m *model) indexOf(name string) int {
	for i, t := range m.tabs {
		if t.name == name {
			return i
		}
	}
	return -1
}

func (m *model) indexOfTab(t *tab) int {
	for i, x := range m.tabs {
		if x == t {
			return i
		}
	}
	return -1
}

func (m *model) uniqueName(name string) string {
	if m.indexOf(name) < 0 {
		return name
	}
	for n := 2; ; n++ {
		if s := fmt.Sprintf("%s-%d", name, n); m.indexOf(s) < 0 {
			return s
		}
	}
}

// screen hands the terminal to a full-screen command and takes it back when it exits. A child's
// stderr is kept as well as shown, because the alt screen comes back over whatever it printed:
// a command that refused to start would otherwise leave nothing but "exited 1" behind.
func (m *model) screen(c Command, args []string, confirmed bool) tea.Cmd {
	name := c.Name
	m.echo(m.tabs[1], strings.TrimSpace(name+" "+strings.Join(args, " ")))
	m.tabs[1].add(ui.StyleDim.Render("  " + name + " has the terminal; it comes back here when it exits"))
	done := func(tail *tailBuffer) tea.ExecCallback {
		return func(err error) tea.Msg {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				err = fmt.Errorf("exited %d", exitErr.ExitCode())
			}
			msg := screenMsg{name: name, err: err}
			if err != nil && tail != nil {
				msg.said = tail.lines()
			}
			return msg
		}
	}
	if c.Run != nil {
		return tea.Exec(&screenExec{run: c.Run, args: args, confirmed: confirmed}, done(nil))
	}
	argv := m.childArgv(c, args, confirmed)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), ui.EnvNoBanner+"=1")
	tail := &tailBuffer{max: screenTail}
	cmd.Stderr = io.MultiWriter(os.Stderr, tail)
	return tea.ExecProcess(cmd, done(tail))
}

// screenTail is how many of a failed screen command's last stderr lines its tab keeps.
const screenTail = 8

// tailBuffer keeps the last lines written to it, ANSI stripped.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - 64*1024; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tailBuffer) lines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for _, l := range strings.Split(ansi.Strip(string(t.buf)), "\n") {
		if l = strings.TrimRight(l, " \r\t"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	if len(out) > t.max {
		out = out[len(out)-t.max:]
	}
	return out
}

func (m *model) launch(c Command, line string, args []string, confirmed bool) tea.Cmd {
	target := m.tabs[1]
	if c.Tab || target.running() {
		target = &tab{name: m.uniqueName(c.Name)}
		m.tabs = append(m.tabs, target)
	}
	if line != "" {
		m.echo(target, line)
	}
	target.off, target.live = 0, ""
	m.selectTab(m.indexOfTab(target))
	var j job
	if c.Run != nil {
		j = startInproc(c.Run, args, m.paneWidth(), confirmed)
	} else {
		r, err := startRunner(m.childArgv(c, args, confirmed), childEnv(os.Environ(), m.paneWidth()), m.paneWidth())
		if err != nil {
			target.add(ui.StyleFail.Render("✘ "+err.Error()), "")
			target.state = tabFailed
			return nil
		}
		j = r
	}
	target.job, target.command, target.started, target.state = j, c.Name, m.now(), tabRunning
	return tea.Batch(wait(target), m.wake())
}

func wait(t *tab) tea.Cmd {
	j := t.job
	return func() tea.Msg { return jobMsg{t: t, ev: j.next()} }
}

func (m *model) onJob(msg jobMsg) tea.Cmd {
	t, ev := msg.t, msg.ev
	switch {
	case ev.done:
		t.live = ""
		m.dropAsks(t)
		took := ui.StyleDim.Render("  ·  " + ui.Elapsed(ev.elapsed))
		switch {
		case ev.err != nil:
			t.add(ui.StyleFail.Render("✘ "+t.command+": "+ev.err.Error())+took, "")
			t.state = tabFailed
		case t.job.stopped():
			t.add(ui.StyleWarn.Render("■ "+t.command+" stopped")+took, "")
			t.state = tabFailed
		case ev.code != 0:
			t.add(ui.StyleFail.Render(fmt.Sprintf("✘ %s exited %d", t.command, ev.code))+took, "")
			t.state = tabFailed
		default:
			t.add(ui.StylePass.Render("✔ "+t.command+" done")+took, "")
			t.state = tabOK
		}
		return m.refresh()
	case ev.ask != nil:
		ev.ask.tab = t
		m.enqueue(ev.ask)
	case ev.clip != "":
		return tea.Batch(m.copy(ev.clip), wait(t))
	case ev.partial:
		t.live = ev.live
	default:
		t.live = ""
		t.add(ev.line)
	}
	return wait(t)
}

func (m *model) setMouse(on bool) {
	m.mouse = on
	m.clearSelection()
	if on {
		m.say("mouse on: drag selects and copies, the wheel scrolls  ·  alt+m turns it off", ui.StyleDim)
	} else {
		m.say("mouse off: the terminal's own selection works  ·  alt+m turns it back on", ui.StyleDim)
	}
}

func (m *model) showHistory(args []string) {
	t := m.tabs[1]
	m.selectTab(1)
	if len(args) > 0 && args[0] == "clear" {
		m.hist.Clear()
		t.add(ui.StyleDim.Render("history cleared"), "")
		return
	}
	items := m.hist.Items()
	if len(items) > 50 {
		items = items[len(items)-50:]
	}
	for i, l := range items {
		t.add(ui.StyleDim.Render(fmt.Sprintf("%4d  ", i+1)) + l)
	}
	t.add("")
}

func (m *model) help(args []string) {
	t := m.tabs[1]
	m.selectTab(1)
	dim, info := ui.StyleDim.Render, ui.StyleInfo.Render
	if len(args) > 0 {
		m.echo(t, "help "+args[0])
		if _, ok := m.command(args[0]); ok {
			t.add(dim("  ")+info(m.name+" help "+args[0])+dim(" prints its flags and examples; run it outside, or type ")+
				info(args[0]+" --help"), "")
		} else {
			t.add(ui.StyleFail.Render("✘ "+args[0]+" is not a "+m.name+" command"), "")
		}
		return
	}
	width := len("close [tab]")
	for _, c := range m.spec.Commands {
		width = max(width, lipgloss.Width(c.Name+" "+c.Args))
	}
	m.echo(t, "help")
	t.add("", ui.StyleBold.Render("commands"))
	for _, c := range m.spec.Commands {
		if c.Hidden {
			continue
		}
		mark := ""
		switch {
		case c.Screen:
			mark = dim("  full screen, comes back here")
		case c.Tab:
			mark = dim("  in a tab of its own")
		}
		if c.Writes != nil && c.Writes(nil) {
			mark += dim("  asks first")
		}
		t.add("  " + pad(info(c.Name)+" "+dim(c.Args), width+2) + c.Summary + mark)
	}
	t.add("", ui.StyleBold.Render("shell"),
		"  "+pad(info("help"), width+2)+"this list",
		"  "+pad(info("clear"), width+2)+"empty the tab in front, ctrl+l",
		"  "+pad(info("close")+" "+dim("[tab]"), width+2)+"close a finished job's tab, alt+w",
		"  "+pad(info("history")+" "+dim("[clear]"), width+2)+"the last lines typed, or forget them",
		"  "+pad(info("mouse")+" "+dim("[on|off]"), width+2)+"mouse selection and the wheel, alt+m",
		"  "+pad(info("exit"), width+2)+"leave, ctrl+d",
		"", ui.StyleBold.Render("keys"),
		dim("  tab completes, again walks the menu  ·  ↑↓ history by prefix  ·  ctrl+r searches it  ·  → accepts the grey suggestion"),
		dim("  ctrl+c stops the job in front, twice leaves  ·  ctrl+z suspends when nothing runs  ·  pgup/pgdn or the wheel scroll  ·  drag copies"),
		dim("  alt+1..9 or tab on an empty line switch tabs  ·  every command runs on its own too: "+m.name+" <command>"), "")
}
