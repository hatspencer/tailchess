// Package tailnet is what tchess needs from the local Tailscale: this machine's tailnet
// address to listen on, the peers to look for games on, and who is on the other end of a
// connection. It drives the tailscale CLI rather than embedding a tailnet node: the machine is already on the tailnet, and the CLI is the stable interface.
package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"tailchess/internal/kit/tool"
	"tailchess/internal/plain"
)

// EnvTailscale is the name of the variable that overrides the tailscale executable.
func EnvTailscale() string { return tool.Env("TAILSCALE") }

// macAppCLI is where the Mac App Store and standalone builds keep the CLI when it is not on PATH.
const macAppCLI = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"

// Self is this machine on its tailnet.
type Self struct {
	Binary  string   `json:"binary"`
	Running bool     `json:"running"`
	State   string   `json:"state"`
	DNSName string   `json:"dnsName"`
	Host    string   `json:"host"`
	IPs     []string `json:"ips"`
	Login   string   `json:"login"`
	Name    string   `json:"name"`
	Tailnet string   `json:"tailnet"`
	Version string   `json:"version"`
	// Relay is this machine's home DERP region, like "fra": where its relayed packets go.
	Relay string `json:"relay,omitempty"`
}

// Peer is another machine on the tailnet.
type Peer struct {
	Host    string   `json:"host"`
	DNSName string   `json:"dnsName"`
	IPs     []string `json:"ips"`
	OS      string   `json:"os"`
	Online  bool     `json:"online"`
	Login   string   `json:"login"`
	// Path is how packets reach the peer right now (PathDirect, PathDERP, PathPeerRelay or
	// PathIdle), and Via where through: the endpoint, the DERP region or the relay's address.
	Path string `json:"path,omitempty"`
	Via  string `json:"via,omitempty"`
}

// Addr is the peer's first IPv4 tailnet address, or its first address.
func (p Peer) Addr() string {
	for _, ip := range p.IPs {
		if !strings.Contains(ip, ":") {
			return ip
		}
	}
	if len(p.IPs) > 0 {
		return p.IPs[0]
	}
	return ""
}

// Binary finds the tailscale CLI.
func Binary() (string, error) {
	if v := os.Getenv(EnvTailscale()); v != "" {
		return v, nil
	}
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p, nil
	}
	if fi, err := os.Stat(macAppCLI); err == nil && !fi.IsDir() {
		return macAppCLI, nil
	}
	return "", errors.New("tailscale CLI not found: install Tailscale, or set " + EnvTailscale())
}

func run(ctx context.Context, args ...string) ([]byte, error) {
	return runFor(ctx, 8*time.Second, args...)
}

// runFor is run with its own deadline, for the commands that take longer than a status read.
func runFor(ctx context.Context, d time.Duration, args ...string) ([]byte, error) {
	bin, err := Binary()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	// When bin is a wrapper script, killing it leaves its child holding the output pipe:
	// without this, the read would outlast the deadline.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return out, fmt.Errorf("tailscale %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return out, fmt.Errorf("tailscale %s: %v", strings.Join(args, " "), err)
	}
	return out, nil
}

type statusJSON struct {
	Version        string
	BackendState   string
	CurrentTailnet *struct{ Name string }
	Self           *nodeJSON
	User           map[string]struct {
		LoginName   string
		DisplayName string
	}
	Peer map[string]nodeJSON
}

type nodeJSON struct {
	HostName     string
	DNSName      string
	TailscaleIPs []string
	OS           string
	Online       bool
	UserID       int64
	// CurAddr is the direct endpoint in use, "" when there is none. Relay is the node's home
	// DERP region, set whether or not traffic goes through it. PeerRelay is a peer relay's
	// address when one carries the traffic (newer tailscale only).
	CurAddr   string
	Relay     string
	PeerRelay string
	Active    bool
}

// Status reads `tailscale status --json`: this machine and its peers.
func Status(ctx context.Context) (Self, []Peer, error) {
	var s Self
	bin, err := Binary()
	if err != nil {
		return s, nil, err
	}
	out, err := run(ctx, "status", "--json")
	if err != nil && len(out) == 0 {
		return Self{Binary: bin}, nil, err
	}
	s, peers, jerr := parseStatus(out)
	s.Binary = bin
	if jerr != nil {
		if err != nil {
			return s, nil, err
		}
		return s, nil, fmt.Errorf("tailscale status: %v", jerr)
	}
	return s, peers, nil
}

func parseStatus(out []byte) (Self, []Peer, error) {
	var s Self
	var st statusJSON
	if err := json.Unmarshal(out, &st); err != nil {
		return s, nil, err
	}
	s.State = st.BackendState
	s.Running = st.BackendState == "Running"
	s.Version = st.Version
	if st.CurrentTailnet != nil {
		s.Tailnet = plain.Line(st.CurrentTailnet.Name)
	}
	login := func(uid int64) (string, string) {
		u, ok := st.User[strconv.FormatInt(uid, 10)]
		if !ok {
			return "", ""
		}
		return plain.Line(u.LoginName), plain.Line(u.DisplayName)
	}
	if st.Self != nil {
		s.DNSName = plain.Line(strings.TrimSuffix(st.Self.DNSName, "."))
		s.Host = plain.Line(st.Self.HostName)
		s.IPs = st.Self.TailscaleIPs
		s.Login, s.Name = login(st.Self.UserID)
		s.Relay = plain.Line(st.Self.Relay)
	}
	var peers []Peer
	for _, p := range st.Peer {
		l, _ := login(p.UserID)
		path, via := p.path()
		// A device reports its own host name and OS, so a hostile one could put escape
		// sequences in them: they are cleaned here, once, for every place that shows them.
		peers = append(peers, Peer{Host: plain.Line(p.HostName), DNSName: plain.Line(strings.TrimSuffix(p.DNSName, ".")), IPs: p.TailscaleIPs,
			OS: plain.Line(p.OS), Online: p.Online, Login: l, Path: path, Via: plain.Line(via)})
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].Host < peers[j].Host })
	return s, peers, nil
}

// IPv4 is this machine's tailnet IPv4 address, or "".
func (s Self) IPv4() string {
	for _, ip := range s.IPs {
		if !strings.Contains(ip, ":") {
			return ip
		}
	}
	return ""
}

// Identity is who a connection belongs to.
type Identity struct {
	Login string // stable: the reconnect key
	Name  string // display name
	Host  string // their machine
}

// whoisSlots is how many `tailscale whois` may run at once. One takes tens of milliseconds, so
// a few friends joining together wait a moment for a slot, within their handshake's time,
// and a burst of connections cannot start a process each.
var whoisSlots = make(chan struct{}, 4)

// whoisSlot waits for a slot, or until ctx is done.
func whoisSlot(ctx context.Context) (release func(), err error) {
	select {
	case whoisSlots <- struct{}{}:
		return func() { <-whoisSlots }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("tailscale whois: too many at once: %w", ctx.Err())
	}
}

// Whois asks tailscaled who is behind a remote address.
func Whois(ctx context.Context, addr string) (Identity, error) {
	release, err := whoisSlot(ctx)
	if err != nil {
		return Identity{}, err
	}
	out, err := run(ctx, "whois", "--json", addr)
	release()
	if err != nil {
		return Identity{}, err
	}
	return parseWhois(out, addr)
}

// parseWhois reads tailscale whois --json.
func parseWhois(out []byte, addr string) (Identity, error) {
	var w struct {
		Node *struct {
			Name     string
			StableID string
			Hostinfo *struct{ Hostname string }
		}
		UserProfile *struct {
			LoginName   string
			DisplayName string
		}
	}
	if err := json.Unmarshal(out, &w); err != nil {
		return Identity{}, fmt.Errorf("tailscale whois: %v", err)
	}
	var id Identity
	if w.UserProfile != nil {
		id.Login, id.Name = plain.Line(w.UserProfile.LoginName), plain.Line(w.UserProfile.DisplayName)
	}
	node := ""
	if w.Node != nil {
		node = strings.TrimSuffix(w.Node.Name, ".")
		id.Host = strings.SplitN(node, ".", 2)[0]
		if w.Node.Hostinfo != nil && w.Node.Hostinfo.Hostname != "" {
			id.Host = w.Node.Hostinfo.Hostname
		}
		id.Host = plain.Line(id.Host)
		if node == "" {
			node = w.Node.StableID
		}
	}
	if id.Login == "" {
		return id, errors.New("tailscale whois: no user for " + addr)
	}
	// Tagged devices share one login; tell their players apart by machine. By the MagicDNS
	// name the control server gives each node, never by the hostname a machine reports for
	// itself, which two machines can share (two "ubuntu"s) and one can choose so as to take
	// another's seat. The hostname stays what is shown.
	if tagged(id.Login) {
		if node == "" {
			return id, errors.New("tailscale whois: no node name for the tagged device at " + addr)
		}
		id.Login = node + "@" + id.Login
	}
	return id, nil
}

// tagged reports whether login is the one all tagged devices of a tailnet share.
func tagged(login string) bool { return strings.HasPrefix(login, "tagged-devices") }
