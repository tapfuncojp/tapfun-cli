// Package output writes command results and errors in the shape tpfn promises
// to agents and scripts:
//
//   - results are JSON on stdout, nothing else goes to stdout
//   - progress, notices and prompts go to stderr
//   - errors are a single JSON object on stderr and a non-zero exit code
package output

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Exit codes. They are part of the CLI contract: do not renumber.
const (
	ExitOK        = 0
	ExitError     = 1 // unexpected failure
	ExitUsage     = 2 // bad flags or arguments
	ExitAuth      = 3 // not logged in, token expired or rejected
	ExitNotFound  = 4 // the resource does not exist or is not yours
	ExitAborted   = 5 // a confirmation was required and not given
	ExitAPI       = 6 // TapFun answered with an error
	ExitNetwork   = 7 // TapFun could not be reached
	ExitCheckFail = 8 // a check command found problems (the report is on stdout)
)

// Error is the error type every command returns. Code is a stable, machine
// readable identifier; Hint tells the reader (often an agent) what to do next.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Status  int    `json:"status,omitempty"` // HTTP status from TapFun, when there is one
	Exit    int    `json:"-"`
}

func (e *Error) Error() string { return e.Message }

// New returns an Error with the given exit code.
func New(exit int, code, message, hint string) *Error {
	return &Error{Code: code, Message: message, Hint: hint, Exit: exit}
}

// Usage returns a usage error (exit 2).
func Usage(message, hint string) *Error { return New(ExitUsage, "usage", message, hint) }

// Printer holds the streams a command writes to.
type Printer struct {
	Out   io.Writer
	Err   io.Writer
	Quiet bool
	// JSONEvents writes notices, warnings and progress on stderr as one JSON
	// object per line (--progress json), for agents and CI that read them.
	JSONEvents bool
	// Fields keeps only these fields of JSON results (--fields).
	Fields []string
}

// Std is the printer for the real process.
var Std = &Printer{Out: os.Stdout, Err: os.Stderr, Quiet: envTrue("TPFN_QUIET"), JSONEvents: os.Getenv("TPFN_PROGRESS") == "json"}

// event writes one JSON event line on stderr.
func (p *Printer) event(kind, message string) {
	b, _ := json.Marshal(map[string]string{"event": kind, "message": message})
	fmt.Fprintln(p.Err, string(b))
}

// JSON writes v as indented JSON to stdout.
func (p *Printer) JSON(v any) error {
	v = p.projectJSON(v)
	enc := json.NewEncoder(p.Out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// Notice writes a human message to stderr unless quiet.
func (p *Printer) Notice(format string, a ...any) {
	if p.Quiet {
		return
	}
	if p.JSONEvents {
		p.event("notice", strings.TrimSpace(fmt.Sprintf(format, a...)))
		return
	}
	fmt.Fprintf(p.Err, format+"\n", a...)
}

// Warn always writes to stderr.
func (p *Printer) Warn(format string, a ...any) {
	if p.JSONEvents {
		p.event("warning", fmt.Sprintf(format, a...))
		return
	}
	fmt.Fprintf(p.Err, "warning: "+format+"\n", a...)
}

// Fail writes err to stderr as {"error": {...}} and returns the exit code.
func (p *Printer) Fail(err error) int {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: "error", Message: err.Error(), Exit: ExitError}
	}
	if e.Exit == 0 {
		e.Exit = ExitError
	}
	enc := json.NewEncoder(p.Err)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"error": e})
	return e.Exit
}

// Interactive reports whether both stdin and stderr are terminals, i.e. a
// person can answer a prompt.
func Interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
}

func envTrue(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes"
}
