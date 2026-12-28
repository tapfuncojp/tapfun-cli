// Package zipcheck checks a build zip before it is uploaded, with the same
// rules as the Publisher Console and the TapFun uploader.
package zipcheck

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MinSize is the smallest zip TapFun accepts.
const MinSize = 5 * 1024 * 1024

// Finding is one problem. Code is stable; Message is for people.
type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Report is the result of Check.
type Report struct {
	File          string    `json:"file"`
	Size          int64     `json:"size"`
	Entries       int       `json:"entries"`
	Uncompressed  uint64    `json:"uncompressed"`
	TopFolder     string    `json:"topFolder,omitempty"`
	ExeCandidates []string  `json:"exeCandidates"`
	Engine        string    `json:"engine,omitempty"`
	Expected      string    `json:"expected,omitempty"` // <folder>/<exe> the app is set up with
	OK            bool      `json:"ok"`
	Errors        []Finding `json:"errors"`
	Warnings      []Finding `json:"warnings"`
}

// Options are what the app is set up with in TapFun. Empty values skip the
// checks that need them.
type Options struct {
	Type   string // car or ubitus
	Folder string
	Exe    string
	NoExe  bool // Ubitus apps may be uploaded without an exe
}

type entry struct {
	name string
	size uint64
}

var junkDirs = map[string]bool{"__MACOSX": true}
var junkFiles = map[string]bool{".DS_Store": true, "Thumbs.db": true, "desktop.ini": true}
var archiveExt = []string{".zip", ".rar", ".7z", ".tar", ".gz", ".tgz"}

// Executables that are not the game itself.
var notMainExe = []string{
	"unitycrashhandler", "crashreportclient", "vc_redist", "vcredist", "dxsetup", "dxwebsetup",
	"ue4prereqsetup", "ueprereqsetup", "unins", "setup", "installer", "dotnet", "ndp", "oalinst",
	"physx", "easyanticheat", "notification_helper", "zfgamebrowser", "cefsharp", "crashpad", "apphost", "createdump",
}

// Check inspects the zip at file.
func Check(file string, opt Options) (*Report, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	r := &Report{File: file, Size: st.Size(), ExeCandidates: []string{}, Errors: []Finding{}, Warnings: []Finding{}}
	bad := func(code, format string, a ...any) {
		r.Errors = append(r.Errors, Finding{code, fmt.Sprintf(format, a...)})
	}
	warn := func(code, format string, a ...any) {
		r.Warnings = append(r.Warnings, Finding{code, fmt.Sprintf(format, a...)})
	}

	if !strings.EqualFold(path.Ext(file), ".zip") {
		bad("not_zip", "the file name must end with .zip")
	}
	if st.Size() < MinSize {
		bad("too_small", "the zip is %d bytes; TapFun accepts 5 MB or more", st.Size())
	}
	zr, err := zip.OpenReader(file)
	if err != nil {
		if errors.Is(err, zip.ErrFormat) {
			bad("not_zip", "the file is not a zip archive")
			return finish(r), nil
		}
		return nil, err
	}
	defer zr.Close()

	var files []entry
	junk := map[string]bool{}
	nonUTF8 := []string{}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if f.Flags&0x1 != 0 || f.Method == 99 {
			bad("encrypted", "the zip is password-protected or encrypted (%s)", name)
		}
		// The cloud reads names as UTF-8 whether or not the zip marks them as
		// UTF-8, so this does not look at the flag (f.NonUTF8).
		if !utf8.ValidString(f.Name) {
			nonUTF8 = append(nonUTF8, strings.Trim(strconv.QuoteToASCII(name), `"`))
		}
		parts := strings.Split(name, "/")
		isJunk := false
		for _, p := range parts {
			if junkDirs[p] {
				junk[p], isJunk = true, true
			}
		}
		if junkFiles[parts[len(parts)-1]] {
			junk[parts[len(parts)-1]], isJunk = true, true
		}
		if strings.HasSuffix(name, "/") || isJunk {
			continue
		}
		files = append(files, entry{name, f.UncompressedSize64})
		r.Uncompressed += f.UncompressedSize64
	}
	r.Entries = len(files)
	if len(junk) > 0 {
		warn("junk", "the zip contains files that are not needed: %s", listShort(keys(junk)))
	}
	if len(nonUTF8) > 0 {
		add := bad
		if opt.Type == "ubitus" {
			add = warn
		}
		add("non_utf8", "these file names are not UTF-8: %s; they are garbled in the cloud and the game cannot find the files. Zip again with UTF-8 names (7-Zip: 7z a -mcu=on MyGame.zip MyGame). The zip feature built into Japanese Windows writes Shift_JIS names", listShort(nonUTF8))
	}

	tops := map[string]bool{}
	for _, f := range files {
		tops[strings.Split(f.name, "/")[0]] = true
	}
	if len(tops) == 1 {
		t := keys(tops)[0]
		dir := true
		for _, f := range files {
			if !strings.HasPrefix(f.name, t+"/") {
				dir = false
			}
		}
		if dir {
			r.TopFolder = t
		}
	}
	if len(files) > 0 && r.TopFolder == "" {
		names := []string{}
		for t := range tops {
			n := t
			for _, f := range files {
				if strings.HasPrefix(f.name, t+"/") {
					n = t + "/"
					break
				}
			}
			names = append(names, n)
		}
		sort.Strings(names)
		if len(names) > 3 {
			names = append(names[:3], "…")
		}
		bad("no_top_folder", "the top of the zip must be exactly one folder with the game in it; found: %s", listShort(names))
	}

	var allExe, mainExe, nested []string
	for _, f := range files {
		lower := strings.ToLower(f.name)
		for _, x := range archiveExt {
			if strings.HasSuffix(lower, x) {
				nested = append(nested, f.name)
			}
		}
		if strings.HasSuffix(lower, ".exe") {
			allExe = append(allExe, f.name)
			base := strings.ToLower(path.Base(f.name))
			isMain := true
			for _, x := range notMainExe {
				if strings.HasPrefix(base, x) {
					isMain = false
				}
			}
			if isMain {
				mainExe = append(mainExe, f.name)
			}
		}
	}
	if len(mainExe) > 0 {
		depth := 1 << 30
		for _, n := range mainExe {
			depth = min(depth, strings.Count(n, "/"))
		}
		for _, n := range mainExe {
			if strings.Count(n, "/") == depth {
				r.ExeCandidates = append(r.ExeCandidates, n)
			}
		}
	}
	if len(allExe) == 0 && !opt.NoExe {
		if len(nested) > 0 && len(nested) == len(files) {
			bad("nested_only", "the zip only contains other archives; put the game files in the zip directly")
		} else {
			bad("no_exe", "the zip contains no .exe")
		}
	} else if len(nested) > 0 {
		n := []string{}
		for i, x := range nested {
			if i == 3 {
				break
			}
			n = append(n, path.Base(x))
		}
		warn("nested", "the zip contains other archives (%s); they are not extracted", listShort(n))
	}
	for _, n := range r.ExeCandidates {
		if !isASCII(n) {
			bad("non_ascii_path", "the folder and exe names up to the game exe must be ASCII (%s)", n)
		}
	}
	if len(r.ExeCandidates) > 1 {
		warn("multi_exe", "several exe files could be the game: %s", listShort(r.ExeCandidates))
	}
	if st.Size() > 4<<30 {
		warn("large", "the zip is over 4 GB; processing after the upload can take 30 minutes or more")
	}

	// The app's folder and exe, as set in TapFun.
	folder := strings.Trim(strings.ReplaceAll(opt.Folder, `\`, "/"), "/")
	if opt.Exe != "" || folder != "" {
		want := opt.Exe
		if folder != "" {
			want = folder + "/" + opt.Exe
		}
		r.Expected = want
		if !opt.NoExe {
			found := false
			for _, f := range files {
				l := strings.ToLower(f.name)
				if (opt.Exe != "" && l == strings.ToLower(want)) || (opt.Exe == "" && strings.HasPrefix(l, strings.ToLower(want))) {
					found = true
				}
			}
			if !found {
				bad("exe_not_found", "%s is not in the zip (the app is set up with this folder and exe; use the same names for every build)", want)
			}
		}
		if opt.Type == "car" && folder != "" {
			first := strings.ToLower(strings.Split(folder, "/")[0])
			others := []string{}
			for t := range tops {
				if strings.ToLower(t) != first {
					others = append(others, t)
				}
			}
			sort.Strings(others)
			if len(others) > 0 && r.TopFolder == "" {
				// The same problem as no_top_folder, said with the app's folder name.
				kept := r.Errors[:0]
				for _, f := range r.Errors {
					if f.Code != "no_top_folder" {
						kept = append(kept, f)
					}
				}
				r.Errors = kept
				bad("other_top_entries", "the top of the zip has something other than %s/ (%s); put everything inside %s/", folder, listShort(others), folder)
			}
		}
	}
	r.Engine = guessEngine(files)
	return finish(r), nil
}

// listShort lists the first few names and says how many more there are, so
// that a zip with hundreds of loose files gives a readable message.
func listShort(names []string) string {
	const show = 5
	if len(names) <= show {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:show], ", "), len(names)-show)
}

func finish(r *Report) *Report {
	r.OK = len(r.Errors) == 0
	return r
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7f {
			return false
		}
	}
	return true
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func guessEngine(files []entry) string {
	has := func(test func(string) bool) bool {
		for _, f := range files {
			if test(strings.ToLower(f.name)) {
				return true
			}
		}
		return false
	}
	suffix := func(s string) func(string) bool { return func(n string) bool { return strings.HasSuffix(n, s) } }
	contains := func(s string) func(string) bool { return func(n string) bool { return strings.Contains(n, s) } }
	switch {
	case has(suffix("unityplayer.dll")):
		return "Unity"
	case has(contains("/engine/binaries/win64/")) || has(suffix("-win64-shipping.exe")):
		return "Unreal Engine"
	case has(suffix(".pck")) && has(suffix(".exe")):
		return "Godot"
	case has(suffix("resources/app.asar")) || has(contains("/resources/app/")):
		return "Electron"
	case has(suffix("www/js/rpg_core.js")) || has(suffix("js/rmmz_core.js")):
		return "RPG Maker"
	case has(suffix("data.win")):
		return "GameMaker"
	case has(contains("tyrano/")):
		return "TyranoScript"
	case has(suffix("nw.pak")) || has(suffix("nw_elf.dll")):
		return "NW.js"
	}
	return ""
}
