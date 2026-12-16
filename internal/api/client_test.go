package api

import (
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

func TestAPIError(t *testing.T) {
	e := apiError(404, []byte(`{"error":{"code":"app_not_found","message":"App x was not found","hint":"Run tpfn apps list"}}`))
	if e.Code != "app_not_found" || e.Hint != "Run tpfn apps list" || e.Exit != output.ExitNotFound {
		t.Errorf("publisher API error: %+v", e)
	}
	e = apiError(403, []byte(`{"error":"no authorization"}`))
	if e.Exit != output.ExitAuth || e.Hint == "" {
		t.Errorf("Web API auth error: %+v", e)
	}
	e = apiError(400, []byte(`{"error":"authorization_pending"}`))
	if e.Code != "authorization_pending" || e.Status != 400 {
		t.Errorf("OAuth error: %+v", e)
	}
	e = apiError(502, []byte(`<html>bad gateway</html>`))
	if e.Message != "Bad Gateway" || e.Code != "api_error" {
		t.Errorf("HTML error: %+v", e)
	}
}

func TestRedact(t *testing.T) {
	if got := redact("Bearer tpfn_oat_abcdefghijklmnop"); got != "Bearer tpfn_o…" {
		t.Errorf("got %q", got)
	}
}
