package secrets

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
)

// Keychain is the macOS login keychain through /usr/bin/security, which ships with every
// Mac, so the build needs no cgo. Items are generic passwords with service <Service> and
// account <name>.
//
// An item /usr/bin/security created is on its own access list, so reading it back from an
// unlocked keychain raises no "allow access" dialog. Over SSH a locked keychain answers
// "User interaction is not allowed" instead of prompting, which the store treats as
// unavailable. In a desktop session a locked keychain can still raise its unlock dialog: the
// store's timeout bounds that and kills the helper.
//
// Values are written through `security -i`, which reads its command from stdin, so the value
// is never in the process table; they are stored base64-encoded behind a prefix so a value
// with newlines or quotes survives the command parser, and a value written by anything else
// is read back as is.
type Keychain struct {
	// Service is the keychain service name: the tool's name.
	Service string
	Run     Runner
	Look    LookPath
}

const (
	securityBin = "/usr/bin/security"
	// keychainEncoded marks a value this store encoded.
	keychainEncoded = "secrets-base64:"
	// errSecItemNotFound is security's exit status for a missing item.
	errSecItemNotFound = 44
)

// Name is BackendKeychain.
func (k *Keychain) Name() string { return BackendKeychain }

// Probe answers nil when /usr/bin/security is there and has a default keychain. Neither
// check touches an item, so neither prompts; whether the keychain is locked is learned on
// the first read.
func (k *Keychain) Probe(ctx context.Context) error {
	if _, err := k.Look(securityBin); err != nil {
		return fmt.Errorf("%w: %s is missing", ErrUnavailable, securityBin)
	}
	r, err := k.Run(ctx, nil, securityBin, "default-keychain")
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return helperErr("security", r)
	}
	return nil
}

// Get reads name with find-generic-password -w.
func (k *Keychain) Get(ctx context.Context, name string) (string, error) {
	r, err := k.Run(ctx, nil, securityBin, "find-generic-password", "-s", k.Service, "-a", name, "-w")
	if err != nil {
		return "", err
	}
	switch r.Code {
	case 0:
	case errSecItemNotFound:
		return "", ErrNotFound
	default:
		return "", helperErr("security", r)
	}
	v := strings.TrimSuffix(string(r.Stdout), "\n")
	if enc, ok := strings.CutPrefix(v, keychainEncoded); ok {
		b, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return "", fmt.Errorf("%s: the stored value is damaged", name)
		}
		return string(b), nil
	}
	if v == "" {
		return "", ErrNotFound
	}
	return v, nil
}

// Set writes name with add-generic-password -U (update if present), the command on stdin.
// Service and name are safe inside single quotes: ValidName and the tool name allow no quote
// or space, and the encoded value is base64.
func (k *Keychain) Set(ctx context.Context, name, value string) error {
	if strings.ContainsAny(k.Service, "' \n") {
		return fmt.Errorf("%w: service name %q cannot be quoted", ErrUnavailable, k.Service)
	}
	cmd := fmt.Sprintf("add-generic-password -U -s '%s' -a '%s' -l '%s' -w '%s%s'\n",
		k.Service, name, k.Service, keychainEncoded, base64.StdEncoding.EncodeToString([]byte(value)))
	r, err := k.Run(ctx, []byte(cmd), securityBin, "-i")
	if err != nil {
		return err
	}
	// security -i exits 0 even when the command inside failed, and says so on stderr.
	if r.Code != 0 || len(strings.TrimSpace(string(r.Stderr))) > 0 {
		return helperErr("security", r)
	}
	return nil
}

// Delete removes name with delete-generic-password.
func (k *Keychain) Delete(ctx context.Context, name string) error {
	r, err := k.Run(ctx, nil, securityBin, "delete-generic-password", "-s", k.Service, "-a", name)
	if err != nil {
		return err
	}
	switch r.Code {
	case 0:
		return nil
	case errSecItemNotFound:
		return ErrNotFound
	}
	return helperErr("security", r)
}
