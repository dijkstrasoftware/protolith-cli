package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestConfigIsTheDefaultUntilSaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	cfg, err := Load()
	if err != nil || cfg != (Config{Host: DefaultHost, Environment: "production"}) {
		t.Fatalf("Load = %+v, %v", cfg, err)
	}

	want := Config{Host: "http://localhost:4000", Site: "shop", Environment: "development"}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(); got != want {
		t.Fatalf("Load = %+v, want %+v", got, want)
	}
}

func TestTokenInTheKeychain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	keyring.MockInit()

	where, err := SaveToken("https://protolith.systems", "plc_k")
	if err != nil || where != "the keychain" {
		t.Fatalf("SaveToken = %q, %v", where, err)
	}
	if token, _ := Token("https://protolith.systems"); token != "plc_k" {
		t.Fatalf("Token = %q", token)
	}
	if token, _ := Token("http://localhost:4000"); token != "" {
		t.Fatalf("another host's Token = %q", token)
	}

	DeleteToken("https://protolith.systems")
	if token, _ := Token("https://protolith.systems"); token != "" {
		t.Fatalf("Token after DeleteToken = %q", token)
	}
}

func TestTokenInAFileWithoutAKeychain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	keyring.MockInitWithError(errors.New("no Secret Service"))

	where, err := SaveToken("https://protolith.systems", "plc_f")
	path := filepath.Join(dir, "protolith", "credentials.json")
	if err != nil || where != path {
		t.Fatalf("SaveToken = %q, %v", where, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 600", info.Mode().Perm())
	}
	if token, _ := Token("https://protolith.systems"); token != "plc_f" {
		t.Fatalf("Token = %q", token)
	}

	DeleteToken("https://protolith.systems")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("credentials.json still there: %v", err)
	}
}
