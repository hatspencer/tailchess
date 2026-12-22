// Package tool is who the running program is: its binary name, its Go module, its environment
// variable prefix, the repository it updates from and the directories it owns. Every other
// package in the kit reads it instead of a constant, which is what lets the same kit code serve
// any tool without importing it.
//
// Rules it encodes:
//
//   - Only Name is required. Everything else derives from it (EnvPrefix is Name upper-cased with
//     dashes as underscores, Home is "."+Name, the branch is "main"), so a minimal tool sets one
//     field and a tool whose names disagree with each other can still say so.
//   - Every environment variable the tool reads is <PREFIX>_<SUFFIX>, built with Env, so a
//     renamed tool renames all of its variables at once.
//   - Directories follow XDG: configuration under $XDG_CONFIG_HOME (~/.config), cache under
//     $XDG_CACHE_HOME (~/.cache), state under $XDG_STATE_HOME (~/.local/state), each
//     overridable with <PREFIX>_CONFIG_DIR / _CACHE_DIR / _STATE_DIR so a test never touches
//     the real ones.
//   - Set runs first thing in main. Packages that derive values from the identity (the
//     environment variable names in ui and platform, for instance) register with OnSet from
//     their init function and are recomputed when Set runs, so a value read after Set is always
//     the tool's own.
//
// Usage:
//
//	tool.Set(tool.Identity{
//		Name:   "tchess",
//		Module: "tailchess",
//		Origin: "https://github.com/hatspencer/tailchess.git",
//	})
//	tool.Env("NO_ANIM")   // "TCHESS_NO_ANIM"
//	tool.CacheDir()       // ~/.cache/tchess
package tool

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Identity names a tool. Only Name is required; every other field derives from it.
type Identity struct {
	// Name is the binary and the command people type: "tchess".
	Name string
	// Module is the module line of the tool's go.mod, which the installer checks before it
	// trusts a checkout's git metadata, so an update never builds an unrelated repository.
	// Defaults to Name.
	Module string
	// EnvPrefix is the upper-case prefix of every environment variable the tool reads,
	// without the trailing underscore: "TAILCHESS". Defaults to Name upper-cased with dashes as
	// underscores.
	EnvPrefix string
	// Home is the install directory's name under $HOME: ".tchess". Defaults to "."+Name.
	Home string
	// ConfigName is the directory under $XDG_CONFIG_HOME. Defaults to Name. "-" means the
	// tool keeps no configuration directory.
	ConfigName string
	// CacheName is the directory under $XDG_CACHE_HOME that holds the update lock, the
	// update-check snapshot and the background update's log. Defaults to Name.
	CacheName string
	// Origin is the git repository the tool is built from, for instance
	// "https://github.com/hatspencer/tailchess.git". It is the last fallback for where `update` clones
	// from: an override in <PREFIX>_REPO, the origin an install recorded from its checkout
	// (so a fork updates from the fork) and the checkout the binary sits in all come first.
	// Empty means the tool only learns its source from a checkout.
	Origin string
	// Subdir is where the tool lives inside its repository, with its go.mod and build.sh, for
	// a tool that is one directory of a larger repository: "tools/tchess". Empty, the default,
	// is the repository root.
	Subdir string
	// Branch is the repository's default branch: the one an update clones when the install
	// follows no other, and the one the update check asks about. Defaults to "main".
	Branch string
	// Releases is the address of the files of the tool's latest release, for a tool that ships
	// prebuilt binaries: "https://github.com/hatspencer/tailchess/releases/latest/download". The files
	// are the ones `./build.sh dist` writes. Empty, the default, means the tool is always built
	// from source. With it, an install on the default branch downloads the binary instead of
	// building it; a branch (`update -b`) or a commit (`update -c`) is still built from source.
	Releases string
}

// defaultName is the identity before Set runs: a library test, or a tool that forgot to call
// Set, still gets well-formed names.
const defaultName = "tchess"

var (
	mu    sync.RWMutex
	id    = fill(Identity{Name: defaultName})
	hooks []func()
)

// fill derives every empty field from Name.
func fill(i Identity) Identity {
	if i.Name == "" {
		i.Name = defaultName
	}
	if i.Module == "" {
		i.Module = i.Name
	}
	if i.EnvPrefix == "" {
		i.EnvPrefix = strings.ToUpper(strings.ReplaceAll(i.Name, "-", "_"))
	}
	i.EnvPrefix = strings.TrimSuffix(i.EnvPrefix, "_")
	if i.Home == "" {
		i.Home = "." + i.Name
	}
	if i.ConfigName == "" {
		i.ConfigName = i.Name
	}
	if i.CacheName == "" {
		i.CacheName = i.Name
	}
	i.Subdir = strings.Trim(filepath.ToSlash(filepath.Clean("/"+i.Subdir)), "/")
	if i.Branch == "" {
		i.Branch = "main"
	}
	return i
}

// Set makes i the running tool and recomputes everything derived from it. The hooks run
// outside the lock, so a hook may call Get.
func Set(i Identity) {
	mu.Lock()
	id = fill(i)
	hs := append([]func(){}, hooks...)
	mu.Unlock()
	for _, h := range hs {
		h()
	}
}

// OnSet registers f to run every time Set is called. Packages call it from init so that
// values derived from the identity are recomputed when main sets it.
func OnSet(f func()) {
	mu.Lock()
	hooks = append(hooks, f)
	mu.Unlock()
}

// Get is the running tool, with every derived field filled in.
func Get() Identity {
	mu.RLock()
	defer mu.RUnlock()
	return id
}

// Name is the binary name.
func Name() string { return Get().Name }

// Subdir is the tool's directory inside its repository, "" for the root.
func Subdir() string { return Get().Subdir }

// Branch is the repository's default branch.
func Branch() string { return Get().Branch }

// Origin is the repository the identity names, "" when it names none.
func Origin() string { return Get().Origin }

// Releases is the address of the latest release's files, without a trailing slash, or "" for a
// tool that is built from source only. <PREFIX>_RELEASES overrides it, for a mirror.
func Releases() string {
	v := strings.TrimSpace(Getenv("RELEASES"))
	if v == "" {
		v = strings.TrimSpace(Get().Releases)
	}
	return strings.TrimRight(v, "/")
}

// InTree is dir joined with the tool's Subdir: where the tool's own files are in a checkout
// or a clone whose root is dir.
func InTree(dir string) string {
	if s := Subdir(); s != "" {
		return filepath.Join(dir, filepath.FromSlash(s))
	}
	return dir
}

// Env is the name of the tool's environment variable with the given suffix:
// Env("NO_ANIM") is "TCHESS_NO_ANIM".
func Env(suffix string) string { return Get().EnvPrefix + "_" + suffix }

// Getenv reads the tool's environment variable with the given suffix.
func Getenv(suffix string) string { return os.Getenv(Env(suffix)) }

// HasConfig reports whether the tool keeps a configuration directory.
func HasConfig() bool { return Get().ConfigName != "-" }

// ConfigDir is $XDG_CONFIG_HOME/<ConfigName>, overridable with <PREFIX>_CONFIG_DIR, or ""
// when the tool keeps no configuration.
func ConfigDir() string {
	if v := Getenv("CONFIG_DIR"); v != "" {
		return v
	}
	if !HasConfig() {
		return ""
	}
	return filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), Get().ConfigName)
}

// CacheDir is $XDG_CACHE_HOME/<CacheName>, overridable with <PREFIX>_CACHE_DIR.
func CacheDir() string {
	if v := Getenv("CACHE_DIR"); v != "" {
		return v
	}
	return filepath.Join(xdg("XDG_CACHE_HOME", ".cache"), Get().CacheName)
}

// StateDir is where the tool keeps state that is neither configuration nor a disposable cache
// (the interactive shell's history, a record of the last run): $XDG_STATE_HOME/<Name>, else
// ~/.local/state/<Name>, overridable with <PREFIX>_STATE_DIR. State, not cache: deleting a
// cache must be harmless, and losing a history is not, quite.
func StateDir() string {
	if v := Getenv("STATE_DIR"); v != "" {
		return v
	}
	return filepath.Join(xdg("XDG_STATE_HOME", filepath.Join(".local", "state")), Name())
}

// xdg is the XDG base directory in key, or fallback under $HOME. A relative XDG value is
// ignored, as the specification says it must be.
func xdg(key, fallback string) string {
	if v := os.Getenv(key); v != "" && filepath.IsAbs(v) {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fallback
	}
	return filepath.Join(home, fallback)
}
