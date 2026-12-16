package cli

import (
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// sigRequired and legacyPurchases are changed only by TapFun.
func TestAppsUpdateHasNoSigRequiredFlag(t *testing.T) {
	_, code, got := runTpfn(t, nil, "apps", "update", "mygame", "--sig-required", "on")
	if code != output.ExitUsage || len(got) != 0 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
}

// The Web API commands are under webapi; "api" alone is ambiguous with the Publisher API.
func TestWebAPIGroupIsWebapi(t *testing.T) {
	_, code, got := runTpfn(t, nil, "webapi", "purchases", "list", "--user", "U1", "--dry-run")
	if code != 0 || len(got) != 0 {
		t.Fatalf("webapi: exit %d, %d requests", code, len(got))
	}
	if _, code, _ := runTpfn(t, nil, "api", "purchases", "list"); code != output.ExitUsage {
		t.Fatalf("api: exit %d, want %d", code, output.ExitUsage)
	}
}

// --version and completion scripts are results: they go to stdout. Help goes to stderr.
func TestVersionAndCompletionGoToStdout(t *testing.T) {
	if out, code, _ := runTpfn(t, nil, "--version"); code != 0 || out == "" {
		t.Fatalf("--version: exit %d, stdout %q", code, out)
	}
	if out, code, _ := runTpfn(t, nil, "completion", "bash"); code != 0 || len(out) < 100 {
		t.Fatalf("completion: exit %d, %d bytes on stdout", code, len(out))
	}
	if out, code, _ := runTpfn(t, nil, "--help"); code != 0 || out != "" {
		t.Fatalf("--help: exit %d, stdout %q", code, out)
	}
}
