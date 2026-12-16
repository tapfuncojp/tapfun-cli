// Package api is the HTTP client for TapFun.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/tapfuncojp/tapfun-cli/internal/agent"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/version"
)

// Client calls one TapFun host.
type Client struct {
	Host string
	// Authorization is the full header value, e.g. "Bearer ...". Empty sends none.
	Authorization string
	HTTP          *http.Client
	// DryRun makes Do print the request instead of sending it.
	DryRun bool
}

// UserAgent identifies tpfn, the OS and the agent harness, if any.
func UserAgent() string {
	ua := fmt.Sprintf("tpfn/%s (%s; %s)", strings.TrimPrefix(version.Get(), "v"), runtime.GOOS, runtime.GOARCH)
	if h := agent.Detect(); h != nil {
		ua += " agent/" + h.ID
	}
	return ua
}

// Request describes one call.
type Request struct {
	Method string
	Path   string // starts with "/"
	Query  url.Values
	// JSON is marshaled as the body when set.
	JSON any
	// Form is sent as application/x-www-form-urlencoded when set.
	Form url.Values
	// Body is sent as-is with ContentType when set. Use an io.ReadSeeker
	// (such as *bytes.Reader) so that the request can be sent again after a
	// token refresh.
	Body        io.Reader
	ContentType string
	Header      http.Header
	// DryRunBody is what --dry-run shows for Body (default "(binary body)").
	DryRunBody any
	// Timeout overrides the client's timeout (default 60 seconds), for uploads.
	Timeout time.Duration
}

// DryRunRequest is what --dry-run prints.
type DryRunRequest struct {
	DryRun  bool              `json:"dryRun"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    any               `json:"body,omitempty"`
}

// URL returns the absolute URL of r.
func (c *Client) URL(r *Request) string {
	u := c.Host + r.Path
	if len(r.Query) > 0 {
		u += "?" + r.Query.Encode()
	}
	return u
}

// Do sends r and decodes a JSON answer into out (when out is not nil).
// With DryRun it returns a *DryRunRequest in place of sending.
func (c *Client) Do(ctx context.Context, r *Request, out any) (*DryRunRequest, error) {
	var body io.Reader
	contentType := r.ContentType
	var shown any
	switch {
	case r.JSON != nil:
		b, err := json.Marshal(r.JSON)
		if err != nil {
			return nil, err
		}
		body, contentType, shown = bytes.NewReader(b), "application/json", r.JSON
	case r.Form != nil:
		s := r.Form.Encode()
		body, contentType, shown = strings.NewReader(s), "application/x-www-form-urlencoded", formMap(r.Form)
	case r.Body != nil:
		body, shown = r.Body, "(binary body)"
		if r.DryRunBody != nil {
			shown = r.DryRunBody
		}
	}

	if c.DryRun {
		h := map[string]string{"User-Agent": UserAgent()}
		if c.Authorization != "" {
			h["Authorization"] = redact(c.Authorization)
		}
		if contentType != "" {
			h["Content-Type"] = contentType
		}
		for k := range r.Header {
			h[k] = r.Header.Get(k)
		}
		return &DryRunRequest{DryRun: true, Method: r.Method, URL: c.URL(r), Headers: h, Body: shown}, nil
	}

	req, err := http.NewRequestWithContext(ctx, r.Method, c.URL(r), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent())
	req.Header.Set("Accept", "application/json")
	if c.Authorization != "" {
		req.Header.Set("Authorization", c.Authorization)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, vs := range r.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	hc := c.HTTP
	if hc == nil {
		timeout := 60 * time.Second
		if r.Timeout > 0 {
			timeout = r.Timeout
		}
		hc = &http.Client{Timeout: timeout}
	}
	res, err := hc.Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded) {
			return nil, output.New(output.ExitNetwork, "network", fmt.Sprintf("could not reach %s: %v", c.Host, err), "Check the host (--host / TAPFUN_HOST) and your network.")
		}
		return nil, output.New(output.ExitNetwork, "network", err.Error(), "")
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, output.New(output.ExitNetwork, "network", err.Error(), "")
	}
	if res.StatusCode >= 400 {
		return nil, apiError(res.StatusCode, data)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, output.New(output.ExitAPI, "bad_response", fmt.Sprintf("TapFun answered with something that is not JSON (HTTP %d)", res.StatusCode), "")
		}
	}
	return nil, nil
}

// apiError maps an HTTP error answer to an output.Error.
func apiError(status int, data []byte) *output.Error {
	var body struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	}
	_ = json.Unmarshal(data, &body)
	code, msg := "", body.Message
	switch v := body.Error.(type) {
	case string:
		code = v
	case map[string]any:
		if s, ok := v["code"].(string); ok {
			code = s
		}
		if s, ok := v["message"].(string); ok && msg == "" {
			msg = s
		}
		if s, ok := v["hint"].(string); ok && body.Hint == "" {
			body.Hint = s
		}
	}
	if msg == "" {
		msg = code
	}
	if msg == "" {
		msg = strings.TrimSpace(string(data))
		if len(msg) > 200 || strings.HasPrefix(msg, "<") {
			msg = http.StatusText(status)
		}
	}
	e := &output.Error{Code: code, Message: msg, Hint: body.Hint, Status: status, Exit: output.ExitAPI}
	switch status {
	case http.StatusUnauthorized:
		e.Exit = output.ExitAuth
		if e.Code == "" {
			e.Code = "unauthorized"
		}
		if e.Hint == "" {
			e.Hint = "Run `tpfn auth status` to see which credentials were used, then `tpfn auth login` or set TAPFUN_PUBLISHER_TOKEN."
		}
	case http.StatusForbidden:
		if e.Code == "" {
			e.Code = "forbidden"
		}
		if e.Code == "no authorization" {
			e.Exit = output.ExitAuth
			e.Hint = "The app's Bearer token was rejected. Check TAPFUN_BEARER_TOKEN or run `tpfn apps credentials <app> --save`."
		}
	case http.StatusNotFound:
		e.Exit = output.ExitNotFound
		if e.Code == "" {
			e.Code = "not_found"
		}
	}
	if e.Code == "" {
		e.Code = "api_error"
	}
	return e
}

func formMap(v url.Values) map[string]string {
	m := map[string]string{}
	for k := range v {
		m[k] = v.Get(k)
	}
	return m
}

// redact keeps the scheme and the first characters of a credential.
func redact(auth string) string {
	scheme, cred, ok := strings.Cut(auth, " ")
	if !ok {
		return "***"
	}
	if len(cred) > 8 {
		cred = cred[:6] + "…"
	} else {
		cred = "***"
	}
	return scheme + " " + cred
}
