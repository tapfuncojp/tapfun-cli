package cli

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// fakeCredentials answers like the Publisher API: credentials need a verified
// email code; POST /credentials/verify with 123456 verifies it.
func fakeCredentials(t *testing.T, creds string) func(r *http.Request, body []byte) (int, string) {
	verified := false
	return func(r *http.Request, body []byte) (int, string) {
		switch {
		case r.URL.Path == "/api/publisher/v1/credentials/code":
			return 200, `{"email":"dev@example.test"}`
		case r.URL.Path == "/api/publisher/v1/credentials/verify":
			var b struct{ Code string }
			_ = json.Unmarshal(body, &b)
			if b.Code != "123456" {
				return 400, `{"error":{"code":"wrong_code","message":"wrong"}}`
			}
			verified = true
			return 200, `{"verifiedUntil":"2026-12-13T00:10:00Z"}`
		case !verified:
			return 403, `{"error":{"code":"verification_required","message":"Enter the verification code."}}`
		case r.URL.Path == "/api/publisher/v1/apps/mygame":
			return 200, `{"app":{"id":12,"path":"mygame"}}`
		}
		return 200, creds
	}
}

const testCreds = `{"appId":12,"apiKey":"k1","bearerToken":"12_k1","sigKey":"s1","previousApiKey":null,"previousBearerToken":null,"previousSigKey":"s0","apiKeyRotatedAt":null,"sigKeyRotatedAt":"2026-12-13T00:00:00.000Z"}`

func TestCredentialsSendTheCodeWithoutATerminal(t *testing.T) {
	_, code, got := runTpfn(t, fakeCredentials(t, testCreds), "apps", "credentials", "mygame", "--show")
	if code != output.ExitAuth || len(got) != 2 || got[1].Path != "/api/publisher/v1/credentials/code" {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
}

func TestCredentialsWithCode(t *testing.T) {
	out, code, got := runTpfn(t, fakeCredentials(t, testCreds), "apps", "credentials", "mygame", "--show", "--code", "123456")
	if code != 0 || len(got) != 3 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil || res["sigKey"] != "s1" || res["bearerToken"] != "12_k1" {
		t.Fatalf("stdout %q", out)
	}
	// the previous sigKey kept after a rotation
	if res["previousSigKey"] != "s0" || res["hasPreviousSigKey"] != true || res["previousApiKey"] != nil || res["hasPreviousApiKey"] != false ||
		res["sigKeyRotatedAt"] != "2026-12-13T00:00:00Z" || res["apiKeyRotatedAt"] != nil {
		t.Fatalf("stdout %q", out)
	}
}

func TestCredentialsSaveDoesNotPrintKeys(t *testing.T) {
	out, code, _ := runTpfn(t, fakeCredentials(t, testCreds), "apps", "credentials", "mygame", "--save", "--code", "123456")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil || res["saved"] != true || res["hasPreviousSigKey"] != true {
		t.Fatalf("stdout %q", out)
	}
	for _, k := range []string{"apiKey", "bearerToken", "sigKey", "previousSigKey"} {
		if _, ok := res[k]; ok {
			t.Fatalf("%s printed without --show: %q", k, out)
		}
	}
}

func TestRotateKeySendsTheKeyAndSaves(t *testing.T) {
	answer := fakeCredentials(t, testCreds)
	out, code, got := runTpfn(t, answer, "apps", "rotate-key", "sig-key", "mygame", "--save", "--code", "123456")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	// the first try needs the code; after verifying it is sent again
	var rotates []seen
	for _, r := range got {
		if r.Path == "/api/publisher/v1/apps/mygame/credentials/rotate" {
			rotates = append(rotates, r)
		}
	}
	if len(rotates) != 2 || rotates[1].Method != "POST" || string(rotates[1].Body) != `{"key":"sigKey"}` {
		t.Fatalf("rotate requests %+v", rotates)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil || res["saved"] != true || res["hasPreviousSigKey"] != true {
		t.Fatalf("stdout %q", out)
	}
}

func TestRotateKeyChecksTheKeyName(t *testing.T) {
	_, code, got := runTpfn(t, nil, "apps", "rotate-key", "password", "mygame")
	if code != output.ExitUsage || len(got) != 0 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
}

func TestDeletePreviousKeyAsksFirst(t *testing.T) {
	answer := fakeCredentials(t, testCreds)
	_, code, got := runTpfn(t, answer, "apps", "delete-previous-key", "sigKey", "mygame", "--code", "123456")
	if code != output.ExitAborted || len(got) != 0 {
		t.Fatalf("without --force: exit %d, %d requests", code, len(got))
	}
	_, code, got = runTpfn(t, answer, "apps", "delete-previous-key", "sigKey", "mygame", "--code", "123456", "--force")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	last := got[len(got)-1]
	if last.Method != "DELETE" || last.Path != "/api/publisher/v1/apps/mygame/credentials/previous/sigKey" {
		t.Fatalf("sent %s %s", last.Method, last.Path)
	}
}
