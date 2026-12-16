package config

import (
	"path/filepath"
	"testing"
)

func TestBoundUsesNearestAncestor(t *testing.T) {
	t.Setenv("TPFN_CONFIG_DIR", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	game := filepath.Join(root, "game")
	if err := c.Bind(root, "prod"); err != nil {
		t.Fatal(err)
	}
	if err := c.Bind(game, "test"); err != nil {
		t.Fatal(err)
	}
	if p, _ := c.Bound(filepath.Join(game, "server", "src")); p != "test" {
		t.Errorf("got %q, want test", p)
	}
	if p, _ := c.Bound(filepath.Join(root, "other")); p != "prod" {
		t.Errorf("got %q, want prod", p)
	}
	c.RemoveProfile("test")
	if p, _ := c.Bound(game); p != "prod" {
		t.Errorf("after removing the profile: got %q, want prod", p)
	}
}

func TestNormalizeHost(t *testing.T) {
	ok := map[string]string{
		"tapfun.co.jp":          "https://tapfun.co.jp",
		"https://tapfun.co.jp/": "https://tapfun.co.jp",
		"http://localhost:3100": "http://localhost:3100",
		"http://127.0.0.1:3100": "http://127.0.0.1:3100",
		"http://[::1]:3100":     "http://[::1]:3100",
		"HTTPS://TapFun.co.jp":  "https://tapfun.co.jp",
	}
	for in, want := range ok {
		if got, err := NormalizeHost(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"http://tapfun.co.jp", "https://tapfun.co.jp/publisher",
		// plain http only for this computer, matched exactly
		"http://localhost.example.com", "http://127.0.0.1.nip.io", "http://localhost@evil.example",
		"https://user:pass@tapfun.co.jp", "https://tapfun.co.jp?x=1", "ftp://tapfun.co.jp"} {
		if _, err := NormalizeHost(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}
