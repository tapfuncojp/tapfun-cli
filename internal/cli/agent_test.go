package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentSetup(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "AGENTS.md")
	if _, code, _ := runTpfn(t, nil, "agent", "setup", "--file", file); code != 0 {
		t.Fatalf("create: exit %d", code)
	}
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), "tpfn cli search") {
		t.Fatalf("written %q", b)
	}
	// the rest of the file stays; the section is replaced, not added twice
	_ = os.WriteFile(file, []byte("# Project\n\nOur rules.\n\n"+strings.Replace(string(b), "Use the", "OLD Use the", 1)+"\nMore rules.\n"), 0o644)
	out, code, _ := runTpfn(t, nil, "agent", "setup", "--file", file)
	b, _ = os.ReadFile(file)
	s := string(b)
	if code != 0 || !strings.Contains(out, `"updated"`) || strings.Contains(s, "OLD") || strings.Count(s, "tpfn:begin") != 1 ||
		!strings.HasPrefix(s, "# Project\n\nOur rules.\n\n") || !strings.HasSuffix(s, "\nMore rules.\n") {
		t.Fatalf("update: exit %d, %q, file %q", code, out, s)
	}
	if out, _, _ := runTpfn(t, nil, "agent", "setup", "--file", file); !strings.Contains(out, `"unchanged"`) {
		t.Fatalf("again: %q", out)
	}
	// appended to a file without the section
	other := filepath.Join(dir, "CLAUDE.md")
	_ = os.WriteFile(other, []byte("# Claude"), 0o644)
	if out, _, _ := runTpfn(t, nil, "agent", "setup", "--file", other); !strings.Contains(out, `"added"`) {
		t.Fatalf("append: %q", out)
	}
	if b, _ := os.ReadFile(other); !strings.HasPrefix(string(b), "# Claude\n\n<!-- tpfn:begin") {
		t.Fatalf("appended %q", b)
	}
	if out, _, _ := runTpfn(t, nil, "agent", "setup", "--print"); !strings.HasPrefix(out, "<!-- tpfn:begin") {
		t.Fatalf("print: %q", out)
	}
}
