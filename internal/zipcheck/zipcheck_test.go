package zipcheck

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func makeZip(t *testing.T, files map[string]int) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, size := range files {
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		f.Write(bytes.Repeat([]byte{1}, size))
	}
	w.Close()
	p := filepath.Join(t.TempDir(), "build.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func codes(r *Report) map[string]bool {
	m := map[string]bool{}
	for _, f := range r.Errors {
		m[f.Code] = true
	}
	return m
}

func TestGoodZip(t *testing.T) {
	p := makeZip(t, map[string]int{"MyGame/MyGame.exe": MinSize, "MyGame/UnityPlayer.dll": 1, "MyGame/UnityCrashHandler64.exe": 1})
	r, err := Check(p, Options{Type: "car", Folder: "MyGame", Exe: "MyGame.exe"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK || r.TopFolder != "MyGame" || r.Engine != "Unity" || len(r.ExeCandidates) != 1 {
		t.Errorf("report: %+v", r)
	}
}

func TestExeNameIsCaseInsensitiveAndMayHaveParens(t *testing.T) {
	p := makeZip(t, map[string]int{"Telebbit/Telebbit (DRM-Free Edition).exe": MinSize})
	r, _ := Check(p, Options{Type: "car", Folder: "telebbit", Exe: "telebbit (drm-free edition).exe"})
	if !r.OK {
		t.Errorf("errors: %+v", r.Errors)
	}
}

func TestBadZip(t *testing.T) {
	p := makeZip(t, map[string]int{"README.txt": 10, "ゲーム/ゲーム.exe": MinSize})
	r, _ := Check(p, Options{Type: "car", Folder: "MyGame", Exe: "MyGame.exe"})
	c := codes(r)
	if r.OK || !c["other_top_entries"] || !c["exe_not_found"] || !c["non_ascii_path"] || c["no_top_folder"] {
		t.Errorf("errors: %+v", r.Errors)
	}
}

func TestSmallZipWithoutExe(t *testing.T) {
	p := makeZip(t, map[string]int{"Game/data.bin": 10})
	r, _ := Check(p, Options{})
	c := codes(r)
	if !c["too_small"] || !c["no_exe"] {
		t.Errorf("errors: %+v", r.Errors)
	}
	r, _ = Check(p, Options{Type: "ubitus", NoExe: true})
	if codes(r)["no_exe"] {
		t.Errorf("NoExe still reports no_exe")
	}
}

func TestListShort(t *testing.T) {
	if got := listShort([]string{"a", "b"}); got != "a, b" {
		t.Fatalf("got %q", got)
	}
	names := []string{"1", "2", "3", "4", "5", "6", "7"}
	if got := listShort(names); got != "1, 2, 3, 4, 5 and 2 more" {
		t.Fatalf("got %q", got)
	}
}
