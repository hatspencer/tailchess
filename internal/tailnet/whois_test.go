package tailnet

import (
	"context"
	"testing"
	"time"
)

// Only cap(whoisSlots) whois run at once; one more waits for a slot rather than failing, and
// gives up when its handshake's time is.
func TestWhoisSlots(t *testing.T) {
	var held []func()
	for range cap(whoisSlots) {
		release, err := whoisSlot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, release)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	if _, err := whoisSlot(ctx); err == nil {
		t.Fatal("a whois past the slots ran")
	}
	cancel()
	got := make(chan error, 1)
	go func() {
		release, err := whoisSlot(context.Background())
		if err == nil {
			release()
		}
		got <- err
	}()
	time.Sleep(20 * time.Millisecond)
	held[0]()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("a waiting whois never got the slot let go")
	}
	for _, release := range held[1:] {
		release()
	}
}

// Two tagged machines that both call themselves "ubuntu" are two players: the login is made
// from the MagicDNS name the control server gave each, not the hostname a machine reports.
func TestTaggedDevicesAreToldApartByTheirNodeNotTheirHostname(t *testing.T) {
	whois := func(node string) string {
		return `{"Node":{"Name":"` + node + `","StableID":"n` + node + `","Hostinfo":{"Hostname":"ubuntu"}},` +
			`"UserProfile":{"LoginName":"tagged-devices","DisplayName":"Tagged Devices"}}`
	}
	a, err := parseWhois([]byte(whois("ubuntu.tail1234.ts.net.")), "100.64.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := parseWhois([]byte(whois("ubuntu-1.tail1234.ts.net.")), "100.64.0.2:1")
	if err != nil {
		t.Fatal(err)
	}
	if a.Login == b.Login {
		t.Errorf("two tagged devices share the login %q", a.Login)
	}
	if a.Host != "ubuntu" || b.Host != "ubuntu" {
		t.Errorf("hosts %q %q: the hostname is still what is shown", a.Host, b.Host)
	}
	// A user's own machine keeps the user's login, whatever it is called.
	u, err := parseWhois([]byte(`{"Node":{"Name":"box.tail1234.ts.net."},"UserProfile":{"LoginName":"a@b.c","DisplayName":"A"}}`), "x")
	if err != nil || u.Login != "a@b.c" || u.Host != "box" {
		t.Errorf("user device: %+v %v", u, err)
	}
	if _, err := parseWhois([]byte(`{"UserProfile":{"LoginName":"tagged-devices"}}`), "x"); err == nil {
		t.Error("a tagged device with no node was given a login")
	}
}
