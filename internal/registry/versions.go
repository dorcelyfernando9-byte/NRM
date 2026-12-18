package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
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
		HTTP: &http.Client{Timeout: 20 * time.Second},
		Endpoints: map[string]string{
			"go":     "https://go.dev/dl/?mode=json",
			"node":   "https://nodejs.org/dist/index.json",
			"bun":    "https://api.github.com/repos/oven-sh/bun/releases?per_page=30",
			"rust":   "https://api.github.com/repos/rust-lang/rust/releases?per_page=30",
			"python": "https://api.github.com/repos/astral-sh/python-build-standalone/releases?per_page=20",
			"zig":    "https://api.github.com/repos/ziglang/zig/releases?per_page=20",
			"deno":   "https://api.github.com/repos/denoland/deno/releases?per_page=30",
			"java":   "https://api.adoptium.net/v3/info/release_versions?release_type=ga&page_size=50&project=jdk&sort_order=DESC",
			"dotnet": "https://dotnetcli.blob.core.windows.net/dotnet/release-metadata/releases-index.json",
			"ruby":   "https://api.github.com/repos/ruby/ruby/releases?per_page=30",
			"php":    "https://api.github.com/repos/php/php-src/tags?per_page=40",
			"lua":    "https://api.github.com/repos/lua/lua/tags?per_page=30",
			"elixir": "https://api.github.com/repos/elixir-lang/elixir/releases?per_page=30",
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
	req.Header.Set("User-Agent", "nrm-nova-runtime-manager/0.5")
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
		return vf.parseGo(resp)
	case "node":
		return vf.parseNode(resp)
	case "python":
		return vf.parsePythonAssets(resp)
	case "java":
		return vf.parseJavaAdoptium(resp)
	case "dotnet":
		return vf.parseDotnetIndex(resp)
	case "php", "lua":
		return vf.parseGitHubTags(resp)
	default:
		return vf.parseGitHubReleases(resp, tool)
	}
}

func (vf *VersionFetcher) parseGo(resp *http.Response) ([]string, []string, error) {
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
}

func (vf *VersionFetcher) parseNode(resp *http.Response) ([]string, []string, error) {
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
}

func (vf *VersionFetcher) parseGitHubReleases(resp *http.Response, tool string) ([]string, []string, error) {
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
		v := r.TagName
		v = strings.TrimPrefix(v, "bun-v")
		v = strings.TrimPrefix(v, "v")
		if tool == "ruby" {
			v = strings.ReplaceAll(v, "_", ".")
		}
		out = append(out, v)
	}
	return out, nil, nil
}

func (vf *VersionFetcher) parseGitHubTags(resp *http.Response) ([]string, []string, error) {
	var tags []struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return nil, nil, err
	}
	var out []string
	re := regexp.MustCompile(`^v?\d+\.\d+`)
	for _, t := range tags {
		name := strings.TrimPrefix(t.Name, "php-")
		name = strings.TrimPrefix(name, "v")
		if re.MatchString(name) && !strings.Contains(name, "RC") && !strings.Contains(name, "alpha") && !strings.Contains(name, "beta") {
			out = append(out, name)
		}
	}
	return out, nil, nil
}

func (vf *VersionFetcher) parsePythonAssets(resp *http.Response) ([]string, []string, error) {
	var releases []struct {
		Prerelease bool `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	var out []string
	re := regexp.MustCompile(`^cpython-(\d+\.\d+\.\d+)`)
	for _, rel := range releases {
		if rel.Prerelease {
			continue
		}
		for _, a := range rel.Assets {
			if !strings.Contains(a.Name, "install_only") {
				continue
			}
			m := re.FindStringSubmatch(a.Name)
			if len(m) == 2 && !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	return out, nil, nil
}

func (vf *VersionFetcher) parseJavaAdoptium(resp *http.Response) ([]string, []string, error) {
	var payload struct {
		Versions []struct {
			Major          int    `json:"major"`
			OpenJDKVersion string `json:"openjdk_version"`
		} `json:"versions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	var all, lts []string
	ltsMajors := map[int]bool{8: true, 11: true, 17: true, 21: true, 25: true}
	for _, v := range payload.Versions {
		s := fmt.Sprintf("%d", v.Major)
		if !seen[s] {
			seen[s] = true
			all = append(all, s)
			if ltsMajors[v.Major] {
				lts = append(lts, s)
			}
		}
	}
	return all, lts, nil
}

func (vf *VersionFetcher) parseDotnetIndex(resp *http.Response) ([]string, []string, error) {
	var payload struct {
		ReleasesIndex []struct {
			ChannelVersion string `json:"channel-version"`
			LatestSDK      string `json:"latest-sdk"`
			SupportPhase   string `json:"support-phase"`
			ReleaseType    string `json:"release-type"`
		} `json:"releases-index"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, nil, err
	}
	var all, lts []string
	for _, ch := range payload.ReleasesIndex {
		if ch.LatestSDK == "" {
			continue
		}
		all = append(all, ch.LatestSDK)
		if ch.ReleaseType == "lts" || ch.SupportPhase == "active" {
			lts = append(lts, ch.LatestSDK)
		}
	}
	return all, lts, nil
}
