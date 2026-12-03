// Package config keeps what the CLI remembers: the host, the connected site and its
// environment (config.json), and the login's token (the OS keychain, or a file).
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

// DefaultHost is Protolith itself.
const DefaultHost = "https://protolith.systems"

// service is the keychain entry's name; its account is the host.
const service = "protolith"

// Config is the connection: one for the machine.
type Config struct {
	Host        string `json:"host"`
	Site        string `json:"site,omitempty"`
	Environment string `json:"environment,omitempty"`
}

// Dir is where the CLI keeps its files: $XDG_CONFIG_HOME/protolith, else
// ~/.config/protolith.
func Dir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "protolith"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "protolith"), nil
}

// Load reads the config; without one, the default host and no site.
func Load() (Config, error) {
	config := Config{Host: DefaultHost, Environment: "production"}
	dir, err := Dir()
	if err != nil {
		return config, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return config, nil
	} else if err != nil {
		return config, err
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, err
	}
	if config.Host == "" {
		config.Host = DefaultHost
	}
	if config.Environment == "" {
		config.Environment = "production"
	}
	return config, nil
}

// Save writes the config.
func Save(config Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.json"), append(data, '\n'), 0o600)
}

// SaveToken keeps the host's token in the keychain, or where there is none (a server
// without a Secret Service), in credentials.json, mode 600. It says which.
func SaveToken(host, token string) (string, error) {
	if keyring.Set(service, host, token) == nil {
		// One place only: a file left from before would outlive a logout.
		_ = deleteFileToken(host)
		return "the keychain", nil
	}
	path, err := saveFileToken(host, token)
	return path, err
}

// Token is the host's token, or "" when the CLI isn't logged in there.
func Token(host string) (string, error) {
	if token, err := keyring.Get(service, host); err == nil {
		return token, nil
	}
	tokens, err := fileTokens()
	if err != nil {
		return "", err
	}
	return tokens[host], nil
}

// DeleteToken forgets the host's token, wherever it is.
func DeleteToken(host string) error {
	// Not in the keychain, or no keychain here: then the file is all there is.
	_ = keyring.Delete(service, host)
	return deleteFileToken(host)
}

func credentialsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

func fileTokens() (map[string]string, error) {
	tokens := map[string]string{}
	path, err := credentialsPath()
	if err != nil {
		return tokens, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return tokens, nil
	} else if err != nil {
		return tokens, err
	}
	return tokens, json.Unmarshal(data, &tokens)
}

func writeFileTokens(tokens map[string]string) (string, error) {
	path, err := credentialsPath()
	if err != nil {
		return "", err
	}
	if len(tokens) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return path, err
		}
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return path, err
	}
	data, err := json.MarshalIndent(tokens, "", "  ")
	if err != nil {
		return path, err
	}
	return path, os.WriteFile(path, append(data, '\n'), 0o600)
}

func saveFileToken(host, token string) (string, error) {
	tokens, err := fileTokens()
	if err != nil {
		return "", err
	}
	tokens[host] = token
	return writeFileTokens(tokens)
}

func deleteFileToken(host string) error {
	tokens, err := fileTokens()
	if err != nil {
		return err
	}
	if _, ok := tokens[host]; !ok {
		return nil
	}
	delete(tokens, host)
	_, err = writeFileTokens(tokens)
	return err
}
