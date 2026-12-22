package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// serve is a release directory: the files by name.
func serve(t *testing.T, files map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestDownloadReturnsTheBinaryThatMatchesItsChecksum(t *testing.T) {
	const body = "#!/bin/sh\necho hi\n"
	base := serve(t, map[string]string{
		Asset():  body,
		SumsFile: sum("other") + "  tchess-plan9-386\n" + sum(body) + " *" + Asset() + "\n",
	})
	dir := t.TempDir()
	path, err := Download(context.Background(), base, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != body {
		t.Errorf("downloaded %q", got)
	}
	if info, _ := os.Stat(path); info.Mode()&0o111 == 0 {
		t.Error("the binary is not executable")
	}
}

func TestDownloadRefusesABinaryThatDoesNotMatch(t *testing.T) {
	base := serve(t, map[string]string{Asset(): "replaced", SumsFile: sum("original") + "  " + Asset() + "\n"})
	dir := t.TempDir()
	_, err := Download(context.Background(), base, dir)
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v, want a checksum error", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a binary that failed its checksum was left behind: %v", entries)
	}
}

func TestDownloadSaysWhenThePlatformHasNoBinary(t *testing.T) {
	base := serve(t, map[string]string{SumsFile: sum("x") + "  tchess-plan9-386\n"})
	_, err := Download(context.Background(), base, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "not built for this platform") {
		t.Fatalf("err = %v", err)
	}
}

func TestCommitReadsAHashAndNothingElse(t *testing.T) {
	base := serve(t, map[string]string{CommitFile: "0123ABCDEF45\n"})
	c, err := Commit(context.Background(), base)
	if err != nil || c != "0123abcdef45" {
		t.Fatalf("Commit = %q, %v", c, err)
	}
	base = serve(t, map[string]string{CommitFile: "<html>not found</html>"})
	if _, err := Commit(context.Background(), base); err == nil {
		t.Error("a page that is not a hash was read as a commit")
	}
	if _, err := Commit(context.Background(), serve(t, nil)); err == nil {
		t.Error("a missing COMMIT gave no error")
	}
}

func TestOnlyHTTPSIsDownloadedFromExceptThisMachine(t *testing.T) {
	// Two lists and not one table: gofmt aligns a table, and a renamed tool has other widths.
	for _, addr := range []string{
		"https://github.com/hatspencer/tailchess/releases/latest/download",
		"http://127.0.0.1:8080/rel",
		"http://localhost/rel",
	} {
		if err := CheckAddress(addr); err != nil {
			t.Errorf("CheckAddress(%q) = %v, want it accepted", addr, err)
		}
	}
	for _, addr := range []string{"http://example.com/rel", "ftp://example.com/rel", "example.com/rel", ""} {
		if err := CheckAddress(addr); err == nil {
			t.Errorf("CheckAddress(%q) accepted it", addr)
		}
	}
}
