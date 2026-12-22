package main

// Release-contract tests: the agreements between `./build.sh dist`, which writes the files of
// a release, install.sh, which downloads them with curl or wget, and the binary, which
// downloads them itself on `update`. Like dist_test.go, no per-package test sees all three.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"tailchess/internal/app"
	"tailchess/internal/kit/release"
)

// TestTheReleaseAddressIsTheSameEverywhere: install.sh installs from RELEASES_DEFAULT and
// `update` from the identity's Releases. One empty and one set would install a release that
// then never updates, or build a tool that then updates to a download.
func TestTheReleaseAddressIsTheSameEverywhere(t *testing.T) {
	m := regexp.MustCompile(`(?m)^RELEASES_DEFAULT=(.*)$`).FindStringSubmatch(installScript(t))
	if m == nil {
		t.Fatal("install.sh has no top-level RELEASES_DEFAULT= assignment")
	}
	inScript := strings.TrimRight(strings.Trim(strings.TrimSpace(m[1]), `"'`), "/")
	inBinary := strings.TrimRight(strings.TrimSpace(app.Identity.Releases), "/")
	if inScript != inBinary {
		t.Errorf("install.sh has RELEASES_DEFAULT=%q, internal/app/identity.go has Releases %q: set both to the same address, or leave both empty", inScript, inBinary)
	}
	if inBinary != "" {
		if err := release.CheckAddress(inBinary); err != nil {
			t.Error(err)
		}
	}
}

// TestDistWritesTheFilesAReleaseIs: the names install.sh and the binary ask for are the
// names dist writes.
func TestDistWritesTheFilesAReleaseIs(t *testing.T) {
	build, inst := buildScript(t), installScript(t)
	if !strings.Contains(build, `"dist/$BINARY-${p%/*}-${p#*/}"`) {
		t.Error("build.sh dist no longer names a binary dist/<name>-<os>-<arch>, which release.AssetFor and install.sh ask for")
	}
	if got := release.AssetFor("linux", "arm64"); got != "tchess-linux-arm64" {
		t.Errorf("release.AssetFor = %q, want <name>-<os>-<arch>", got)
	}
	if !strings.Contains(inst, `asset="$BINARY-$os-$arch"`) {
		t.Error("install.sh no longer asks for <name>-<os>-<arch>")
	}
	for _, f := range []string{release.CommitFile, release.SumsFile} {
		if !strings.Contains(build, ">dist/"+f) && !strings.Contains(build, ">"+f) {
			t.Errorf("build.sh dist does not write %s", f)
		}
		if !strings.Contains(inst, f) {
			t.Errorf("install.sh does not download %s", f)
		}
	}
}

// TestTheInstallerInstallsAReleaseItChecked runs install.sh against a release on this machine
// whose binary is a script that records how it was run. The installer must run it only when
// its checksum matches, and with no git and no container engine.
func TestTheInstallerInstallsAReleaseItChecked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is for Linux and macOS")
	}
	_, curlErr := exec.LookPath("curl")
	_, wgetErr := exec.LookPath("wget")
	_, sumErr := exec.LookPath("sha256sum")
	_, shasumErr := exec.LookPath("shasum")
	if (curlErr != nil && wgetErr != nil) || (sumErr != nil && shasumErr != nil) {
		t.Skip("needs curl or wget, and sha256sum or shasum")
	}
	binary := "#!/bin/sh\nprintf '%s|%s\\n' \"$*\" \"$TCHESS_INSTALL_VERSION\" > \"$KIT_TEST_MARK\"\n"
	h := sha256.Sum256([]byte(binary))
	asset := release.Asset()
	for _, c := range []struct {
		name, sum string
		installs  bool
	}{
		{"a checksum that matches", hex.EncodeToString(h[:]), true},
		{"a checksum that does not match", strings.Repeat("0", 64), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{
				"COMMIT":     "0123456789abcdef0123456789abcdef01234567\n",
				"SHA256SUMS": strings.Repeat("f", 64) + "  tchess-other-arch\n" + c.sum + "  " + asset + "\n",
				asset:        binary,
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, ok := files[strings.TrimPrefix(r.URL.Path, "/rel/")]
				if !ok {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			home := t.TempDir()
			mark := filepath.Join(home, "installer-ran")
			cmd := exec.Command("sh", "install.sh")
			cmd.Env = []string{
				"HOME=" + home, "PATH=" + os.Getenv("PATH"), "NO_COLOR=1",
				"TCHESS_RELEASES=" + srv.URL + "/rel", "TCHESS_ALLOW_ROOT=1",
				"TCHESS_CONTAINER_ENGINE=no-such-engine", "KIT_TEST_MARK=" + mark,
			}
			out, err := cmd.CombinedOutput()
			got, markErr := os.ReadFile(mark)
			switch {
			case c.installs && err != nil:
				t.Fatalf("install.sh failed: %v\n%s", err, out)
			case c.installs && string(got) != "install -f|0123456789ab\n":
				t.Errorf("the downloaded binary ran as %q (%v), want install -f with the release's commit\n%s", got, markErr, out)
			case !c.installs && err == nil:
				t.Errorf("install.sh succeeded with a checksum that does not match\n%s", out)
			case !c.installs && markErr == nil:
				t.Error("install.sh ran a binary that failed its checksum")
			case !c.installs && !strings.Contains(string(out), "Nothing was installed"):
				t.Errorf("install.sh does not say that nothing was installed\n%s", out)
			}
			if left, _ := filepath.Glob(filepath.Join(home, ".cache", "tchess-install.*")); len(left) != 0 {
				t.Errorf("install.sh left %v behind", left)
			}
		})
	}
}

// TestAnInstallOfSourceIgnoresTheRelease: a ref, an expected commit or the switch asks for a
// build, and a release holds only the default branch's.
func TestAnInstallOfSourceIgnoresTheRelease(t *testing.T) {
	inst := installScript(t)
	for _, want := range []string{`"${TCHESS_FROM_SOURCE:-}" != 1`, `-z "${TCHESS_REF:-}"`, `-z "${TCHESS_COMMIT:-}"`} {
		if !strings.Contains(inst, want) {
			t.Errorf("install.sh's wants_release no longer tests %s", want)
		}
	}
}
