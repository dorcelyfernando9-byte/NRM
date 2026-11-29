package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"nrm/internal/semver"
)

// VersionFetcher queries upstream release feeds for available runtime versions.
type VersionFetcher struct {
	HTTP      *http.Client
	Endpoints map[string]string
}

// NewVersionFetcher creates a VersionFetcher with default upstream URLs.
func NewVersionFetcher() *VersionFetcher {
	return &VersionFetcher{
		HTTP: &http.Client{Timeout: 15 * time.Second},
		Endpoints: map[string]string{
			"go":   "https://go.dev/dl/?mode=json",
			"node": "https://nodejs.org/dist/index.json",
			"bun":  "https://api.github.com/repos/oven-sh/bun/releases?per_page=20",
			"rust": "https://api.github.com/repos/rust-lang/rust/releases?per_page=20",
		},
	}
}

// ResolveConstraint resolves a version or constraint (latest, lts, ^1.24, ~22.0, 1.24)
// to a concrete version string. Exact 3-part versions pass through without network calls.
func (vf *VersionFetcher) ResolveConstraint(ctx context.Context, tool, versionOrConstraint string) (string, error) {
	if !semver.IsConstraint(versionOrConstraint) {
		return strings.TrimPrefix(strings.TrimSpace(versionOrConstraint), "v"), nil
	}
	avail, ltsAvail, err := vf.ListVersions(ctx, tool)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(versionOrConstraint) == "lts" && len(ltsAvail) > 0 {
		return semver.ResolveBest("latest", ltsAvail)
	}
	return semver.ResolveBest(versionOrConstraint, avail)
}

// Latest returns the newest stable version available for a built-in runtime.
func (vf *VersionFetcher) Latest(ctx context.Context, tool string) (string, error) {
	avail, _, err := vf.ListVersions(ctx, tool)
	if err != nil {
		return "", err
	}
	return semver.ResolveBest("latest", avail)
}

// ListVersions returns available stable versions (and LTS versions when applicable).
func (vf *VersionFetcher) ListVersions(ctx context.Context, tool string) ([]string, []string, error) {
	url, ok := vf.Endpoints[tool]
	if !ok {
		return nil, nil, fmt.Errorf("upstream version feed not available for %q", tool)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "nrm-nova-runtime-manager/0.3")
	if strings.Contains(url, "github.com") {
		req.Header.Set("Accept", "application/vnd.github+json")
		if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}

	resp, err := vf.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("HTTP %d fetching versions for %s", resp.StatusCode, tool)
	}

	switch tool {
	case "go":
		var releases []struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
			return nil, nil, err
		}
		var out []string
		for _, r := range releases {
			if r.Stable {
				out = append(out, strings.TrimPrefix(r.Version, "go"))
			}
		}
		return out, nil, nil

	case "node":
		var releases []struct {
			Version string `json:"version"`
			LTS     any    `json:"lts"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
			return nil, nil, err
		}
		var all, lts []string
		for _, r := range releases {
			v := strings.TrimPrefix(r.Version, "v")
			all = append(all, v)
			if s, ok := r.LTS.(string); ok && s != "" {
				lts = append(lts, v)
			}
		}
		return all, lts, nil

	default: // GitHub releases (bun, rust)
		var releases []struct {
			TagName    string `json:"tag_name"`
			Prerelease bool   `json:"prerelease"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
			return nil, nil, err
		}
		var out []string
		for _, r := range releases {
			if r.Prerelease {
				continue
			}
			v := strings.TrimPrefix(r.TagName, "bun-v")
			v = strings.TrimPrefix(v, "v")
			out = append(out, v)
		}
		return out, nil, nil
	}
}
