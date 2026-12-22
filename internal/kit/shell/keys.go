package shell

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/kit/ui"
)

// Keys, in the order they are looked at: a question on the prompt line takes every key first,
// then the history search, then printable text, then the named keys. Keys are matched by
// Keystroke, which always names the modifiers ("ctrl+c", "alt+1", "shift+tab"), never by the
// text a key produced.

// printable is a key that types its text: anything with text and no ctrl or alt held. Shift
// alone still types ("A"), and space arrives as text " ".
func printable(k tea.Key) bool {
	return k.Text != "" && !k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModAlt)
}

func (m *model) key(k tea.Key) tea.Cmd {
	s := k.Keystroke()
	if s != "ctrl+c" && s != "ctrl+d" {
		m.armed = ""
	}
	// Any key dismisses a painted selection, as it does in a terminal.
	m.clearSelection()
	if m.asking() != nil {
		if printable(k) {
			m.ed.Insert(k.Text)
			return nil
		}
		return m.askKey(s)
	}
	if m.search != nil {
		return m.searchKey(k, s)
	}
	if printable(k) {
		m.ed.Insert(k.Text)
		m.menu = menu{}
		m.hist.Reset()
		return nil
	}
	if s != "tab" && s != "shift+tab" {
		m.menu = menu{}
	}
	switch s {
	case "ctrl+c":
		return m.interrupt()
	case "ctrl+z":
		return m.suspend()
	case "ctrl+d":
		if m.ed.Text() != "" {
			m.ed.Key("delete")
			return nil
		}
		return m.leave()
	case "enter":
		line := m.ed.Text()
		m.ed.Set("")
		return m.submit(line)
	case "tab":
		if strings.TrimSpace(m.ed.Text()) == "" {
			m.selectTab((m.active + 1) % len(m.tabs))
			return m.wake()
		}
		m.complete(false)
	case "shift+tab":
		if m.menu.open() {
			m.complete(true)
			return nil
		}
		m.selectTab((m.active + len(m.tabs) - 1) % len(m.tabs))
		return m.wake()
	case "up", "ctrl+p":
		if l, ok := m.hist.Prev(m.ed.Text()); ok {
			m.ed.Set(l)
		}
	case "down", "ctrl+n":
		if l, ok := m.hist.Next(); ok {
			m.ed.Set(l)
		}
	case "ctrl+r":
		m.search = &search{saved: m.ed.Text(), idx: len(m.hist.items)}
	case "right", "end", "ctrl+e", "ctrl+f":
		if g := m.ghost(); g != "" && m.ed.Cursor() == len([]rune(m.ed.Text())) {
			m.ed.Set(g)
			return nil
		}
		m.ed.Key(s)
	case "pgup", "pgdown", "shift+up", "shift+down":
		m.scrollKey(s)
	case "ctrl+l":
		if m.active > 0 {
			m.tabs[m.active].lines, m.tabs[m.active].off = nil, 0
		}
	case "alt+w":
		m.closeTab(m.active)
	case "alt+m":
		m.setMouse(!m.mouse)
	case "esc":
	default:
		if strings.HasPrefix(s, "alt+") && len(s) == 5 && s[4] >= '1' && s[4] <= '9' {
			if i := int(s[4] - '1'); i < len(m.tabs) {
				m.selectTab(i)
				return m.wake()
			}
			return nil
		}
		m.ed.Key(s)
	}
	return nil
}

// suspend is ctrl+z: the shell stops and the parent shell's job control takes over, as for
// any program; fg brings it back. Only when nothing runs: Bubble Tea suspends by sending
// SIGTSTP to the whole process group, so every job of the session would stop with it, and
// a child stopped mid-write is worse than a key that says no.
func (m *model) suspend() tea.Cmd {
	if m.busy() {
		m.say("ctrl+z suspends the shell only when nothing runs  ·  ctrl+c stops the job", ui.StyleWarn)
		return nil
	}
	return tea.Suspend
}

// arm makes the next press of key leave the shell, and says so.
func (m *model) arm(key, why string) {
	m.armed, m.armedAt = key, m.now()
	m.say(why, ui.StyleWarn)
}

// interrupt is ctrl+c. The first one stops the job in front (or clears the line, or only
// warns); a second one in a row leaves, stopping whatever still runs. Two presses rather than
// one because ctrl+c is a reflex: the reflex should cost a command, never the session.
func (m *model) interrupt() tea.Cmd {
	t := m.tabs[m.active]
	switch {
	case m.armed == "ctrl+c":
		return m.quit()
	case t.running() && !t.job.stopped():
		t.job.stop()
		m.arm("ctrl+c", "stopping "+t.name+"  ·  ctrl+c again leaves the shell")
	case m.ed.Text() != "":
		m.ed.Set("")
		m.hist.Reset()
	case m.busy():
		m.arm("ctrl+c", "a job runs in another tab: ctrl+c again stops it and leaves")
	default:
		m.arm("ctrl+c", "ctrl+c again or ctrl+d leaves")
	}
	return nil
}

// leave is ctrl+d on an empty line: it leaves, asking once more when a job would be stopped.
func (m *model) leave() tea.Cmd {
	if m.busy() && m.armed != "ctrl+d" {
		m.arm("ctrl+d", "a job is still running: ctrl+d again stops it and leaves")
		return nil
	}
	return m.quit()
}

func (m *model) scrollKey(s string) {
	step := max(1, m.paneHeight()-2)
	switch s {
	case "pgdown":
		m.scrollBy(-step)
	case "pgup":
		m.scrollBy(step)
	case "shift+up":
		m.scrollBy(1)
	case "shift+down":
		m.scrollBy(-1)
	}
}

// scrollBy moves the tab in front n lines back into its transcript (negative: forward). At
// the bottom it follows new output; scrolled back, it holds still while output arrives.
func (m *model) scrollBy(n int) {
	if m.active == 0 {
		return
	}
	t := m.tabs[m.active]
	t.off = max(0, min(t.off+n, len(t.all())-m.paneHeight()))
}

// search is the reverse history search, ctrl+r: type to find the newest line containing what
// was typed, ctrl+r again for an older one, enter runs it, esc puts the line back, any other
// key takes the match into the line to edit.
type search struct {
	query, match string
	idx          int
	failed       bool
	saved        string
}

func (m *model) searchAgain(from int) {
	if m.search.query == "" {
		m.search.match, m.search.idx, m.search.failed = "", len(m.hist.items), false
		return
	}
	if line, i, ok := m.hist.Search(m.search.query, from); ok {
		m.search.match, m.search.idx, m.search.failed = line, i, false
		return
	}
	m.search.failed = true
}

func (m *model) searchKey(k tea.Key, s string) tea.Cmd {
	q := m.search
	if printable(k) {
		q.query += k.Text
		m.searchAgain(len(m.hist.items))
		return nil
	}
	switch s {
	case "backspace", "ctrl+h":
		if rs := []rune(q.query); len(rs) > 0 {
			q.query = string(rs[:len(rs)-1])
		}
		m.searchAgain(len(m.hist.items))
	case "ctrl+r":
		m.searchAgain(q.idx)
	case "enter":
		line := q.match
		if line == "" {
			line = q.saved
		}
		m.search = nil
		m.ed.Set("")
		return m.submit(line)
	case "esc", "ctrl+g", "ctrl+c":
		m.ed.Set(q.saved)
		m.search = nil
	default:
		if q.match != "" {
			m.ed.Set(q.match)
		} else {
			m.ed.Set(q.saved)
		}
		m.search = nil
	}
	return nil
}
