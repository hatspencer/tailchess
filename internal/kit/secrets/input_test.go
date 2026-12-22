package secrets

import (
	"errors"
	"strings"
	"testing"
)

type fakeAsker struct {
	tty    bool
	answer string
	asked  string
}

func (f *fakeAsker) Interactive() bool { return f.tty }

func (f *fakeAsker) AskSecret(q, def string) (string, error) {
	f.asked = q
	return f.answer, nil
}

func TestReadSecretFromATerminal(t *testing.T) {
	a := &fakeAsker{tty: true, answer: "  fake-typed  "}
	v, err := ReadSecret(a, strings.NewReader("ignored"), "API token:")
	if err != nil || v != "fake-typed" || a.asked != "API token:" {
		t.Errorf("got %q %v, asked %q", v, err, a.asked)
	}
}

func TestReadSecretFromAPipe(t *testing.T) {
	v, err := ReadSecret(&fakeAsker{}, strings.NewReader("-----BEGIN FAKE-----\nline\n-----END FAKE-----\n"), "")
	if err != nil || v != "-----BEGIN FAKE-----\nline\n-----END FAKE-----" {
		t.Errorf("got %q %v", v, err)
	}
	if _, err := ReadSecret(nil, strings.NewReader("\n"), ""); err == nil {
		t.Error("an empty pipe gave a value")
	}
	if _, err := ReadSecret(nil, strings.NewReader(strings.Repeat("x", maxSecret+1)), ""); err == nil {
		t.Error("an unbounded pipe was accepted")
	}
}

func TestMask(t *testing.T) {
	for in, want := range map[string]string{
		"":                    "",
		"short":               "****",
		"elevenchars":         "****",
		"fake-token-abcd1234": "****1234",
		"fake-token-ééééwxyz": "****wxyz",
	} {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMemory(t *testing.T) {
	m := NewMemory()
	if err := m.Set("B", "fake"); err != nil {
		t.Fatal(err)
	}
	_ = m.Set("A", "fake")
	if v, err := m.Get("B"); err != nil || v != "fake" {
		t.Errorf("get %q %v", v, err)
	}
	ents, _ := m.List()
	if len(ents) != 2 || ents[0].Name != "A" {
		t.Errorf("list %v", ents)
	}
	_ = m.Delete("B")
	if _, err := m.Get("B"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}
