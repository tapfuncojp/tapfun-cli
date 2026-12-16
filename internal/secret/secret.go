// Package secret stores credentials per profile.
//
// It uses the OS keychain (macOS Keychain, Windows Credential Manager, the
// Secret Service on Linux) when one is available, and otherwise a file
// readable only by the user (credentials.json, mode 0600, next to the config).
// TPFN_KEYRING=false forces the file; TPFN_KEYRING=true makes a missing
// keychain an error instead of falling back.
package secret

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tapfuncojp/tapfun-cli/internal/config"
	"github.com/zalando/go-keyring"
)

const service = "tpfn"

// Credentials is everything tpfn keeps secret for one profile.
type Credentials struct {
	// Publisher login (OAuth device flow) or a publisher token.
	AccessToken  string    `json:"accessToken,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt,omitzero"`
	// TokenKind is "oauth" (from tpfn auth login) or "publisher-token" (pasted).
	TokenKind string `json:"tokenKind,omitempty"`

	// App credentials, keyed by app ID, for the Web API and signatures.
	Apps map[string]AppCredentials `json:"apps,omitempty"`
}

// AppCredentials are the values on the Publisher Console's Credentials tab.
type AppCredentials struct {
	Path        string `json:"path,omitempty"`        // the app's path, so --app <path> finds it
	BearerToken string `json:"bearerToken,omitempty"` // <AppID>_<apiKey>
	SigKey      string `json:"sigKey,omitempty"`
}

// Empty reports whether nothing is stored.
func (c *Credentials) Empty() bool {
	return c.AccessToken == "" && c.RefreshToken == "" && len(c.Apps) == 0
}

// Store is where credentials are kept.
type Store interface {
	Get(profile string) (*Credentials, error)
	Set(profile string, c *Credentials) error
	Delete(profile string) error
	// Backend names the storage ("keyring" or the file path) for status output.
	Backend() string
}

// Open returns the store to use.
func Open() (Store, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("TPFN_KEYRING")))
	dir, err := config.Dir()
	if err != nil {
		return nil, err
	}
	file := &fileStore{path: filepath.Join(dir, "credentials.json")}
	if mode == "false" || mode == "0" || mode == "no" {
		return file, nil
	}
	if err := probeKeyring(); err != nil {
		if mode == "true" || mode == "1" || mode == "yes" {
			return nil, fmt.Errorf("OS keychain is not available: %w", err)
		}
		return file, nil
	}
	return &keyringStore{file: file}, nil
}

func probeKeyring() error {
	_, err := keyring.Get(service, "__probe__")
	if err == nil || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

type keyringStore struct{ file *fileStore }

func (k *keyringStore) Backend() string { return "keyring" }

func (k *keyringStore) Get(profile string) (*Credentials, error) {
	s, err := keyring.Get(service, profile)
	if errors.Is(err, keyring.ErrNotFound) {
		// Credentials saved before a keychain became available.
		return k.file.Get(profile)
	}
	if err != nil {
		return nil, err
	}
	c := &Credentials{}
	if err := json.Unmarshal([]byte(s), c); err != nil {
		return nil, fmt.Errorf("stored credentials for %q are corrupt: %w", profile, err)
	}
	return c, nil
}

func (k *keyringStore) Set(profile string, c *Credentials) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := keyring.Set(service, profile, string(b)); err != nil {
		return err
	}
	return k.file.Delete(profile)
}

func (k *keyringStore) Delete(profile string) error {
	err := keyring.Delete(service, profile)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return k.file.Delete(profile)
}

type fileStore struct{ path string }

func (f *fileStore) Backend() string { return f.path }

func (f *fileStore) load() (map[string]*Credentials, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]*Credentials{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]*Credentials{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", f.path, err)
	}
	return m, nil
}

func (f *fileStore) save(m map[string]*Credentials) error {
	if len(m) == 0 {
		err := os.Remove(f.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

func (f *fileStore) Get(profile string) (*Credentials, error) {
	m, err := f.load()
	if err != nil {
		return nil, err
	}
	if c, ok := m[profile]; ok {
		return c, nil
	}
	return &Credentials{}, nil
}

func (f *fileStore) Set(profile string, c *Credentials) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	m[profile] = c
	return f.save(m)
}

func (f *fileStore) Delete(profile string) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	if _, ok := m[profile]; !ok {
		return nil
	}
	delete(m, profile)
	return f.save(m)
}
