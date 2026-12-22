//go:build !darwin && !linux

package secrets

// nativeKeyring is nil where the kit has no keyring backend (Windows, the BSDs): the store
// uses the file fallback alone, and Status says so.
func nativeKeyring(string) Keyring { return nil }
