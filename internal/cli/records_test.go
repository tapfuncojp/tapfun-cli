package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

type seen struct {
	Method, Path, RawQuery, ContentType, Auth string
	Body                                      []byte
}

// runTpfn runs tpfn against a fake TapFun that answers with answer (a
// function of the request) and returns stdout, the exit code and the requests.
func runTpfn(t *testing.T, answer func(r *http.Request, body []byte) (int, string), args ...string) (string, int, []seen) {
	t.Helper()
	var got []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), body})
		status, res := 200, `{"ok":true}`
		if answer != nil {
			status, res = answer(r, body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, res)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TPFN_CONFIG_DIR", t.TempDir())
	t.Setenv("TPFN_KEYRING", "false")
	t.Setenv("TAPFUN_HOST", srv.URL)
	if _, keep := os.LookupEnv("TPFN_TEST_NO_TOKEN"); keep {
		t.Setenv("TAPFUN_PUBLISHER_TOKEN", "")
	} else {
		t.Setenv("TAPFUN_PUBLISHER_TOKEN", "tpfn_pat_testtesttesttesttesttest")
	}
	t.Setenv("TAPFUN_APP", "")
	t.Setenv("TPFN_PROFILE", "")

	var out, errOut bytes.Buffer
	saved := *output.Std
	output.Std.Out, output.Std.Err, output.Std.Quiet = &out, &errOut, true
	t.Cleanup(func() { *output.Std = saved })
	code := Execute(context.Background(), args)
	if code != 0 {
		t.Logf("stderr: %s", errOut.String())
	}
	return out.String(), code, got
}

func TestRecordCommandsSendTheRightRequest(t *testing.T) {
	cases := []struct {
		args        []string
		method      string
		path, query string
	}{
		{[]string{"stats", "get", "--from", "2026-11-01", "--to", "2026-11-30", "--paid", "paid"}, "GET", "/apps/mygame/stats", "from=2026-11-01&paid=paid&to=2026-11-30"},
		{[]string{"players", "list", "--sort", "last", "--page", "2"}, "GET", "/apps/mygame/players", "page=2&sort=last"},
		{[]string{"energy", "list", "--context", "rental"}, "GET", "/apps/mygame/energy-usage", "context=rentalConsume"},
		{[]string{"subscriptions", "list", "--status", "cancelReserved"}, "GET", "/apps/mygame/subscriptions", "status=cancelReserved"},
		{[]string{"sales", "monthly", "--from", "2026-11-01", "--to", "2026-11-30"}, "GET", "/apps/mygame/sales", "from=2026-11-01&to=2026-11-30"},
		{[]string{"sales", "summary"}, "GET", "/apps/mygame/sales/summary", ""},
		// tri-state flags: --x sends the "yes" value, --x=false the "no" value, unset sends nothing
		{[]string{"purchases", "list", "--type", "item", "--callback", "pending", "--cancelled=false", "--via", "--user", "PLYR", "--limit", "20", "--before", "123"}, "GET", "/apps/mygame/purchases",
			"before=123&callback=-1&cancel=-1&limit=20&playerKey=PLYR&type=item&via=1"},
		{[]string{"purchases", "get", "42"}, "GET", "/apps/mygame/purchases/42", ""},
		{[]string{"callback", "list", "--success", "--purchase", "pk1"}, "GET", "/apps/mygame/callbacks", "purchaseKey=pk1&success=true"},
		{[]string{"callback", "list", "--success=false"}, "GET", "/apps/mygame/callbacks", ""},
		{[]string{"callback", "get", "7"}, "GET", "/apps/mygame/callbacks/7", ""},
		{[]string{"subscription-events", "list", "--event", "renew", "--callback", "done"}, "GET", "/apps/mygame/subscription-events", "callback=1&event=subscriptionRenew"},
		{[]string{"subscription-events", "get", "9"}, "GET", "/apps/mygame/subscription-events/9", ""},
		{[]string{"subscription-events", "resend", "9"}, "POST", "/apps/mygame/subscription-events/9/callback", ""},
		{[]string{"leaderboards", "list"}, "GET", "/apps/mygame/leaderboards", ""},
		{[]string{"leaderboards", "entries", "list", "high score", "--limit", "500"}, "GET", "/apps/mygame/leaderboards/high%20score/entries", "limit=500"},
		{[]string{"leaderboards", "entries", "delete", "daily", "5", "--force"}, "DELETE", "/apps/mygame/leaderboards/daily/entries/5", ""},
		{[]string{"via-publisher-users", "list", "--publisher-user", "u1"}, "GET", "/apps/mygame/via-publisher-users", "publisherUserId=u1"},
		{[]string{"times", "list", "--passed=false", "--user-type", "logged-in"}, "GET", "/apps/mygame/times", "passed=yet&userType=loggedIn"},
		{[]string{"apps", "car-info"}, "GET", "/apps/mygame/car-info", ""},
		{[]string{"media", "get"}, "GET", "/apps/mygame/media", ""},
	}
	for _, c := range cases {
		args := append(append([]string{}, c.args...), "--app", "mygame")
		out, code, got := runTpfn(t, func(r *http.Request, body []byte) (int, string) { return 200, `{"answer":1}` }, args...)
		name := strings.Join(c.args, " ")
		if code != 0 || len(got) != 1 {
			t.Errorf("%s: exit %d, %d requests", name, code, len(got))
			continue
		}
		g := got[0]
		// r.URL.Path is decoded; compare the escaped form for names with spaces
		path := strings.ReplaceAll(g.Path, " ", "%20")
		if g.Method != c.method || path != "/api/publisher/v1"+c.path || sortQuery(g.RawQuery) != c.query {
			t.Errorf("%s: sent %s %s?%s, want %s /api/publisher/v1%s?%s", name, g.Method, path, sortQuery(g.RawQuery), c.method, c.path, c.query)
		}
		if g.Auth != "Bearer tpfn_pat_testtesttesttesttesttest" {
			t.Errorf("%s: Authorization %q", name, g.Auth)
		}
		if strings.TrimSpace(out) != `{"answer":1}` && !strings.Contains(out, `"answer": 1`) {
			t.Errorf("%s: stdout %q", name, out)
		}
	}
}

func TestRecordCommandsCheckFlagsBeforeSending(t *testing.T) {
	for _, args := range [][]string{
		{"purchases", "list", "--type", "gem"},
		{"energy", "list", "--context", "other"},
		{"sales", "monthly", "--from", "2026-11-01"},
		{"media", "set", "banner", "x.png"},
		{"media", "add", "pictures", "x.png"},
	} {
		_, code, got := runTpfn(t, nil, append(args, "--app", "mygame")...)
		if code != output.ExitUsage || len(got) != 0 {
			t.Errorf("%v: exit %d with %d requests, want %d and none", args, code, len(got), output.ExitUsage)
		}
	}
}

func TestLeaderboardDeleteNeedsForceWithoutATerminal(t *testing.T) {
	_, code, got := runTpfn(t, nil, "leaderboards", "entries", "delete", "daily", "5", "--app", "mygame")
	if code != output.ExitAborted || len(got) != 0 {
		t.Fatalf("exit %d with %d requests, want %d and none", code, len(got), output.ExitAborted)
	}
}

func TestDryRunNeedsNoCredentials(t *testing.T) {
	t.Setenv("TPFN_TEST_NO_TOKEN", "1")
	out, code, got := runTpfn(t, nil, "purchases", "list", "--app", "mygame", "--type", "item", "--dry-run")
	if code != 0 || len(got) != 0 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	if !strings.Contains(out, `/api/publisher/v1/apps/mygame/purchases?type=item`) {
		t.Fatalf("stdout %q", out)
	}
}

func sortQuery(q string) string {
	if q == "" {
		return ""
	}
	parts := strings.Split(q, "&")
	for i := range parts {
		for j := i + 1; j < len(parts); j++ {
			if parts[j] < parts[i] {
				parts[i], parts[j] = parts[j], parts[i]
			}
		}
	}
	return strings.Join(parts, "&")
}

// --all follows next and prints every page as one list.
func TestAllFollowsNext(t *testing.T) {
	answer := func(r *http.Request, body []byte) (int, string) {
		switch r.URL.Query().Get("before") {
		case "":
			return 200, `{"purchases":[{"id":5},{"id":4}],"next":"4"}`
		case "4":
			return 200, `{"purchases":[{"id":3}],"next":null}`
		}
		return 500, `{}`
	}
	out, code, got := runTpfn(t, answer, "purchases", "list", "--app", "mygame", "--type", "item", "--all")
	if code != 0 || len(got) != 2 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	if sortQuery(got[0].RawQuery) != "limit=100&type=item" || sortQuery(got[1].RawQuery) != "before=4&limit=100&type=item" {
		t.Fatalf("queries %q, %q", got[0].RawQuery, got[1].RawQuery)
	}
	var res struct {
		Purchases []struct{ ID int }
		Next      *string
		Pages     int
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Purchases) != 3 || res.Purchases[2].ID != 3 || res.Next != nil || res.Pages != 2 {
		t.Fatalf("stdout %q", out)
	}
}

// --all on a list read by --page follows pagination.hasNext.
func TestAllFollowsPages(t *testing.T) {
	answer := func(r *http.Request, body []byte) (int, string) {
		if r.URL.Query().Get("page") == "1" {
			return 200, `{"period":{"days":30},"players":[{"userId":"A"}],"pagination":{"page":1,"hasNext":true}}`
		}
		return 200, `{"period":{"days":30},"players":[{"userId":"B"}],"pagination":{"page":2,"hasNext":false}}`
	}
	out, code, got := runTpfn(t, answer, "players", "list", "--app", "mygame", "--all")
	if code != 0 || len(got) != 2 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res["players"].([]any)) != 2 || res["period"] == nil || res["pagination"] != nil {
		t.Fatalf("stdout %q", out)
	}
}

// --fields keeps only the given fields of each row; --dry-run is not cut.
func TestFieldsFlag(t *testing.T) {
	answer := func(r *http.Request, body []byte) (int, string) {
		return 200, `{"purchases":[{"id":5,"amount":300,"note":"x","item":"sword"}],"next":null}`
	}
	out, code, _ := runTpfn(t, answer, "purchases", "list", "--app", "mygame", "--fields", "id,amount")
	var res struct{ Purchases []map[string]any }
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || len(res.Purchases[0]) != 2 || res.Purchases[0]["amount"] != float64(300) {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	out, code, _ = runTpfn(t, nil, "purchases", "list", "--app", "mygame", "--fields", "id", "--dry-run")
	if code != 0 || !strings.Contains(out, `"method": "GET"`) {
		t.Fatalf("dry-run with --fields: exit %d, stdout %q", code, out)
	}
}
