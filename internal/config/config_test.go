package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"tailchess/internal/kit/secrets"
	"tailchess/internal/kit/tool"
)

func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(tool.Env("CONFIG_DIR"), dir)
	t.Setenv(tool.Env("CONFIG_FILE"), "")
	for _, k := range Keys {
		t.Setenv(k.Env(), "")
	}
	return filepath.Join(dir, "config")
}

func TestPrecedenceAndSources(t *testing.T) {
	path := isolate(t)
	if err := os.WriteFile(path, []byte("name=Hi\nbot_level=5\nanimations=off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(tool.Env("BOT_LEVEL"), "7")
	c := Load(path, map[string]string{"animations": "yes"})

	cases := []struct {
		key, value string
		src        Source
	}{
		{"name", "Hi", FromFile},
		{"bot_level", "7", FromEnv},
		{"animations", "on", FromFlag},
		{"autoupdate", "on", FromDefault},
	}
	for _, tc := range cases {
		v := c.Value(tc.key)
		if v.Value != tc.value || v.Source != tc.src {
			t.Errorf("%s = %q from %s, want %q from %s", tc.key, v.Value, v.Source, tc.value, tc.src)
		}
	}
	if c.Int("bot_level") != 7 || c.Bool("animations") != true {
		t.Errorf("typed accessors disagree: %d %v", c.Int("bot_level"), c.Bool("animations"))
	}
}

// A value that does not validate must fall back to the layer below and be reported, never
// silently zero a setting.
func TestInvalidValueKeepsLayerBelow(t *testing.T) {
	path := isolate(t)
	if err := os.WriteFile(path, []byte("bot_level=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(tool.Env("BOT_LEVEL"), "lots")
	c := Load(path, nil)
	if v := c.Value("bot_level"); v.Value != "2" || v.Source != FromFile {
		t.Errorf("bot_level = %q from %s, want 2 from file", v.Value, v.Source)
	}
	if len(c.Problems()) != 1 || !strings.Contains(c.Problems()[0], tool.Env("BOT_LEVEL")) {
		t.Errorf("problems = %v, want one naming the variable", c.Problems())
	}
}

func TestSetPreservesCommentsAndUnknownKeys(t *testing.T) {
	path := isolate(t)
	orig := "# my notes\nfuture_key=keep me\nname=Hi\n\n# trailing\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Set(path, "name", "Good day"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Set(path, "bot-level", "7"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := "# my notes\nfuture_key=keep me\nname=\"Good day\"\n\n# trailing\nbot_level=7\n"
	if string(data) != want {
		t.Errorf("file =\n%s\nwant\n%s", data, want)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", st.Mode().Perm())
		}
	}
	if c := Load(path, nil); c.Get("name") != "Good day" {
		t.Errorf("round trip name = %q", c.Get("name"))
	}
	if _, err := Unset(path, "name"); err != nil {
		t.Fatal(err)
	}
	if c := Load(path, nil); c.Value("name").Source != FromDefault {
		t.Errorf("after unset name comes from %s", c.Value("name").Source)
	}
}

func TestSetRejects(t *testing.T) {
	path := isolate(t)
	for _, tc := range [][2]string{
		{"nope", "x"},
		{"bot_level", "0"},
		{"animations", "maybe"},
		{"name", "two\nlines"},
	} {
		if _, _, err := Set(path, tc[0], tc[1]); err == nil {
			t.Errorf("Set(%q, %q) succeeded", tc[0], tc[1])
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a rejected set created the file")
	}
}

// withSecretKey adds a secret key for one test: the tool has none of its own, and the handling
// of one must hold for the day it gets one.
func withSecretKey(t *testing.T) {
	t.Helper()
	old := Keys
	Keys = append(append([]Key(nil), old...), Key{Name: "api_token", Type: String, Secret: true, Help: "A test secret"})
	t.Cleanup(func() { Keys = old })
}

func TestDisplayMasksSecrets(t *testing.T) {
	withSecretKey(t)
	k, _ := Lookup("api_token")
	if got := Display(Value{Key: k, Value: "abcdef"}); strings.Contains(got, "abc") {
		t.Errorf("secret displayed as %q", got)
	}
	if got := Display(Value{Key: k}); got != "(unset)" {
		t.Errorf("unset secret displayed as %q", got)
	}
}

func TestEveryKeyIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range Keys {
		if k.Name == "" || k.Help == "" || k.Type == "" {
			t.Errorf("key %+v is missing a name, help or type", k)
		}
		if seen[k.Name] {
			t.Errorf("duplicate key %s", k.Name)
		}
		seen[k.Name] = true
		if _, err := k.Check(k.Default); err != nil {
			t.Errorf("%s: default %q does not validate: %v", k.Name, k.Default, err)
		}
	}
}

func TestSecretsResolveFromTheStoreNeverTheFile(t *testing.T) {
	withSecretKey(t)
	path := isolate(t)
	store := secrets.NewMemory()
	old := OpenSecrets
	OpenSecrets = func() secrets.Store { return store }
	t.Cleanup(func() { OpenSecrets = old })

	if err := os.WriteFile(path, []byte("api_token=from-the-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Load(path, nil)
	if v := c.Value("api_token"); v.Value != "" {
		t.Errorf("a secret was read from the file: %+v", v)
	}
	if p := c.Problems(); len(p) != 1 || !strings.Contains(p[0], "not read for secrets") {
		t.Errorf("a secret in the file is not reported: %v", p)
	}

	k, _ := Lookup("api_token")
	if _, err := SetSecret(k, "stored-value-123456"); err != nil {
		t.Fatal(err)
	}
	if v := Load(path, nil).Value("api_token"); v.Value != "stored-value-123456" || v.Source != FromStore {
		t.Errorf("store value not resolved: %+v", v)
	}
	t.Setenv(k.Env(), "from-the-env")
	if v := Load(path, nil).Value("api_token"); v.Value != "from-the-env" || v.Source != FromEnv {
		t.Errorf("the environment does not win over the store: %+v", v)
	}
	if _, _, err := Set(path, "api_token", "x"); err == nil {
		t.Error("config.Set wrote a secret to the file")
	}
	if err := UnsetSecret(k); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(k.StoreName()); err == nil {
		t.Error("UnsetSecret left the value in the store")
	}
}

func TestFPS(t *testing.T) {
	for v, want := range map[string]int{"": 0, "auto": 0, "20": 20, "60": 0} {
		if got := Load("", map[string]string{"fps": v}).FPS(); got != want {
			t.Errorf("fps %q gives %d, want %d", v, got, want)
		}
	}
}
