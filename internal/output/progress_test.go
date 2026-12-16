package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Outside a terminal: a line when the status changes and a line every Every
// while it does not, so that a long wait does not look stuck.
func TestProgressRepeatsOutsideATerminal(t *testing.T) {
	var buf syncBuffer
	p := &Printer{Err: &buf}
	pr := p.Progress("create")
	pr.Every = 30 * time.Millisecond
	pr.Hint = "usually up to 30 minutes"
	pr.Set("Creating")
	pr.Set("Creating")
	time.Sleep(100 * time.Millisecond)
	pr.Done("Normal")
	out := buf.String()
	if strings.Count(out, "  Creating (") != 1 {
		t.Fatalf("status line once: %q", out)
	}
	if strings.Count(out, "  still Creating (") < 2 || !strings.Contains(out, ", usually up to 30 minutes") {
		t.Fatalf("repeated lines: %q", out)
	}
	if !strings.HasSuffix(out, ")\n") || !strings.Contains(out, "  Normal (") || strings.Contains(out, "\r") {
		t.Fatalf("end: %q", out)
	}
}

func TestProgressQuiet(t *testing.T) {
	var buf syncBuffer
	pr := (&Printer{Err: &buf, Quiet: true}).Progress("create")
	pr.Every = 10 * time.Millisecond
	pr.Set("Creating")
	time.Sleep(30 * time.Millisecond)
	pr.Done("Normal")
	if buf.String() != "" {
		t.Fatalf("quiet printed %q", buf.String())
	}
}

// --progress json: notices, warnings and progress are one JSON object per line.
func TestJSONEvents(t *testing.T) {
	var buf syncBuffer
	p := &Printer{Err: &buf, JSONEvents: true}
	p.Notice("Uploading %s...", "MyGame.zip")
	p.Warn("odd %d", 1)
	pr := p.Progress("create")
	pr.Every = 20 * time.Millisecond
	pr.Hint = "usually done within 30 minutes"
	pr.Set("Creating")
	time.Sleep(50 * time.Millisecond)
	pr.Done("Normal")
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		events = append(events, ev)
	}
	if events[0]["event"] != "notice" || events[0]["message"] != "Uploading MyGame.zip..." || events[1]["event"] != "warning" {
		t.Fatalf("notice/warning: %v", events[:2])
	}
	if events[2]["event"] != "progress" || events[2]["phase"] != "create" || events[2]["status"] != "Creating" {
		t.Fatalf("first progress: %v", events[2])
	}
	if events[3]["still"] != true || events[3]["hint"] != "usually done within 30 minutes" {
		t.Fatalf("repeated progress: %v", events[3])
	}
	last := events[len(events)-1]
	if last["status"] != "Normal" || last["done"] != true {
		t.Fatalf("last: %v", last)
	}
}
