package tailnet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"

	"tailchess/internal/kit/tool"
	"tailchess/internal/plain"
)

// DefaultPort is the TCP port of a game when nothing names another.
const DefaultPort = 6464

// EnvListen is the name of the variable that replaces the addresses a host listens on, as a
// comma separated list of host or host:port. For a machine whose tailnet address the CLI does
// not report, or a test on a LAN.
func EnvListen() string { return tool.Env("LISTEN") }

// ListenAddrs works out where a host listens, and reads the local tailscale to do so. notes
// are things worth saying before the game starts, such as tailscale being down: that is not an
// error, because a game on this machine alone still works. err is a port or an EnvListen that
// cannot be used. self is zero when tailscale did not answer. A port of 0 is DefaultPort.
//
// The addresses are this machine's tailnet IPv4 address and loopback, and nothing else. Never
// 0.0.0.0: the game has no authentication of its own, it relies on the tailnet saying who is
// connecting, so an address the tailnet does not cover must not accept anyone. Loopback is
// there for the host's own player and for looking for games on this machine.
func ListenAddrs(ctx context.Context, port int) (addrs, notes []string, self Self, err error) {
	self, _, serr := Status(ctx)
	if serr != nil {
		self = Self{}
	}
	addrs, notes, err = ListenAddrsFor(self, serr, port)
	return addrs, notes, self, err
}

// ListenAddrsFor is ListenAddrs against a status already read, for callers that hold one.
// statusErr is the error of that read.
func ListenAddrsFor(self Self, statusErr error, port int) (addrs, notes []string, err error) {
	if port == 0 {
		port = DefaultPort
	}
	if port < 1 || port > 65535 {
		return nil, nil, fmt.Errorf("port %d is out of range: 1 to 65535", port)
	}
	p := strconv.Itoa(port)
	if env := strings.TrimSpace(os.Getenv(EnvListen())); env != "" {
		if addrs, err = splitAddrs(env, p); err != nil {
			return nil, nil, err
		}
		notes = append(notes, fmt.Sprintf("listening where %s says: %s", EnvListen(), strings.Join(addrs, ", ")))
		// The person hosting chose the addresses, so what tailscale would add changes nothing.
		return addrs, notes, nil
	}
	if statusErr == nil && self.Up() {
		addrs = append(addrs, net.JoinHostPort(self.IPv4(), p))
	}
	addrs = append(addrs, net.JoinHostPort("127.0.0.1", p))
	switch {
	case statusErr != nil:
		notes = append(notes, "tailscale did not answer, so only this machine can join: "+plain.Line(statusErr.Error()))
	case !self.Running:
		notes = append(notes, "tailscale is "+self.StateText()+", so only this machine can join; start it with: tailscale up")
	case self.IPv4() == "":
		notes = append(notes, "this machine has no tailnet IPv4 address, so only it can join")
	}
	return addrs, notes, nil
}

// splitAddrs reads a list of host or host:port, and gives port to those without one.
func splitAddrs(list, port string) ([]string, error) {
	var addrs []string
	for _, a := range strings.Split(list, ",") {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(a); err != nil {
			a = net.JoinHostPort(strings.Trim(a, "[]"), port)
		}
		addrs = append(addrs, a)
	}
	if len(addrs) == 0 {
		return nil, errors.New(EnvListen() + " names no address")
	}
	return addrs, nil
}

// Up reports whether other machines can reach this one over the tailnet.
func (s Self) Up() bool { return s.Running && s.IPv4() != "" }

// StateText is tailscale's state in words: "stopped", "not logged in", "not running".
func (s Self) StateText() string {
	switch s.State {
	case "":
		return "not running"
	case "NeedsLogin":
		return "not logged in"
	case "NeedsMachineAuth":
		return "waiting for an admin to approve this machine"
	}
	return strings.ToLower(plain.Line(s.State))
}

// ShortHost is the name a friend types to reach this machine: the first label of the MagicDNS
// name, which is what resolves on every other machine of the tailnet. The OS host name is only
// a fallback, it may differ.
func (s Self) ShortHost() string {
	if h, _, _ := strings.Cut(s.DNSName, "."); h != "" {
		return h
	}
	if s.Host != "" {
		return s.Host
	}
	h, _ := os.Hostname()
	return plain.Line(h)
}

// PlayerName is what to call the person at this machine until they choose a name: the first
// name of the tailnet user, else the local part of the login, else the OS user, else the host
// name. A zero self is a machine without tailscale. The result is always a plain.Name.
func PlayerName(self Self) string {
	// The user of a tagged device is "Tagged Devices", which is nobody's name.
	if !tagged(self.Login) {
		if f := strings.Fields(plain.Line(self.Name)); len(f) > 0 {
			// Some identity providers give the login as the display name.
			first, _, _ := strings.Cut(f[0], "@")
			if first != "" {
				return plain.Name(first)
			}
		}
		if l, _, _ := strings.Cut(plain.Line(self.Login), "@"); l != "" {
			return plain.Name(l)
		}
	}
	if u := osUser(); u != "" {
		return plain.Name(u)
	}
	return plain.Name(self.ShortHost())
}

// osUser is the login name on this machine, or "".
func osUser() string {
	if v := plain.Line(os.Getenv("USER")); v != "" {
		return v
	}
	if u, err := user.Current(); err == nil {
		return plain.Line(u.Username)
	}
	return ""
}
