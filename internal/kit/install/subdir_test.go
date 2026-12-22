package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/kit/tool"
)

// asSubdirTool runs the test as sub, a tool in tools/sub of a repository whose default branch
// is development, and restores tchess afterwards.
func asSubdirTool(t *testing.T) {
	t.Helper()
	tool.Set(tool.Identity{Name: "sub", Subdir: "tools/sub", Branch: "development"})
	t.Cleanup(func() { tool.Set(tool.Identity{Name: "tchess"}) })
}

// monorepo is a git repository with the tool in tools/sub and something else beside it.
func monorepo(t *testing.T) (root string, git func(args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root = t.TempDir()
	git = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "development")
	write("tools/sub/go.mod", "module sub\n\ngo 1.27.0\n")
	write("README.md", "workspace\n")
	git("add", ".")
	git("commit", "-q", "-m", "one")
	git("remote", "add", "origin", "git@example.com:org/workspace.git")
	return root, git
}

func TestIdentityDefaultsKeepTheRootAndMain(t *testing.T) {
	tool.Set(tool.Identity{Name: "tchess"})
	if tool.Subdir() != "" || tool.Branch() != "main" {
		t.Fatalf("defaults: subdir %q branch %q", tool.Subdir(), tool.Branch())
	}
	if got := tool.InTree("/x"); got != "/x" {
		t.Fatalf("InTree at the root = %q", got)
	}
	if SourceName("") != "main" {
		t.Fatalf("SourceName = %q", SourceName(""))
	}
}

func TestSubdirIsCleanedAndJoined(t *testing.T) {
	tool.Set(tool.Identity{Name: "sub", Subdir: "./tools/sub/"})
	defer tool.Set(tool.Identity{Name: "tchess"})
	if tool.Subdir() != "tools/sub" {
		t.Fatalf("Subdir = %q", tool.Subdir())
	}
	if got := tool.InTree("/r"); got != filepath.Join("/r", "tools", "sub") {
		t.Fatalf("InTree = %q", got)
	}
}

// A tool in a subdirectory has no .git of its own, and still knows its origin and head.
func TestASubdirCheckoutHasAnOriginAndAHead(t *testing.T) {
	asSubdirTool(t)
	root, git := monorepo(t)
	dir := filepath.Join(root, "tools", "sub")
	if got, err := SourceOrigin(dir); err != nil || got != "git@example.com:org/workspace.git" {
		t.Fatalf("SourceOrigin = %q, %v", got, err)
	}
	head, err := SourceHead(dir)
	if err != nil || head != git("rev-parse", "--short", "HEAD") {
		t.Fatalf("SourceHead = %q, %v", head, err)
	}
	if SourceName("") != "development" {
		t.Fatalf("SourceName = %q", SourceName(""))
	}
}

// An edit elsewhere in the repository does not make the tool's build dirty; one inside does.
func TestOnlyTheSubdirMakesAHeadDirty(t *testing.T) {
	asSubdirTool(t)
	root, _ := monorepo(t)
	dir := filepath.Join(root, "tools", "sub")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if head, _ := GitHead(dir); strings.HasSuffix(head, "-dirty") {
		t.Fatalf("an edit outside the tool made it dirty: %q", head)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module sub\n\ngo 1.27.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if head, _ := GitHead(dir); !strings.HasSuffix(head, "-dirty") {
		t.Fatalf("an edit inside the tool did not make it dirty: %q", head)
	}
}

// The subdir tree moves when the tool changes and not when the rest of the repository does.
func TestSubdirTreeTracksOnlyTheTool(t *testing.T) {
	asSubdirTool(t)
	root, git := monorepo(t)
	before := SubdirTree(root)
	if before == "" {
		t.Fatal("no tree")
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-q", "-am", "two")
	if got := SubdirTree(root); got != before {
		t.Fatalf("a commit outside the tool moved its tree: %s -> %s", before, got)
	}
	if got := treeOfCheckout(filepath.Join(root, "tools", "sub")); got != before {
		t.Fatalf("treeOfCheckout = %q, want %q", got, before)
	}
	if err := os.WriteFile(filepath.Join(root, "tools", "sub", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if treeOfCheckout(filepath.Join(root, "tools", "sub")) != "" {
		t.Fatal("a dirty tool tree was recorded")
	}
	git("add", ".")
	git("commit", "-q", "-m", "three")
	if SubdirTree(root) == before {
		t.Fatal("a commit inside the tool did not move its tree")
	}
}

func TestRecordedTreeRoundTrip(t *testing.T) {
	p := &Paths{Prefix: t.TempDir()}
	if p.RecordedTree() != "" {
		t.Fatal("tree before any install")
	}
	if err := os.WriteFile(p.TreeFile(), []byte("abc123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p.RecordedTree() != "abc123" {
		t.Fatalf("RecordedTree = %q", p.RecordedTree())
	}
}
