package tool

import (
	"path/filepath"
	"testing"
)

// restore puts the default identity back after a test that called Set.
func restore(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { Set(Identity{}) })
}

func TestEverythingDerivesFromName(t *testing.T) {
	restore(t)
	Set(Identity{Name: "my-tool"})
	got := Get()
	want := Identity{Name: "my-tool", Module: "my-tool", EnvPrefix: "MY_TOOL", Home: ".my-tool",
		ConfigName: "my-tool", CacheName: "my-tool", Branch: "main"}
	if got != want {
		t.Fatalf("Get() = %+v, want %+v", got, want)
	}
	if Env("NO_ANIM") != "MY_TOOL_NO_ANIM" {
		t.Errorf("Env = %q", Env("NO_ANIM"))
	}
}

func TestAnEmptyIdentityStillHasNames(t *testing.T) {
	restore(t)
	Set(Identity{})
	if Name() != defaultName || Env("X") != "TCHESS_X" {
		t.Errorf("Name %q, Env %q", Name(), Env("X"))
	}
}

func TestExplicitFieldsWinAndThePrefixLosesItsUnderscore(t *testing.T) {
	restore(t)
	Set(Identity{Name: "mt", EnvPrefix: "TCHESS_", Origin: "https://github.com/hatspencer/tailchess.git",
		Subdir: "./tools//mt/", Branch: "trunk"})
	if Env("REPO") != "TCHESS_REPO" {
		t.Errorf("Env = %q", Env("REPO"))
	}
	if Origin() != "https://github.com/hatspencer/tailchess.git" || Branch() != "trunk" {
		t.Errorf("Origin %q, Branch %q", Origin(), Branch())
	}
	if Subdir() != "tools/mt" {
		t.Errorf("Subdir = %q, want it cleaned", Subdir())
	}
	if InTree("/r") != filepath.Join("/r", "tools", "mt") {
		t.Errorf("InTree = %q", InTree("/r"))
	}
}

func TestOnSetHooksRecomputeDerivedValues(t *testing.T) {
	restore(t)
	derived := Env("NO_BANNER")
	OnSet(func() { derived = Env("NO_BANNER") })
	Set(Identity{Name: "other"})
	if derived != "OTHER_NO_BANNER" {
		t.Errorf("hook saw %q", derived)
	}
}

func TestDirectoriesFollowXDGAndTheOverrides(t *testing.T) {
	restore(t)
	Set(Identity{Name: "tchess"})
	home, cfg, cache := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TCHESS_CONFIG_DIR", "")
	t.Setenv("TCHESS_CACHE_DIR", "")

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if ConfigDir() != filepath.Join(home, ".config", "tchess") || CacheDir() != filepath.Join(home, ".cache", "tchess") {
		t.Errorf("defaults: %q %q", ConfigDir(), CacheDir())
	}

	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_CACHE_HOME", cache)
	if ConfigDir() != filepath.Join(cfg, "tchess") || CacheDir() != filepath.Join(cache, "tchess") {
		t.Errorf("XDG: %q %q", ConfigDir(), CacheDir())
	}

	t.Setenv("XDG_CACHE_HOME", "relative/path")
	if CacheDir() != filepath.Join(home, ".cache", "tchess") {
		t.Errorf("a relative XDG_CACHE_HOME was used: %q", CacheDir())
	}

	t.Setenv("TCHESS_CONFIG_DIR", "/elsewhere/cfg")
	t.Setenv("TCHESS_CACHE_DIR", "/elsewhere/cache")
	if ConfigDir() != "/elsewhere/cfg" || CacheDir() != "/elsewhere/cache" {
		t.Errorf("overrides: %q %q", ConfigDir(), CacheDir())
	}
}

func TestNoConfigDirectory(t *testing.T) {
	restore(t)
	Set(Identity{Name: "tchess", ConfigName: "-"})
	t.Setenv("TCHESS_CONFIG_DIR", "")
	if HasConfig() || ConfigDir() != "" {
		t.Errorf("HasConfig %v, ConfigDir %q", HasConfig(), ConfigDir())
	}
}
