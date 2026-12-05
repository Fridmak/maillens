package main

import "fmt"

// Set by the linker at build time; see scripts/ci/build.sh.
var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

// versionInfo returns the build identity printed by -version.
func versionInfo() string {
	return fmt.Sprintf("maillens %s (commit %s, built %s)", version, commit, buildDate)
}
