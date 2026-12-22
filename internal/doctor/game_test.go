package doctor

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"tailchess/internal/config"
	"tailchess/internal/kit/tool"
	"tailchess/internal/tailnet"
)

// stubTailnet replaces the local tailscale and the ports of this machine for one test.
func stubTailnet(t *testing.T, self tailnet.Self, binErr, statusErr error) {
	t.Helper()
	b, s, l, p := tailnetBinary, tailnetStatus, tryListen, ProbeGame
	t.Cleanup(func() { tailnetBinary, tailnetStatus, tryListen, ProbeGame = b, s, l, p })
	tailnetBinary = func() (string, error) { return "/usr/bin/tailscale", binErr }
	tailnetStatus = func(context.Context) (tailnet.Self, []tailnet.Peer, error) {
		return self, []tailnet.Peer{{Host: "pal", Online: true}, {Host: "attic"}}, statusErr
	}
	tryListen = func(string) error { return nil }
	ProbeGame = nil
	t.Setenv(tailnet.EnvListen(), "")
	t.Setenv(tool.Env("DATA_DIR"), t.TempDir())
}

func emptyConfig(t *testing.T) *config.Config {
	return config.Load(filepath.Join(t.TempDir(), "config"), nil)
}

func find(t *testing.T, rs []Result, label string) Result {
	t.Helper()
	for _, r := range rs {
		if r.Label == label {
			return r
		}
	}
	t.Fatalf("no %q in %+v", label, rs)
	return Result{}
}

var up = tailnet.Self{Running: true, State: "Running", Host: "box", DNSName: "box.tail1234.ts.net",
	IPs: []string{"100.64.0.7"}, Login: "ada@example.com", Tailnet: "ada@example.com", Relay: "fra"}

func TestTailscaleUp(t *testing.T) {
	stubTailnet(t, up, nil, nil)
	network, game := gameChecks(context.Background(), emptyConfig(t))
	for label, want := range map[string]string{"tailnet": "tail1234.ts.net, 1 peer online",
		"address": "100.64.0.7 (box)", "DERP region": "fra"} {
		if r := find(t, network, label); r.Level != Pass || r.Value != want {
			t.Errorf("%s: %+v, want %q", label, r, want)
		}
	}
	for _, r := range network {
		if strings.Contains(r.Value, "ada@") {
			t.Errorf("the report shows an email address: %+v", r)
		}
	}
	if r := find(t, game, "game port"); r.Level != Pass || r.Value != "free: 100.64.0.7:6464, 127.0.0.1:6464" {
		t.Errorf("%+v", r)
	}
	if r := find(t, game, "saved games"); r.Level != Pass {
		t.Errorf("%+v", r)
	}
}

// Without tailscale the computer still plays, so nothing there fails the exit code.
func TestNoTailscaleOnlyWarns(t *testing.T) {
	for name, c := range map[string]struct {
		self           tailnet.Self
		binErr, status error
		label          string
	}{
		"missing":    {tailnet.Self{}, errors.New("not found"), nil, "tailscale"},
		"silent":     {tailnet.Self{}, nil, errors.New("no daemon"), "tailnet"},
		"logged out": {tailnet.Self{State: "NeedsLogin"}, nil, nil, "tailnet"},
	} {
		t.Run(name, func(t *testing.T) {
			stubTailnet(t, c.self, c.binErr, c.status)
			network, game := gameChecks(context.Background(), emptyConfig(t))
			if r := find(t, network, c.label); r.Level != Warn || len(r.Hints) == 0 {
				t.Errorf("%+v", r)
			}
			if n := (Report{Sections: []Section{{Results: network}, {Results: game}}}).Failures(); n != 0 {
				t.Errorf("%d failures", n)
			}
			if r := find(t, game, "game port"); r.Value != "free: 127.0.0.1:6464" {
				t.Errorf("%+v", r)
			}
		})
	}
}

func TestGamePortInUse(t *testing.T) {
	stubTailnet(t, up, nil, nil)
	tryListen = func(string) error { return &net.OpError{Op: "listen", Err: syscall.EADDRINUSE} }
	if r := portChecks(context.Background(), up, nil, 6464)[0]; r.Level != Warn || !strings.Contains(r.Value, "already in use") {
		t.Errorf("%+v", r)
	}
	ProbeGame = func(context.Context, string) (string, bool) { return "rapid 10+5\x1b[2J", true }
	if r := portChecks(context.Background(), up, nil, 6464)[0]; r.Level != Pass || !strings.HasSuffix(r.Value, "rapid 10+5") {
		t.Errorf("%+v", r)
	}
	ProbeGame = func(context.Context, string) (string, bool) { return "", false }
	if r := portChecks(context.Background(), up, nil, 6464)[0]; r.Level != Warn {
		t.Errorf("another program's port: %+v", r)
	}
	tryListen = func(string) error { return syscall.EACCES }
	if r := portChecks(context.Background(), up, nil, 80)[0]; r.Level != Warn || !strings.Contains(r.Value, "cannot listen") {
		t.Errorf("%+v", r)
	}
}

// The real try sees a port that another listener holds.
func TestTryListen(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := tryListen(addr); !errors.Is(err, syscall.EADDRINUSE) {
		t.Errorf("a held port: %v", err)
	}
	_ = l.Close()
	if err := tryListen(addr); err != nil {
		t.Errorf("a free port: %v", err)
	}
}

func TestGamePortSetting(t *testing.T) {
	if p := gamePort(emptyConfig(t)); p != tailnet.DefaultPort {
		t.Errorf("default %d", p)
	}
	if _, ok := config.Lookup("port"); !ok {
		t.Skip("this build has no port setting")
	}
	t.Setenv(tool.Env("PORT"), strconv.Itoa(7000))
	if p := gamePort(emptyConfig(t)); p != 7000 {
		t.Errorf("set to 7000, got %d", p)
	}
}

func TestGamesDir(t *testing.T) {
	t.Setenv(tool.Env("DATA_DIR"), "")
	t.Setenv("XDG_DATA_HOME", "/data")
	if d := gamesDir(); d != filepath.Join("/data", tool.Name(), "games") {
		t.Errorf("XDG: %q", d)
	}
	t.Setenv(tool.Env("DATA_DIR"), "/elsewhere")
	if d := gamesDir(); d != "/elsewhere/games" {
		t.Errorf("override: %q", d)
	}
}
