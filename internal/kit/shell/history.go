package shell

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/tool"
)

// History is the typed lines, oldest first, kept in a file under the tool's state directory.
//
// Only command lines are recorded. An answer typed to a question a command asked (a name, a
// confirmation, a secret above all) never is: history is a file on disk that outlives the
// session, and a password in it is a password in plain text.
type History struct {
	items []string
	pos   int
	draft string
	path  string
}

// HistoryMax is how many lines are kept.
const HistoryMax = 1000

// HistoryPath is where the shell keeps its history by default: shell-history in the tool's
// state directory (tool.StateDir: <PREFIX>_STATE_DIR, else $XDG_STATE_HOME/<tool>, else
// ~/.local/state/<tool>).
func HistoryPath() string {
	return filepath.Join(tool.StateDir(), "shell-history")
}

// LoadHistory reads path; a missing or unreadable file is an empty history, never an error,
// because a shell that will not open over its history file is worse than one that forgot. An
// empty path keeps nothing on disk.
func LoadHistory(path string) *History {
	h := &History{path: path}
	if path != "" {
		if f, err := os.Open(path); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				if l := strings.TrimSpace(sc.Text()); l != "" {
					h.items = append(h.items, l)
				}
			}
			_ = f.Close()
		}
	}
	if len(h.items) > HistoryMax {
		h.items = h.items[len(h.items)-HistoryMax:]
	}
	h.pos = len(h.items)
	return h
}

// Items is the history, oldest first.
func (h *History) Items() []string { return append([]string(nil), h.items...) }

// Add records a line, once if it repeats the last, and saves.
func (h *History) Add(line string) {
	line = strings.TrimSpace(line)
	h.pos, h.draft = len(h.items), ""
	if line == "" {
		return
	}
	if n := len(h.items); n == 0 || h.items[n-1] != line {
		h.items = append(h.items, line)
		if len(h.items) > HistoryMax {
			h.items = h.items[len(h.items)-HistoryMax:]
		}
	}
	h.pos = len(h.items)
	h.save()
}

// Clear forgets every line, on disk too.
func (h *History) Clear() {
	h.items, h.pos, h.draft = nil, 0, ""
	if h.path != "" {
		_ = os.Remove(h.path)
	}
}

// Prev steps back to the previous line that starts with what was typed before browsing began,
// keeping that as the draft Next returns to. Typing "dep" and pressing up walks the lines that
// start with "dep", which is what someone who typed a prefix wants; an empty line walks all.
func (h *History) Prev(draft string) (string, bool) {
	if h.pos == len(h.items) {
		h.draft = draft
	}
	for i := h.pos - 1; i >= 0; i-- {
		if strings.HasPrefix(h.items[i], h.draft) && h.items[i] != h.draft {
			h.pos = i
			return h.items[i], true
		}
	}
	return "", false
}

// Next steps forward through the same prefix, ending on the draft.
func (h *History) Next() (string, bool) {
	if h.pos >= len(h.items) {
		return "", false
	}
	for i := h.pos + 1; i < len(h.items); i++ {
		if strings.HasPrefix(h.items[i], h.draft) && h.items[i] != h.draft {
			h.pos = i
			return h.items[i], true
		}
	}
	h.pos = len(h.items)
	return h.draft, true
}

// Reset ends browsing, so the next Prev starts from the newest line again.
func (h *History) Reset() { h.pos, h.draft = len(h.items), "" }

// Search is the newest line before index from that contains query, and its index, for the
// reverse search: from len(Items()) starts at the newest, the index found continues past it.
func (h *History) Search(query string, from int) (string, int, bool) {
	for i := min(from, len(h.items)) - 1; i >= 0; i-- {
		if strings.Contains(h.items[i], query) {
			return h.items[i], i, true
		}
	}
	return "", -1, false
}

// Suggest is the newest history line that extends prefix, for the ghost text.
func (h *History) Suggest(prefix string) string {
	if strings.TrimSpace(prefix) == "" {
		return ""
	}
	for i := len(h.items) - 1; i >= 0; i-- {
		if s := h.items[i]; len(s) > len(prefix) && strings.HasPrefix(s, prefix) {
			return s
		}
	}
	return ""
}

// save writes the file whole, through a temporary file and a rename at 0600 in a 0700
// directory: the lines can carry names and identifiers nobody else on the machine should read,
// and a crash mid-write must leave the old history, not half of it.
func (h *History) save() {
	if h.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(h.path), 0o700)
	_ = fsx.WriteFile(h.path, []byte(strings.Join(h.items, "\n")+"\n"), 0o600)
}
