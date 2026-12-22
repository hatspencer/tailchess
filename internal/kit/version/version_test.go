package version

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadRecordPrefersTheInstallersRecord(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, RecordFile), []byte("d2df0f3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadRecord(dir); got != "d2df0f3" {
		t.Errorf("ReadRecord = %q, want d2df0f3", got)
	}
}

func TestReadRecordIsEmptyWithoutAFile(t *testing.T) {
	if got := ReadRecord(t.TempDir()); got != "" {
		t.Errorf("ReadRecord of an empty dir = %q, want empty", got)
	}
}

func TestReadRecordRejectsThingsThatAreNotAVersion(t *testing.T) {
	for _, content := range []string{"", "  \n", "two words", "one\ntwo\n"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, RecordFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ReadRecord(dir); got != "" {
			t.Errorf("ReadRecord(%q) = %q, want empty", content, got)
		}
	}
}

func TestMatchesIgnoresDirtyAndLength(t *testing.T) {
	current = "d2df0f3-dirty"
	once.Do(func() {})
	if !Matches("d2df0f3abcdef") {
		t.Error("a dirty local build of the remote commit should count as up to date")
	}
	if Matches("f431e79") {
		t.Error("a different commit should not match")
	}
}

func TestMatchesVersionComparesAnExplicitRecord(t *testing.T) {
	if !MatchesVersion("4c5ab58", "4c5ab58e0f1d") {
		t.Error("a record should match the full hash of its own commit")
	}
	if !MatchesVersion("4c5ab58-dirty", "4c5ab58e0f1d") {
		t.Error("a dirty record should match the commit it was built from")
	}
	if MatchesVersion("dev", "4c5ab58") || MatchesVersion("4c5ab58", "") || MatchesVersion("4c5a", "4c5a") {
		t.Error("dev, an empty remote and a hash under seven characters never match")
	}
}
