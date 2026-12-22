//go:build unix

package install

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/kit/release"
	"tailchess/internal/kit/ui"
)

// releaseFixture is a machine with nothing on PATH (so no git and no container engine) and a
// release whose binary is a script that records how it was run. sums says what SHA256SUMS
// holds for it: the true checksum when it is "".
func releaseFixture(t *testing.T, sums string) (home, mark string) {
	t.Helper()
	home = t.TempDir()
	mark = filepath.Join(home, "installer-ran")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("KIT_TEST_MARK", mark)
	binary := "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$*\" \"$TCHESS_INSTALL_VERSION\" \"$TCHESS_INSTALL_BRANCH\" > \"$KIT_TEST_MARK\"\n"
	if sums == "" {
		h := sha256.Sum256([]byte(binary))
		sums = hex.EncodeToString(h[:])
	}
	files := map[string]string{
		release.CommitFile: "0123456789abcdef0123456789abcdef01234567\n",
		release.SumsFile:   sums + "  " + release.Asset() + "\n",
		release.Asset():    binary,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TCHESS_RELEASES", srv.URL+"/")
	return home, mark
}

func scratchLeft(t *testing.T, home string) []string {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(home, ".cache", "tchess-update-*"))
	return left
}

func TestUpdateOfAReleasedToolDownloadsAndNeedsNoGitOrEngine(t *testing.T) {
	home, mark := releaseFixture(t, "")
	var log strings.Builder
	if code := Update(ui.New(&log), UpdateOptions{}); code != 0 {
		t.Fatalf("Update = %d, want 0\n%s", code, log.String())
	}
	got, err := os.ReadFile(mark)
	if err != nil {
		t.Fatalf("the downloaded binary's installer did not run: %v\n%s", err, log.String())
	}
	if want := "install -f|0123456789ab|\n"; string(got) != want {
		t.Errorf("the installer ran as %q, want %q", got, want)
	}
	if left := scratchLeft(t, home); len(left) != 0 {
		t.Errorf("the update left %v behind", left)
	}
}

func TestUpdateNeverRunsADownloadThatFailsItsChecksum(t *testing.T) {
	home, mark := releaseFixture(t, strings.Repeat("0", 64))
	if code := Update(ui.New(&strings.Builder{}), UpdateOptions{}); code != 1 {
		t.Fatalf("Update = %d, want 1 for a checksum that does not match", code)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a binary that failed its checksum was run")
	}
	if left := scratchLeft(t, home); len(left) != 0 {
		t.Errorf("the update left %v behind", left)
	}
}

func TestABranchOfAReleasedToolIsStillBuiltFromSource(t *testing.T) {
	_, mark := releaseFixture(t, "")
	// With nothing on PATH the source route stops at git, which is the proof it was taken.
	if code := Update(ui.New(&strings.Builder{}), UpdateOptions{Branch: "feature/x", BranchSet: true}); code != 1 {
		t.Fatalf("Update -b = %d, want 1 without git", code)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("update -b installed the release")
	}
}
