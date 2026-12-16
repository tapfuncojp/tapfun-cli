// Package version holds build information. GoReleaser sets these with -ldflags;
// for `go install` builds they come from the module's build info.
package version

import "runtime/debug"

var (
	Version = ""
	Commit  = ""
	Date    = ""
)

// Get returns the version string, e.g. "v0.1.0" or "(devel)".
func Get() string {
	if Version != "" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

// Revision returns the VCS commit the binary was built from, if known.
func Revision() string {
	if Commit != "" {
		return Commit
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}
