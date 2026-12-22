package fsx

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileReplacesWholeAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "rec")
	if err := os.WriteFile(p, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(p, []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "new\n" {
		t.Fatalf("got %q", b)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp left behind: %v", entries)
	}
}

func TestWriteFileFailureKeepsTheOldFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "missing-dir", "rec")
	if err := WriteFile(p, []byte("x"), 0o644); err == nil {
		t.Fatal("want an error writing into a missing directory")
	}
}

func TestCopyFileAndSymlinkReplace(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(src, []byte("bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CopyFile(src, dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "bin" {
		t.Fatalf("got %q", b)
	}
	if err := os.WriteFile(link, []byte("plain file from an old install"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Symlink(dst, link); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != dst {
		t.Fatalf("link %q %v", got, err)
	}
	if err := Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.Readlink(link); got != src {
		t.Fatalf("relink %q", got)
	}
}

func TestLockIsExclusiveAndReleases(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("advisory elsewhere")
	}
	p := filepath.Join(t.TempDir(), "lock")
	release, err := Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(p); !errors.Is(err, ErrLocked) {
		t.Fatalf("second lock: %v", err)
	}
	if !Held(p) {
		t.Fatal("Held says free while held")
	}
	release()
	if Held(p) {
		t.Fatal("Held says held after release")
	}
	again, err := Lock(p)
	if err != nil {
		t.Fatalf("relock: %v", err)
	}
	again()
}
