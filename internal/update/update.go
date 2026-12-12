// Package update asks GitHub for the latest published release and compares
// it with the running version.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"tidyunpack/internal/appinfo"
)

// LatestURL is the GitHub API endpoint of the latest release (drafts and
// prereleases excluded). A variable so tests can point it elsewhere.
var LatestURL = "https://api.github.com/repos/" + appinfo.Repo + "/releases/latest"

// Timeout bounds the whole request.
const Timeout = 10 * time.Second

var (
	// ErrNoRelease: the repository has no published release yet.
	ErrNoRelease = errors.New("no release published")
	// ErrRateLimited: GitHub refused the anonymous request (60 per hour per IP).
	ErrRateLimited = errors.New("rate limited")
)

// Release is the part of a GitHub release the app uses.
type Release struct {
	Tag string `json:"tag_name"` // "v1.2.3"
	URL string `json:"html_url"` // release page
}

// Result of a check.
type Result struct {
	Release
	// Newer: Release is newer than the running version. False also when the
	// running version is not comparable (a "dev" build); see Comparable.
	Newer bool
	// Comparable: the running version is a valid semantic version.
	Comparable bool
}

// Check fetches the latest release and compares it with current (the app
// version without "v", e.g. "1.2.3", a pseudo-version or "dev").
func Check(ctx context.Context, current string) (Result, error) {
	slog.Debug("checking for updates", "url", LatestURL, "current", current)
	rel, err := Latest(ctx, current)
	if err != nil {
		slog.Warn("update check failed", "err", err)
		return Result{}, err
	}
	cur := "v" + strings.TrimPrefix(current, "v")
	r := Result{Release: rel, Comparable: semver.IsValid(cur)}
	r.Newer = r.Comparable && semver.Compare(rel.Tag, cur) > 0
	slog.Info("update check done", "latest", rel.Tag, "current", current, "newer", r.Newer, "comparable", r.Comparable)
	return r, nil
}

// Latest fetches the latest release; current goes into the User-Agent.
func Latest(ctx context.Context, current string) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, LatestURL, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", appinfo.ID+"/"+current) // required by GitHub
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return Release{}, ErrNoRelease
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return Release{}, ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return Release{}, fmt.Errorf("unexpected HTTP status %s", resp.Status)
	}
	var rel Release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return Release{}, fmt.Errorf("decode release: %w", err)
	}
	if !semver.IsValid(rel.Tag) {
		return Release{}, fmt.Errorf("invalid release tag %q", rel.Tag)
	}
	if rel.URL == "" {
		rel.URL = appinfo.HomepageURL + "/releases/latest"
	}
	return rel, nil
}
