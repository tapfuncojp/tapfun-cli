package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

func TestCallbackVerifyAcceptsTheNextSignature(t *testing.T) {
	body := filepath.Join(t.TempDir(), "body.json")
	_ = os.WriteFile(body, []byte(`{"tran":"T1"}`), 0o600)
	t.Setenv("TAPFUN_SIG_KEY", "new-key")
	oldSig, newSig := hmacHex("old-key", []byte(`{"tran":"T1"}`)), hmacHex("new-key", []byte(`{"tran":"T1"}`))
	out, code, _ := runTpfn(t, nil, "callback", "verify", "--signature", oldSig, "--signature-next", newSig, "--body-file", body)
	var res map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || res["matched"] != "X-TapFun-Signature-Next" {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	// without the next signature, the previous key's signature does not match the new key
	_, code, _ = runTpfn(t, nil, "callback", "verify", "--signature", oldSig, "--body-file", body)
	if code != output.ExitCheckFail {
		t.Fatalf("exit %d, want %d", code, output.ExitCheckFail)
	}
}
