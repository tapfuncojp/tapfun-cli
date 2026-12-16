package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

func fakeHost(t *testing.T, hits *int) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/publisher/v1/me" {
			_, _ = io.WriteString(w, `{"email":"dev@example.test","publishers":[],"token":{"kind":"api","name":"t","expiresAt":"2027-01-01T00:00:00Z"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"apps":[]}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func execWithStdin(t *testing.T, stdin string, args ...string) int {
	t.Helper()
	r, w, _ := os.Pipe()
	_, _ = io.WriteString(w, stdin)
	_ = w.Close()
	saved := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = saved }()
	var out, errOut bytes.Buffer
	p := *output.Std
	output.Std.Out, output.Std.Err, output.Std.Quiet = &out, &errOut, true
	defer func() { *output.Std = p }()
	code := Execute(context.Background(), args)
	if code != 0 {
		t.Logf("%v: %s", args, errOut.String())
	}
	return code
}

// The login saved for one host is not sent to another one given by
// TAPFUN_HOST (or --host), for example from a project's .envrc.
func TestSavedLoginIsNotSentToAnotherHost(t *testing.T) {
	var hitsA, hitsB int
	a, b := fakeHost(t, &hitsA), fakeHost(t, &hitsB)
	t.Setenv("TPFN_CONFIG_DIR", t.TempDir())
	t.Setenv("TPFN_KEYRING", "false")
	t.Setenv("TAPFUN_PUBLISHER_TOKEN", "")
	t.Setenv("TPFN_PROFILE", "")
	t.Setenv("TAPFUN_HOST", a.URL)
	if code := execWithStdin(t, "tpfn_pat_testtesttesttesttesttest", "auth", "login", "--with-token"); code != 0 {
		t.Fatalf("login: exit %d", code)
	}
	if code := execWithStdin(t, "", "apps", "list"); code != 0 || hitsA != 2 {
		t.Fatalf("same host: exit %d, %d requests", code, hitsA)
	}
	t.Setenv("TAPFUN_HOST", b.URL)
	if code := execWithStdin(t, "", "apps", "list"); code != output.ExitAuth || hitsB != 0 {
		t.Fatalf("other host: exit %d, %d requests to it", code, hitsB)
	}
	t.Setenv("TAPFUN_HOST", "")
	if code := execWithStdin(t, "", "apps", "list", "--host", b.URL); code != output.ExitAuth || hitsB != 0 {
		t.Fatalf("--host: exit %d, %d requests to it", code, hitsB)
	}
}

func TestOpenBrowserOnlyOpensTheHost(t *testing.T) {
	// only the host's own http(s) URLs are handed to the OS
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "https://evil.example/publisher/device", "http://tapfun.co.jp/publisher/device"} {
		if browserURLAllowed(u, "https://tapfun.co.jp") {
			t.Errorf("%s allowed", u)
		}
	}
	if !browserURLAllowed("https://tapfun.co.jp/publisher/device?code=ABCD-EFGH", "https://tapfun.co.jp") {
		t.Error("the host's own URL is refused")
	}
}

// tpfn has no default host: commands that call TapFun need one, set up once
// with `tpfn auth login --host`; local commands work without it.
func TestNoDefaultHost(t *testing.T) {
	t.Setenv("TPFN_CONFIG_DIR", t.TempDir())
	t.Setenv("TPFN_KEYRING", "false")
	t.Setenv("TAPFUN_HOST", "")
	t.Setenv("TAPFUN_PUBLISHER_TOKEN", "tpfn_pat_testtesttesttesttesttest")
	t.Setenv("TPFN_PROFILE", "")
	for _, args := range [][]string{{"apps", "list"}, {"auth", "login", "--start"}, {"webapi", "purchases", "list", "--user", "U1"}} {
		if code := execWithStdin(t, "", args...); code != output.ExitUsage {
			t.Errorf("%v without a host: exit %d, want %d", args, code, output.ExitUsage)
		}
	}
	// --dry-run shows the request with a placeholder host
	if code := execWithStdin(t, "", "apps", "list", "--dry-run"); code != 0 {
		t.Errorf("--dry-run without a host: exit %d", code)
	}
	t.Setenv("TAPFUN_SIG_KEY", "k")
	if code := execWithStdin(t, "", "sign", "purchase", "--user", "U1", "--tran", "T", "--code", "C", "--amount", "100", "--name", "N"); code != 0 {
		t.Errorf("sign without a host: exit %d", code)
	}
}
