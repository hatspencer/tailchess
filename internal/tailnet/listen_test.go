package tailnet

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeTailscale stands in for the CLI: a script that answers `status --json` with doc and
// `whois --json` with who, and fails with a message when the document is "".
func fakeTailscale(t *testing.T, doc, who string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"status": doc, "whois": who} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "tailscale")
	script := "#!/bin/sh\ncat \"" + dir + "/$1\" 2>/dev/null || { echo 'tailscaled is asleep' >&2; exit 1; }\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvTailscale(), bin)
	t.Setenv(EnvListen(), "")
}

func TestTheCLIIsAsked(t *testing.T) {
	fakeTailscale(t, statusDoc, `{"Node":{"Name":"pal.tail1234.ts.net."},"UserProfile":{"LoginName":"bob@example.com","DisplayName":"Bob\u001b[2J"}}`)
	self, peers, err := Status(context.Background())
	if err != nil || self.IPv4() != "100.64.0.7" || len(peers) != 4 || self.Binary == "" {
		t.Errorf("status %+v, %d peers, %v", self, len(peers), err)
	}
	id, err := Whois(context.Background(), "100.64.0.9:1")
	if err != nil || id != (Identity{Login: "bob@example.com", Name: "Bob", Host: "pal"}) {
		t.Errorf("whois %+v %v", id, err)
	}
	if path, via, err := PathTo(context.Background(), "100.64.0.12"); err != nil || path != PathDERP || via != "nyc" {
		t.Errorf("path %q %q %v", path, via, err)
	}
}

func TestListenAddrs(t *testing.T) {
	const local = "127.0.0.1:6464"
	for _, c := range []struct {
		name, doc, listen string
		port              int
		addrs             []string
		note              string // "" is no note at all
	}{
		{"up", statusDoc, "", 0, []string{"100.64.0.7:6464", local}, ""},
		{"another port", statusDoc, "", 7000, []string{"100.64.0.7:7000", "127.0.0.1:7000"}, ""},
		{"stopped", `{"BackendState":"Stopped","Self":{"TailscaleIPs":["100.64.0.7"]}}`, "", 0, []string{local}, "tailscale is stopped"},
		{"logged out", `{"BackendState":"NeedsLogin"}`, "", 0, []string{local}, "tailscale is not logged in"},
		{"no IPv4", `{"BackendState":"Running","Self":{"TailscaleIPs":["fd7a::1"]}}`, "", 0, []string{local}, "no tailnet IPv4"},
		{"no answer", "", "", 0, []string{local}, "tailscaled is asleep"},
		{"override", statusDoc, "10.0.0.5, [::1]:99,,::1", 0, []string{"10.0.0.5:6464", "[::1]:99", "[::1]:6464"}, EnvListen()},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeTailscale(t, c.doc, "")
			t.Setenv(EnvListen(), c.listen)
			addrs, notes, _, err := ListenAddrs(context.Background(), c.port)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(addrs, c.addrs) {
				t.Errorf("addrs %v, want %v", addrs, c.addrs)
			}
			if got := strings.Join(notes, "\n"); (c.note == "") != (got == "") || !strings.Contains(got, c.note) {
				t.Errorf("notes %q, want %q", got, c.note)
			}
		})
	}
}

func TestListenAddrsWithoutTailscale(t *testing.T) {
	t.Setenv(EnvListen(), "")
	t.Setenv(EnvTailscale(), filepath.Join(t.TempDir(), "absent"))
	addrs, notes, self, err := ListenAddrs(context.Background(), 0)
	if err != nil || len(addrs) != 1 || len(notes) != 1 || self.Up() {
		t.Errorf("%v %v %+v %v", addrs, notes, self, err)
	}
}

func TestListenAddrsRefuses(t *testing.T) {
	t.Setenv(EnvListen(), "")
	for _, port := range []int{-1, 65536} {
		if _, _, err := ListenAddrsFor(Self{}, nil, port); err == nil {
			t.Errorf("port %d was accepted", port)
		}
	}
	t.Setenv(EnvListen(), " , ")
	if _, _, err := ListenAddrsFor(Self{}, nil, 0); err == nil {
		t.Error("an override without an address was accepted")
	}
}

func TestPlayerName(t *testing.T) {
	t.Setenv("USER", "osuser")
	for _, c := range []struct {
		self Self
		want string
	}{
		{Self{Name: "Ada Lovelace", Login: "al@example.com"}, "Ada"},
		{Self{Name: "al@example.com", Login: "al@example.com"}, "al"},
		{Self{Login: "al@example.com"}, "al"},
		{Self{Name: "Tagged Devices", Login: "tagged-devices"}, "osuser"},
		{Self{}, "osuser"},
		{Self{Name: "\x1b[2J", Login: "al"}, "al"},
	} {
		if got := PlayerName(c.self); got != c.want {
			t.Errorf("PlayerName(%+v) = %q, want %q", c.self, got, c.want)
		}
	}
}

func TestShortHost(t *testing.T) {
	if got := (Self{DNSName: "box-1.tail1234.ts.net", Host: "box"}).ShortHost(); got != "box-1" {
		t.Errorf("got %q", got)
	}
	if got := (Self{Host: "box"}).ShortHost(); got != "box" {
		t.Errorf("got %q", got)
	}
}
