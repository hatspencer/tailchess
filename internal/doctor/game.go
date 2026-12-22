// The checks of what tchess itself needs: tailscale to find and reach a friend, a port to
// host on, and a place for the saved games. None of them fails the report except a directory
// that cannot be written, because the computer opponent needs neither tailscale nor a port.
package doctor

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"tailchess/internal/config"
	"tailchess/internal/kit/tool"
	"tailchess/internal/plain"
	"tailchess/internal/tailnet"
)

// Seams for tests: the local tailscale, and a try at a port.
var (
	tailnetBinary = tailnet.Binary
	tailnetStatus = tailnet.Status
	tryListen     = func(addr string) error {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		return l.Close()
	}
)

// ProbeGame asks what listens on addr whether it is a tchess game, and describes the game
// in a few words. The package that speaks the game's protocol sets it. While it is nil, a port
// in use is reported without saying by whom.
var ProbeGame func(ctx context.Context, addr string) (game string, ok bool)

// gameChecks are the Tailscale and the Game section, from one read of the tailscale status.
func gameChecks(ctx context.Context, cfg *config.Config) (network, game []Result) {
	var self tailnet.Self
	var peers []tailnet.Peer
	bin, err := tailnetBinary()
	if err != nil {
		network = append(network, warn("tailscale", "the tailscale CLI was not found").
			WithHint("install it from https://tailscale.com/download, then: tailscale up").
			WithHint("games against the computer work without it"))
	} else {
		network = append(network, pass("tailscale", "%s", bin))
		self, peers, err = tailnetStatus(ctx)
		network = append(network, tailnetResults(self, peers, err)...)
	}
	return network, append(portChecks(ctx, self, err, gamePort(cfg)), writable("saved games", gamesDir()))
}

func tailnetResults(self tailnet.Self, peers []tailnet.Peer, err error) []Result {
	const alone = "until then, only this machine can join a game you host"
	switch {
	case err != nil:
		return []Result{warn("tailnet", "tailscale does not answer").WithHint("%s", plain.Line(err.Error())).
			WithHint("is tailscaled running? %s", alone).WithFix("tailscale up")}
	case !self.Running:
		return []Result{warn("tailnet", "tailscale is %s", self.StateText()).WithHint("%s", alone).WithFix("tailscale up")}
	}
	online := 0
	for _, p := range peers {
		if p.Online {
			online++
		}
	}
	out := []Result{pass("tailnet", "%s, %s online", tailnetName(self), plural(online, "peer"))}
	if ip := self.IPv4(); ip != "" {
		out = append(out, pass("address", "%s (%s)", ip, self.ShortHost()))
	} else {
		out = append(out, warn("address", "this machine has no tailnet IPv4 address").
			WithHint("friends cannot join a game hosted here"))
	}
	if self.Relay != "" {
		out = append(out, pass("DERP region", "%s", self.Relay))
	} else {
		out = append(out, skip("DERP region", "not known yet"))
	}
	return out
}

// tailnetName is the tailnet's name, or its MagicDNS suffix when the name is an email address,
// as it is for a personal tailnet: doctor's output gets pasted into public issues.
func tailnetName(self tailnet.Self) string {
	if self.Tailnet != "" && !strings.Contains(self.Tailnet, "@") {
		return self.Tailnet
	}
	if _, suffix, ok := strings.Cut(self.DNSName, "."); ok && suffix != "" {
		return suffix
	}
	return "connected"
}

// gamePort is the `port` setting, or the default when it is unset or no port at all.
func gamePort(cfg *config.Config) int {
	if n, err := strconv.Atoi(cfg.Get("port")); err == nil && n > 0 && n < 65536 {
		return n
	}
	return tailnet.DefaultPort
}

// portChecks tries each address a host would listen on.
func portChecks(ctx context.Context, self tailnet.Self, statusErr error, port int) []Result {
	addrs, _, err := tailnet.ListenAddrsFor(self, statusErr, port)
	if err != nil {
		return []Result{warn("game port", "%v", err).WithHint("a game cannot be hosted until that is set right")}
	}
	for _, addr := range addrs {
		err := tryListen(addr)
		if err == nil {
			continue
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return []Result{warn("game port", "cannot listen on %s", addr).WithHint("%v", err)}
		}
		if ProbeGame != nil {
			if game, ok := ProbeGame(ctx, addr); ok {
				return []Result{pass("game port", "%s is in use by a running %s: %s", addr, tool.Name(), plain.Line(game))}
			}
		}
		return []Result{warn("game port", "%s is already in use", addr).
			WithHint("if %s hosts a game here right now, that is it: %s ls shows it", tool.Name(), tool.Name()).
			WithHint("else host on another port: %s config set port N", tool.Name())}
	}
	return []Result{pass("game port", "free: %s", strings.Join(addrs, ", "))}
}

// gamesDir is where saved games go: games under $TCHESS_DATA_DIR, else under
// $XDG_DATA_HOME/tchess, else under ~/.local/share/tchess. A variable, so a test can
// name its own directory.
var gamesDir = func() string {
	if v := tool.Getenv("DATA_DIR"); v != "" {
		return filepath.Join(v, "games")
	}
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, tool.Name(), "games")
}
