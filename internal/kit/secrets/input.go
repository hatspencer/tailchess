package secrets

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// Asker is the part of the kit's prompt.Reader that ReadSecret uses: *prompt.Reader
// satisfies it, and a test passes a fake.
type Asker interface {
	// Interactive reports whether stdin is a terminal.
	Interactive() bool
	// AskSecret prompts without echo; def is shown as kept, never as its value.
	AskSecret(question, def string) (string, error)
}

// maxSecret bounds a value read from a pipe, so `tchess secret set X < /dev/urandom` ends.
const maxSecret = 64 << 10

// ReadSecret reads a secret the safe ways only, never from argv: with a no-echo prompt when
// a is interactive, otherwise the whole of stdin (so `printf %s "$TOKEN" | tchess ...` and
// multi-line values such as a PEM key work), with one trailing newline removed. An empty
// answer is an error.
func ReadSecret(a Asker, stdin io.Reader, question string) (string, error) {
	var v string
	if a != nil && a.Interactive() {
		s, err := a.AskSecret(question, "")
		if err != nil {
			return "", err
		}
		v = strings.TrimSpace(s)
	} else {
		b, err := io.ReadAll(io.LimitReader(stdin, maxSecret+1))
		if err != nil {
			return "", err
		}
		if len(b) > maxSecret {
			return "", fmt.Errorf("the value on stdin is larger than %d bytes", maxSecret)
		}
		v = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if v == "" {
		return "", errors.New("no value given")
	}
	return v, nil
}

// Mask shows a secret as "****" plus its last four characters, for a value long enough that
// four characters give nothing useful away (at least 12); a shorter one is "****" alone, and
// an empty one "". Use it wherever a value would otherwise be displayed.
func Mask(value string) string {
	if value == "" {
		return ""
	}
	n := utf8.RuneCountInString(value)
	if n < 12 {
		return "****"
	}
	r := []rune(value)
	return "****" + string(r[n-4:])
}

// Memory is an in-memory Store for the tests of code that uses one.
type Memory struct {
	mu   sync.Mutex
	vals map[string]string
}

var _ Store = (*Memory)(nil)

// NewMemory is an empty in-memory Store.
func NewMemory() *Memory { return &Memory{vals: map[string]string{}} }

// Get reads name.
func (m *Memory) Get(name string) (string, error) {
	if err := ValidName(name); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vals[name]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

// Set stores value under name.
func (m *Memory) Set(name, value string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if value == "" {
		return fmt.Errorf("%s: an empty value is not stored, delete it instead", name)
	}
	m.mu.Lock()
	m.vals[name] = value
	m.mu.Unlock()
	return nil
}

// Delete removes name.
func (m *Memory) Delete(name string) error {
	m.mu.Lock()
	delete(m.vals, name)
	m.mu.Unlock()
	return nil
}

// List names the stored secrets, sorted.
func (m *Memory) List() ([]Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Entry, 0, len(m.vals))
	for n := range m.vals {
		out = append(out, Entry{Name: n, Backend: "memory"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Backend is "memory".
func (m *Memory) Backend() string { return "memory" }
