// Package agent detects whether tpfn is being run by an AI coding agent.
//
// The result is sent to TapFun in the User-Agent header so that server logs can
// tell agent traffic from human traffic. It never changes what a command does.
package agent

import (
	"os"
	"strings"
)

// Harness is the detected agent harness.
type Harness struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type rule struct {
	id, name string
	match    func(getenv func(string) string) bool
}

func set(getenv func(string) string, key string) bool {
	v := strings.ToLower(strings.TrimSpace(getenv(key)))
	return v != "" && v != "0" && v != "false" && v != "no" && v != "off"
}

func eq(getenv func(string) string, key, want string) bool {
	return getenv(key) == want
}

var rules = []rule{
	{"claude-code", "Claude Code", func(g func(string) string) bool { return eq(g, "CLAUDECODE", "1") }},
	{"codex", "OpenAI Codex", func(g func(string) string) bool { return set(g, "CODEX_THREAD_ID") }},
	{"cursor-agent", "Cursor Agent", func(g func(string) string) bool { return eq(g, "CURSOR_AGENT", "1") }},
	{"gemini-cli", "Gemini CLI", func(g func(string) string) bool { return eq(g, "GEMINI_CLI", "1") }},
	{"opencode", "OpenCode", func(g func(string) string) bool { return eq(g, "OPENCODE", "1") }},
	{"amp", "Amp", func(g func(string) string) bool { return set(g, "AMP_CURRENT_THREAD_ID") }},
	{"copilot", "GitHub Copilot", func(g func(string) string) bool {
		return eq(g, "COPILOT_AGENT", "1") || eq(g, "AI_AGENT", "github_copilot_vscode_agent")
	}},
	{"auggie", "Auggie", func(g func(string) string) bool { return eq(g, "AUGMENT_AGENT", "1") }},
	{"qwen-code", "Qwen Code", func(g func(string) string) bool { return set(g, "QWEN_CODE_SESSION_ID") }},
	{"warp", "Warp", func(g func(string) string) bool { return set(g, "OZ_RUN_ID") }},
}

// Detect returns the first matching harness, or nil when no agent is detected.
// AI_AGENT=<name> is honored for agents that are not listed here.
func Detect() *Harness { return detect(os.Getenv) }

func detect(getenv func(string) string) *Harness {
	for _, r := range rules {
		if r.match(getenv) {
			return &Harness{ID: r.id, Name: r.name}
		}
	}
	if v := strings.TrimSpace(getenv("AI_AGENT")); v != "" {
		return &Harness{ID: sanitize(v), Name: v}
	}
	return nil
}

// sanitize keeps an identifier safe to put in a header.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	return b.String()
}
