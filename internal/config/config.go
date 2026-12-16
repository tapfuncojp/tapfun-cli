// Package config stores tpfn's settings: named profiles and the directories
// bound to them. Secrets are not kept here; see package secret.
//
// The file is $XDG_CONFIG_HOME/tpfn/config.json (or the OS equivalent), or the
// directory named by TPFN_CONFIG_DIR.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// DefaultProfile is the profile used when nothing else selects one.
const DefaultProfile = "default"

// Profile is a named set of settings. The credentials that belong to it live
// in the secret store under the same name.
type Profile struct {
	// Host is the TapFun origin, e.g. https://tapfun.co.jp. Empty means production.
	Host string `json:"host,omitempty"`
	// Email of the publisher account that logged in (for display only).
	Email string `json:"email,omitempty"`
	// App is the default app ID for app-scoped commands.
	App string `json:"app,omitempty"`
}

// Config is the whole config file.
type Config struct {
	DefaultProfile string              `json:"defaultProfile,omitempty"`
	Profiles       map[string]*Profile `json:"profiles"`
	// Bindings maps an absolute directory to a profile name. The nearest
	// binding at or above the working directory wins.
	Bindings map[string]string `json:"bindings,omitempty"`

	path string
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidName reports whether name can be used as a profile name.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Dir returns the directory that holds config.json (and, when the OS keyring
// is not used, credentials.json).
func Dir() (string, error) {
	if d := os.Getenv("TPFN_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tpfn"), nil
}

// Load reads the config file. A missing file is an empty config.
func Load() (*Config, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	c := &Config{path: filepath.Join(dir, "config.json")}
	b, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		c.Profiles = map[string]*Profile{}
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", c.path, err)
	}
	if c.Profiles == nil {
		c.Profiles = map[string]*Profile{}
	}
	return c, nil
}

// Path is where the config file lives.
func (c *Config) Path() string { return c.path }

// Save writes the config file atomically.
func (c *Config) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Default returns the name of the default profile.
func (c *Config) Default() string {
	if c.DefaultProfile != "" {
		return c.DefaultProfile
	}
	return DefaultProfile
}

// Names returns the profile names, sorted.
func (c *Config) Names() []string {
	names := make([]string, 0, len(c.Profiles))
	for n := range c.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Bind binds dir to profile.
func (c *Config) Bind(dir, profile string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if c.Bindings == nil {
		c.Bindings = map[string]string{}
	}
	c.Bindings[filepath.Clean(abs)] = profile
	return nil
}

// Unbind removes the binding of dir. It reports whether there was one.
func (c *Config) Unbind(dir string) (bool, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	abs = filepath.Clean(abs)
	_, ok := c.Bindings[abs]
	delete(c.Bindings, abs)
	return ok, nil
}

// Bound returns the profile bound to dir or its nearest ancestor, and the
// directory the binding is on.
func (c *Config) Bound(dir string) (profile, boundDir string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", ""
	}
	for d := filepath.Clean(abs); ; d = filepath.Dir(d) {
		if p, ok := c.Bindings[d]; ok {
			return p, d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", ""
		}
	}
}

// RemoveProfile deletes a profile and every binding that points to it.
func (c *Config) RemoveProfile(name string) {
	delete(c.Profiles, name)
	for d, p := range c.Bindings {
		if p == name {
			delete(c.Bindings, d)
		}
	}
	if c.DefaultProfile == name {
		c.DefaultProfile = ""
	}
}

// NormalizeHost turns "tapfun.co.jp" or "https://tapfun.co.jp/" into
// "https://tapfun.co.jp". Plain http is allowed only for this computer
// (localhost, 127.0.0.1, ::1), matched exactly.
func NormalizeHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	if h == "" {
		return "", nil
	}
	if !strings.Contains(h, "://") {
		h = "https://" + h
	}
	u, err := url.Parse(strings.TrimRight(h, "/"))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("not a host: %s", h)
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("host must be an origin without a path: %s", h)
	}
	switch u.Scheme {
	case "https":
	case "http":
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
		default:
			return "", fmt.Errorf("host must use https: %s", h)
		}
	default:
		return "", fmt.Errorf("host must use https: %s", h)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
