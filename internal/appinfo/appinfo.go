// Package appinfo holds the application's identity: its display name,
// machine-friendly identifiers and project URLs. Use these instead of
// spelling the name out anywhere else.
package appinfo

const (
	// Name is the human-readable product name shown in the UI.
	Name = "Tidy Unpack"
	// ID is the lower-case slug used for file names (exe, settings file,
	// license file, temp directories).
	ID = "tidy-unpack"
	// Key is the identifier without separators, used as a registry key.
	Key = "TidyUnpack"

	// Repo is the GitHub "owner/name" of the project.
	Repo = "du33169/" + ID

	// HomepageURL is the project page; IssuesURL is where feedback goes.
	HomepageURL = "https://github.com/" + Repo
	IssuesURL   = HomepageURL + "/issues"
)
