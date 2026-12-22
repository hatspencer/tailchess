package ui

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"tailchess/internal/kit/platform"
)

// The automatic copy is gated the way the notification is: a terminal, the switch, and
// the environment variable. A user-requested copy is not, but that is the caller's to test.
func TestCopyValueIsGatedLikeANotification(t *testing.T) {
	t.Setenv(EnvNoClipboard, "")
	SetClipboard(true)
	t.Cleanup(func() { SetClipboard(true) })

	restore := platform.SetTTYForTest(false)
	if ClipboardEnabled() {
		t.Error("the copy is enabled with no terminal")
	}
	restore()

	restore = platform.SetTTYForTest(true)
	defer restore()
	if !ClipboardEnabled() {
		t.Fatal("the copy is disabled on a terminal with nothing turning it off")
	}
	SetClipboard(false)
	if ClipboardEnabled() || CopyValue("widget-42") {
		t.Error("the clipboard preference off did not stop the copy")
	}
	SetClipboard(true)
	t.Setenv(EnvNoClipboard, "1")
	if ClipboardEnabled() || CopyValue("widget-42") {
		t.Errorf("$%s did not stop the copy", EnvNoClipboard)
	}
	t.Setenv(EnvNoClipboard, "")
	if CopyValue("") {
		t.Error("an empty value was copied")
	}
}

// A host shell finds a child's clipboard writes in the output it is about to sanitise, the
// same way it finds notifications, which is what lets a copy made in a tab reach the
// clipboard over ssh.
func TestIsClipboardSequenceMeasuresOSC52AndNothingElse(t *testing.T) {
	seq := ClipboardSequence("widget-42")
	want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("widget-42")) + "\a"
	if seq != want {
		t.Fatalf("sequence = %q, want %q", seq, want)
	}
	if n, ok := IsClipboardSequence(seq + "tail"); !ok || n != len(seq) {
		t.Errorf("not measured correctly: n=%d ok=%v", n, ok)
	}
	if n, ok := IsClipboardSequence("\x1b]52;c;MTIz\x1b\\tail"); !ok || n != len("\x1b]52;c;MTIz\x1b\\") {
		t.Errorf("an ST-terminated sequence was not measured correctly: n=%d ok=%v", n, ok)
	}
	for _, s := range []string{NotifySequence("t", "b"), "\x1b]8;;https://x\x1b\\label", "\x1b[31mred", "plain", "\x1b]52;c;unterminated"} {
		if _, ok := IsClipboardSequence(s); ok {
			t.Errorf("%q was taken for a clipboard write", s)
		}
	}
}

// Over SSH no clipboard tool is run, for the line-mode copy as for the shell's: it would
// reach the remote machine's display, never the clipboard the person pastes from.
func TestNoClipboardToolRunsOverSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "copied")
	for _, name := range []string{"xclip", "xsel", "wl-copy", "pbcopy", "clip.exe"} {
		script := "#!/bin/sh\ncat > " + out + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SSH_TTY", "")
	t.Setenv("SSH_CONNECTION", "10.0.0.1 22 10.0.0.2 22")
	RunClipboardTool("widget-42")
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a clipboard tool ran over SSH")
	}
	t.Setenv("SSH_CONNECTION", "")
	RunClipboardTool("widget-42")
	if b, err := os.ReadFile(out); err != nil || string(b) != "widget-42" {
		t.Fatalf("without SSH the tool did not get the text: %q, %v", b, err)
	}
}
