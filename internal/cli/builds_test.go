package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fastDeployPoll(t *testing.T) {
	t.Helper()
	saved := deployPoll
	deployPoll = time.Millisecond
	t.Cleanup(func() { deployPoll = saved })
}

// builds deploy waits until Ubitus has the build, asking again when Ubitus's history does not answer.
func TestDeployWaitsUntilCompleted(t *testing.T) {
	fastDeployPoll(t)
	polls := 0
	answer := func(r *http.Request, body []byte) (int, string) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/publisher/v1/apps/mygame/builds/deploy":
			return 200, `{"result":{"host1":{"status":"ok","uuid":"u1"}},"deploys":[{"id":70,"host":"host1","uuid":"u1"}]}`
		case r.Method == "GET" && r.URL.Path == "/api/publisher/v1/apps/mygame/builds/deploys/70":
			polls++
			switch polls {
			case 1:
				return 200, `{"id":70,"state":"deploying","step":"download"}`
			case 2:
				return 502, `{"error":{"code":"deploy_status_unavailable","message":"Could not read the deploy status."}}`
			case 3:
				return 200, `{"id":70,"state":"deploying","step":"activate"}`
			}
			return 200, `{"id":70,"version":198,"host":"host1","state":"completed"}`
		}
		return 404, `{"error":{"code":"not_found"}}`
	}
	out, code, got := runTpfn(t, answer, "builds", "deploy", "--app", "mygame", "--force", "--file-name", "Game.zip")
	if code != 0 || len(got) != 5 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	if string(got[0].Body) != `{"fileName":"Game.zip"}` {
		t.Fatalf("body %s", got[0].Body)
	}
	var res struct {
		Deploys []deployStatus
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Deploys) != 1 || res.Deploys[0].State != "completed" || res.Deploys[0].Version != 198 {
		t.Fatalf("stdout %q", out)
	}
}

func TestDeployFailed(t *testing.T) {
	fastDeployPoll(t)
	answer := func(r *http.Request, body []byte) (int, string) {
		if r.Method == "POST" {
			return 200, `{"result":{},"deploys":[{"id":71,"host":"host1","uuid":null}]}`
		}
		return 200, `{"id":71,"host":"host1","state":"failed","error":"sourceUri not found"}`
	}
	out, code, got := runTpfn(t, answer, "builds", "deploy", "--app", "mygame", "--force")
	if code != 1 || len(got) != 2 || out != "" {
		t.Fatalf("exit %d, %d requests, stdout %q", code, len(got), out)
	}
}

func TestDeployNoWait(t *testing.T) {
	answer := func(r *http.Request, body []byte) (int, string) {
		return 200, `{"result":{},"deploys":[{"id":72,"host":"host1","uuid":"u"}]}`
	}
	out, code, got := runTpfn(t, answer, "builds", "deploy", "--app", "mygame", "--force", "--no-wait")
	var res struct {
		Deploys []deployStarted
		Next    string
	}
	if code != 0 || len(got) != 1 || json.Unmarshal([]byte(out), &res) != nil || res.Deploys[0].ID != 72 || res.Next != "tpfn builds wait 72 --app mygame" {
		t.Fatalf("exit %d, %d requests, stdout %q", code, len(got), out)
	}
}

// A server that does not report deploys: the deploy is started and its answer printed.
func TestDeployOnAnOlderServer(t *testing.T) {
	answer := func(r *http.Request, body []byte) (int, string) {
		return 200, `{"result":{"host1":{"status":"ok","uuid":"u"}}}`
	}
	out, code, got := runTpfn(t, answer, "builds", "deploy", "--app", "mygame", "--force")
	var res map[string]any
	if code != 0 || len(got) != 1 || json.Unmarshal([]byte(out), &res) != nil || res["result"] == nil {
		t.Fatalf("exit %d, %d requests, stdout %q", code, len(got), out)
	}
}

// builds wait takes Ubitus deploy IDs (numbers) as well as a cloud gaming version ID.
func TestWaitForDeployIDs(t *testing.T) {
	fastDeployPoll(t)
	answer := func(r *http.Request, body []byte) (int, string) {
		switch r.URL.Path {
		case "/api/publisher/v1/apps/mygame/builds/deploys/70":
			return 200, `{"id":70,"host":"a","state":"completed"}`
		case "/api/publisher/v1/apps/mygame/builds/deploys/71":
			return 200, `{"id":71,"host":"b","state":"completed"}`
		}
		return 404, `{"error":{"code":"not_found"}}`
	}
	out, code, got := runTpfn(t, answer, "builds", "wait", "70", "71", "--app", "mygame")
	var res struct{ Deploys []deployStatus }
	if code != 0 || len(got) != 2 || json.Unmarshal([]byte(out), &res) != nil || len(res.Deploys) != 2 {
		t.Fatalf("exit %d, %d requests, stdout %q", code, len(got), out)
	}
	if _, code, _ := runTpfn(t, nil, "builds", "wait", "ver-abc", "70", "--app", "mygame"); code != 2 {
		t.Fatalf("a version ID with a deploy ID: exit %d", code)
	}
}

func TestUploadDeployNeedsWaiting(t *testing.T) {
	zip := filepath.Join(t.TempDir(), "Game.zip")
	if err := os.WriteFile(zip, []byte("PK"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, code, got := runTpfn(t, nil, "builds", "upload", zip, "--app", "mygame", "--deploy", "--no-wait"); code != 2 || len(got) != 0 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	answer := func(r *http.Request, body []byte) (int, string) {
		return 200, `{"app":{"id":1,"path":"mygame","type":"car","folder":"Game","exe":"Game.exe"}}`
	}
	if _, code, _ := runTpfn(t, answer, "builds", "upload", zip, "--app", "mygame", "--deploy"); code != 2 {
		t.Fatalf("--deploy on a cloud gaming app: exit %d", code)
	}
}
