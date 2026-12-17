// Package version holds build metadata. Release builds set these through
// -ldflags from the semantic-release version (see .github/workflows/release.yml).
package version

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)
