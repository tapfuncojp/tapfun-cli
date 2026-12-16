package output

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"golang.org/x/term"
)

// Progress shows a long wait on stderr so that it does not look stuck.
//
// In a terminal it keeps one line up to date ("  Creating… 3m20s"). Elsewhere
// (CI, agents, a log file) rewriting a line would garble the log, so it prints
// a line when the status changes and a line every Every while it does not.
// With the JSON progress format (--progress json) every line is a JSON event:
// {"event":"progress","phase":"create","status":"Creating","elapsedSeconds":200}.
// Nothing is printed when the printer is quiet.
type Progress struct {
	p     *Printer
	phase string
	tty   bool
	start time.Time
	// Every is how often a line is repeated outside a terminal.
	Every time.Duration
	// Hint is added to the repeated lines, e.g. "usually up to 30 minutes".
	Hint string

	mu      sync.Mutex
	started bool
	status  string
	stop    chan struct{}
	done    sync.WaitGroup
}

// Progress starts showing a wait. phase names it in JSON events ("upload",
// "create", "transfer"). Call Set with the current status and Done at the end.
func (p *Printer) Progress(phase string) *Progress {
	return &Progress{
		p:     p,
		phase: phase,
		tty:   !p.JSONEvents && p.Err == os.Stderr && term.IsTerminal(int(os.Stderr.Fd())),
		start: time.Now(),
		Every: time.Minute,
		stop:  make(chan struct{}),
	}
}

func (pr *Progress) elapsed() time.Duration {
	return time.Since(pr.start).Round(time.Second)
}

// event writes a JSON progress event. mu must be held.
func (pr *Progress) event(still, done bool) {
	ev := map[string]any{"event": "progress", "phase": pr.phase, "status": pr.status, "elapsedSeconds": int(pr.elapsed().Seconds())}
	if still {
		ev["still"] = true
		if pr.Hint != "" {
			ev["hint"] = pr.Hint
		}
	}
	if done {
		ev["done"] = true
	}
	b, _ := json.Marshal(ev)
	fmt.Fprintln(pr.p.Err, string(b))
}

// Set records the current status (e.g. "Creating" or "42%") and shows it.
func (pr *Progress) Set(status string) {
	if pr.p.Quiet {
		return
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	changed := status != pr.status
	pr.status = status
	if !pr.started {
		pr.started = true
		pr.done.Add(1)
		go pr.tick()
	}
	switch {
	case pr.tty:
		pr.redraw()
	case !changed:
	case pr.p.JSONEvents:
		pr.event(false, false)
	default:
		fmt.Fprintf(pr.p.Err, "  %s (%s)\n", status, pr.elapsed())
	}
}

// redraw rewrites the terminal line. mu must be held.
func (pr *Progress) redraw() {
	fmt.Fprintf(pr.p.Err, "\r\033[K  %s… %s", pr.status, pr.elapsed())
}

func (pr *Progress) tick() {
	defer pr.done.Done()
	every := time.Second
	if !pr.tty {
		every = pr.Every
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-pr.stop:
			return
		case <-t.C:
			pr.mu.Lock()
			switch {
			case pr.tty:
				pr.redraw()
			case pr.p.JSONEvents:
				pr.event(true, false)
			default:
				line := fmt.Sprintf("  still %s (%s)", pr.status, pr.elapsed())
				if pr.Hint != "" {
					line += ", " + pr.Hint
				}
				fmt.Fprintln(pr.p.Err, line)
			}
			pr.mu.Unlock()
		}
	}
}

// Done stops the display. In a terminal the last line is kept, with the
// final status and time.
func (pr *Progress) Done(status string) {
	if pr.p.Quiet {
		return
	}
	pr.mu.Lock()
	started := pr.started
	pr.mu.Unlock()
	if started {
		close(pr.stop)
		pr.done.Wait()
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	changed := status != pr.status
	pr.status = status
	switch {
	case pr.tty:
		fmt.Fprintf(pr.p.Err, "\r\033[K  %s (%s)\n", status, pr.elapsed())
	case pr.p.JSONEvents:
		pr.event(false, true)
	case changed:
		fmt.Fprintf(pr.p.Err, "  %s (%s)\n", status, pr.elapsed())
	}
}
