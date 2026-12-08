package cli

import "fmt"

// Build metadata is injected at release time via
// -ldflags "-X github.com/evsamsonov/fotorefile/internal/cli.version=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func versionString() string {
	return fmt.Sprintf("%s (commit %s, built %s)", version, commit, date)
}
