package agent

import "testing"

func TestDetect(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if h := detect(env(map[string]string{"CLAUDECODE": "1"})); h == nil || h.ID != "claude-code" {
		t.Errorf("claude code: %v", h)
	}
	if h := detect(env(map[string]string{"AI_AGENT": "My Agent/2"})); h == nil || h.ID != "my-agent-2" {
		t.Errorf("AI_AGENT: %v", h)
	}
	if h := detect(env(map[string]string{"CODEX_THREAD_ID": "0"})); h != nil {
		t.Errorf("a falsy value is not a match: %v", h)
	}
	if h := detect(env(nil)); h != nil {
		t.Errorf("no agent: %v", h)
	}
}
