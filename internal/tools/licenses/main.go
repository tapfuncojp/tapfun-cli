// Command licenses writes THIRD_PARTY_LICENSES: the license texts of Go and of
// every module linked into tpfn on any of the release platforms.
//
//	go run ./internal/tools/licenses > THIRD_PARTY_LICENSES
//
// CI checks that the committed file is up to date.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type module struct{ path, version, dir string }

func main() {
	mods := map[string]module{}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}", "./cmd/tpfn")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			fail(err)
		}
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) != 3 || f[0] == "github.com/tapfuncojp/tapfun-cli" {
				continue
			}
			mods[f[0]] = module{f[0], f[1], f[2]}
		}
	}
	paths := make([]string, 0, len(mods))
	for p := range mods {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var b strings.Builder
	b.WriteString("tpfn includes the following software. Their licenses follow.\n\n")
	section(&b, "Go (the standard library and runtime)", "https://go.dev", filepath.Join(goroot(), "LICENSE"))
	for _, p := range paths {
		m := mods[p]
		files := noticeFiles(m.dir)
		if len(files) == 0 {
			fail(fmt.Errorf("no license file in %s", m.dir))
		}
		// no version in the title, so that a dependency update does not change
		// this file unless the license itself changes
		section(&b, m.path, "https://"+m.path, files...)
	}
	fmt.Print(b.String())
}

func goroot() string {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return runtime.GOROOT()
	}
	return strings.TrimSpace(string(out))
}

// noticeFiles are the LICENSE and NOTICE files at the top of a module.
func noticeFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		fail(err)
	}
	var files []string
	for _, e := range entries {
		n := strings.ToUpper(e.Name())
		if !e.IsDir() && (strings.HasPrefix(n, "LICENSE") || strings.HasPrefix(n, "LICENCE") || strings.HasPrefix(n, "COPYING") || strings.HasPrefix(n, "NOTICE")) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	return files
}

func section(b *strings.Builder, title, url string, files ...string) {
	b.WriteString(strings.Repeat("=", 78) + "\n")
	b.WriteString(title + "\n" + url + "\n")
	b.WriteString(strings.Repeat("=", 78) + "\n\n")
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			fail(err)
		}
		b.WriteString(strings.TrimRight(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") + "\n\n")
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "licenses:", err)
	os.Exit(1)
}
