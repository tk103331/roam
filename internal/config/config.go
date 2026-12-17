// Package config resolves Roam's data directory, token and listen address.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultPort is the server's port when none is given.
const DefaultPort = 4870

// Config is one server environment.
type Config struct {
	Home    string
	Listen  string
	Token   string
	NoAuth  bool
	Version string
	// WebDir, when set, holds the built web client to serve at /.
	WebDir string
	Relay  bool
	// RelayOnly serves the relay, its accounts and the site, and refuses
	// every environment operation: no projects, threads, files, terminals or
	// agent runs. The host relays to environments on other computers instead
	// of offering its own.
	RelayOnly bool
	// NoAgent keeps the environment from running agent tasks: it serves
	// threads, files and the relay, but starts no provider turn.
	NoAgent bool
	// ParentPID is set for a foreground desktop server. A zero value means
	// the server was intentionally started in the background.
	ParentPID int
}

// Env returns a Roam setting, falling back to the original variable name.
func Env(name string) string {
	if value := strings.TrimSpace(os.Getenv("ROAM_" + name)); value != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv("T3GO_" + name))
}

// HomeDir chooses the configured directory or the default for this installation.
func HomeDir() string {
	if dir := Env("HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".roam"
	}
	dir := filepath.Join(home, ".roam")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		legacy := filepath.Join(home, ".t3go")
		if info, err := os.Stat(legacy); err == nil && info.IsDir() {
			return legacy
		}
	}
	return dir
}

// Load resolves the environment's paths and token.
func Load(home, listen string, noAuth bool) (Config, error) {
	if strings.TrimSpace(home) == "" {
		home = HomeDir()
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return Config{}, err
	}
	home = abs
	for _, dir := range []string{home, filepath.Join(home, "worktrees"), filepath.Join(home, "logs"), filepath.Join(home, "uploads")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Config{}, fmt.Errorf("config: create %s: %w", dir, err)
		}
	}
	if listen == "" {
		listen = fmt.Sprintf("127.0.0.1:%d", DefaultPort)
	}
	if noAuth && !isLoopback(listen) {
		return Config{}, errors.New("config: --no-auth needs a loopback listen address")
	}
	token := Env("TOKEN")
	if token == "" {
		token, err = readOrCreateToken(filepath.Join(home, "token"))
		if err != nil {
			return Config{}, err
		}
	}
	return Config{Home: home, Listen: listen, Token: token, NoAuth: noAuth}, nil
}

func isLoopback(listen string) bool {
	host := listen
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		host = listen[:i]
	}
	host = strings.Trim(host, "[]")
	return host == "127.0.0.1" || host == "localhost" || host == "::1" || host == ""
}

func readOrCreateToken(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if token := strings.TrimSpace(string(b)); len(token) >= 20 {
			return token, nil
		}
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("config: token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("config: write token: %w", err)
	}
	return token, nil
}

// TokenPath is where a machine keeps its token.
func TokenPath(home string) string { return filepath.Join(home, "token") }

// UploadsDir is where prompt attachments are stored.
func UploadsDir(home string) string { return filepath.Join(home, "uploads") }

// DBPath is the environment's SQLite file.
func DBPath(home string) string {
	path := filepath.Join(home, "roam.sqlite")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		legacy := filepath.Join(home, "t3go.sqlite")
		if _, err := os.Stat(legacy); err == nil {
			return legacy
		}
	}
	return path
}

// DataDirName is the app's directory name on each platform's data path.
func DataDirName() string {
	if runtime.GOOS == "windows" {
		return "Roam"
	}
	return "roam"
}
