// Package release downloads the tool's prebuilt binary, for a tool whose identity names a
// Releases address. It is the other way to get a build onto a machine: the usual one builds
// the source in a container, and needs git and Docker or Podman; this one needs neither.
//
// A release is a directory of files at one address, the ones `./build.sh dist` writes:
//
//	<name>-<os>-<arch>   one static binary per platform
//	SHA256SUMS           the checksum of each file
//	COMMIT               the commit the binaries were built from
//
// Rules it encodes:
//
//   - The commit is the identity, as everywhere else: COMMIT is compared with the installed
//     commit, so "is there a newer release" costs one small request.
//   - A binary is never run before its checksum matched SHA256SUMS.
//   - The address is https. Plain http is accepted only for this machine (a test, a local
//     mirror): the checksum comes from the same place as the binary, so it protects against a
//     damaged download and the connection protects against a replaced one.
//   - Every request has a time limit and a size limit, and nothing asks a question.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"tailchess/internal/kit/tool"
)

// The files of a release beside the binaries.
const (
	CommitFile = "COMMIT"
	SumsFile   = "SHA256SUMS"
)

// DownloadTimeout bounds the download of the binary and its checksums.
const DownloadTimeout = 10 * time.Minute

const (
	maxSmall  = 1 << 20   // COMMIT and SHA256SUMS
	maxBinary = 512 << 20 // one binary
)

// Asset is the name of this machine's binary in a release, as build.sh dist names it.
func Asset() string { return AssetFor(runtime.GOOS, runtime.GOARCH) }

// AssetFor is the name of the binary for one platform.
func AssetFor(goos, goarch string) string { return tool.Name() + "-" + goos + "-" + goarch }

// CheckAddress reports why base cannot be a release address, or nil.
func CheckAddress(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%q is not a release address: give an https URL", base)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
		return fmt.Errorf("the release address %s is plain http: only https is downloaded from", base)
	}
	return fmt.Errorf("%q is not a release address: give an https URL", base)
}

// Commit asks the release at base which commit it was built from.
func Commit(ctx context.Context, base string) (string, error) {
	b, err := get(ctx, base, CommitFile, maxSmall)
	if err != nil {
		return "", err
	}
	c := strings.ToLower(strings.TrimSpace(string(b)))
	if len(c) < 7 || len(c) > 64 || strings.Trim(c, "0123456789abcdef") != "" {
		return "", fmt.Errorf("%s/%s does not hold a commit hash", base, CommitFile)
	}
	return c, nil
}

// Download fetches this machine's binary from the release at base into dir, checks it against
// the release's SHA256SUMS and makes it executable. It returns the path of the binary. A
// binary that does not match is removed and never returned.
func Download(ctx context.Context, base, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, DownloadTimeout)
	defer cancel()
	asset := Asset()
	sums, err := get(ctx, base, SumsFile, maxSmall)
	if err != nil {
		return "", err
	}
	want := sumOf(string(sums), asset)
	if want == "" {
		return "", fmt.Errorf("the release at %s has no %s: it was not built for this platform", base, asset)
	}
	resp, err := open(ctx, base, asset)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	// The binary keeps the tool's name, so the installer it runs finds itself under it.
	path := filepath.Join(dir, tool.Name())
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxBinary+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		err = fmt.Errorf("the download of %s stopped: %w", asset, deadline(ctx, err))
	case n > maxBinary:
		err = fmt.Errorf("%s is larger than %d MiB: not downloaded", asset, maxBinary>>20)
	case hex.EncodeToString(h.Sum(nil)) != want:
		err = fmt.Errorf("the checksum of %s does not match %s: the download is damaged or was replaced", asset, SumsFile)
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// sumOf is the lower-case checksum of name in a SHA256SUMS text, "" when it has none. A line
// is "<hex>  <name>", and a binary-mode line has "*" before the name.
func sumOf(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == sha256.Size*2 {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

func open(ctx context.Context, base, file string) (*http.Response, error) {
	if err := CheckAddress(base); err != nil {
		return nil, err
	}
	addr := strings.TrimRight(base, "/") + "/" + file
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", tool.Name())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach %s: %w", addr, deadline(ctx, err))
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", addr, resp.Status)
	}
	return resp, nil
}

func get(ctx context.Context, base, file string, limit int64) ([]byte, error) {
	resp, err := open(ctx, base, file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("could not read %s/%s: %w", base, file, deadline(ctx, err))
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s/%s is too large to be what it is named", base, file)
	}
	return b, nil
}

// deadline words a request that ran past its limit.
func deadline(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("it took too long and was stopped")
	}
	return err
}
