//go:build !linux && !darwin

package pty

import (
	"errors"
	"os"
)

// ErrUnsupported means this platform has no pseudo-terminal implementation here.
//
// The kit targets macOS and Linux. This file exists so the tree still compiles if a
// cross-compiler is pointed at something else: callers already have to handle allocation
// failure by falling back to a pipe, so an unsupported platform simply takes that same
// path rather than failing to build.
var ErrUnsupported = errors.New("pseudo-terminals are not supported on this platform")

func open() (master, slave *os.File, err error) { return nil, nil, ErrUnsupported }

func setSize(f *os.File, size Size) error { return ErrUnsupported }
