package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

func TestMediaSetSendsTheFileAsMultipart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "icon.png")
	png := []byte("\x89PNG\r\n\x1a\nfake")
	if err := os.WriteFile(file, png, 0o600); err != nil {
		t.Fatal(err)
	}
	_, code, got := runTpfn(t, func(r *http.Request, body []byte) (int, string) { return 200, `{"media":{}}` }, "media", "set", "icon", file, "--app", "mygame")
	if code != 0 || len(got) != 1 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	g := got[0]
	if g.Method != "PUT" || g.Path != "/api/publisher/v1/apps/mygame/media/icon" {
		t.Fatalf("sent %s %s", g.Method, g.Path)
	}
	_, params, err := mime.ParseMediaType(g.ContentType)
	if err != nil {
		t.Fatal(err)
	}
	part, err := multipart.NewReader(bytes.NewReader(g.Body), params["boundary"]).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(part)
	if part.FormName() != "file" || part.FileName() != "icon.png" || part.Header.Get("Content-Type") != "image/png" || !bytes.Equal(data, png) {
		t.Fatalf("part %s %s %s %q", part.FormName(), part.FileName(), part.Header.Get("Content-Type"), data)
	}
}

func TestMediaAddDetailImagesPrintsTheURLs(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	_ = os.WriteFile(a, []byte("a"), 0o600)
	_ = os.WriteFile(b, []byte("b"), 0o600)
	n := 0
	out, code, got := runTpfn(t, func(r *http.Request, body []byte) (int, string) {
		n++
		return 200, `{"url":"https://img.example/` + string(rune('0'+n)) + `"}`
	}, "media", "add", "detail-images", a, b, "--app", "mygame")
	if code != 0 || len(got) != 2 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	var res struct{ URLs []string }
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.URLs) != 2 || res.URLs[1] != "https://img.example/2" {
		t.Fatalf("stdout %q", out)
	}
}

func TestMediaRemoveKeepsTheOrderAndAsksFirst(t *testing.T) {
	media := `{"media":{"images":["https://i/1","https://i/2","https://i/3"],"manuals":[]}}`
	answer := func(r *http.Request, body []byte) (int, string) { return 200, media }
	// without a terminal and --force it stops after reading the list
	_, code, got := runTpfn(t, answer, "media", "remove", "images", "https://i/2", "--app", "mygame")
	if code != output.ExitAborted || len(got) != 1 || got[0].Method != "GET" {
		t.Fatalf("without --force: exit %d, %d requests", code, len(got))
	}
	_, code, got = runTpfn(t, answer, "media", "remove", "images", "https://i/2", "--app", "mygame", "--force")
	if code != 0 || len(got) != 2 {
		t.Fatalf("exit %d, %d requests", code, len(got))
	}
	put := got[1]
	if put.Method != "PUT" || put.Path != "/api/publisher/v1/apps/mygame/media/images" || string(put.Body) != `{"urls":["https://i/1","https://i/3"]}` {
		t.Fatalf("sent %s %s %s", put.Method, put.Path, put.Body)
	}
	// a URL that is not in the list
	_, code, got = runTpfn(t, answer, "media", "remove", "images", "https://i/9", "--app", "mygame", "--force")
	if code != output.ExitNotFound || len(got) != 1 {
		t.Fatalf("unknown URL: exit %d, %d requests", code, len(got))
	}
}

func TestMediaSetListOnlyAsksWhenSomethingIsRemoved(t *testing.T) {
	media := `{"media":{"images":["https://i/1","https://i/2"],"manuals":[]}}`
	answer := func(r *http.Request, body []byte) (int, string) { return 200, media }
	_, code, got := runTpfn(t, answer, "media", "set-list", "images", "https://i/2", "https://i/1", "--app", "mygame")
	if code != 0 || len(got) != 2 || string(got[1].Body) != `{"urls":["https://i/2","https://i/1"]}` {
		t.Fatalf("reorder: exit %d, %d requests", code, len(got))
	}
	_, code, _ = runTpfn(t, answer, "media", "set-list", "images", "https://i/2", "--app", "mygame")
	if code != output.ExitAborted {
		t.Fatalf("removing without --force: exit %d", code)
	}
}

// A multipart upload is sent again in full after the login is refreshed.
func TestUploadIsResentAfterTokenRefresh(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.png")
	_ = os.WriteFile(file, []byte("image-bytes"), 0o600)
	r, err := imageUpload("POST", "/apps/x/media/images", file)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := io.ReadAll(r.Body)
	if !rewind(r) {
		t.Fatal("rewind failed")
	}
	second, _ := io.ReadAll(r.Body)
	if len(first) == 0 || !bytes.Equal(first, second) {
		t.Fatalf("second send has %d bytes, first %d", len(second), len(first))
	}
}
