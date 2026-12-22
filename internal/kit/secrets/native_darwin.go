package secrets

import "os/exec"

// nativeKeyring is the login keychain.
func nativeKeyring(service string) Keyring {
	return &Keychain{Service: service, Run: ExecRunner, Look: exec.LookPath}
}
