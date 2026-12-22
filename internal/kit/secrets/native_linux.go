package secrets

import "os/exec"

// nativeKeyring is the Secret Service on the session bus.
func nativeKeyring(service string) Keyring {
	return &SecretService{Service: service, Run: ExecRunner, Look: exec.LookPath}
}
