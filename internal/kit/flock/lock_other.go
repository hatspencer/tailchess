//go:build !unix

package flock

import "os"

// The kit targets macOS and Linux; elsewhere the lock is advisory only and always granted,
// which keeps the code building.

func lockFile(*os.File, bool) error { return nil }

func unlockFile(*os.File) error { return nil }
