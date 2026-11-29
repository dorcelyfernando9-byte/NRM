package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"nrm/internal/registry"
	"nrm/internal/sysinfo"
)

const DefaultBaseURL = "https://api.github.com"

// Repo represents a GitHub repository returned by topic/language search.
type Repo struct {
	FullName    string   `json:"full_name"`
	Description string   `json:"description"`
	Language    string   `json:"language"`
	Stars       int      `json:"stargazers_count"`
	HTMLURL     string   `json:"html_url"`
	Topics      []string `json:"topics"`
}

// Release represents a GitHub Release with its downloadable assets.
type Release struct {
	TagName string  `json:"tag_name"`
	Name    string  `json:"name"`
	Assets  []Asset `json:"assets"`
}

// Asset represents a single file attached to a GitHub Release.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	ContentType        string `json:"content_type"`
}

// Client queries GitHub REST API for programming-language discovery and release downloads.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Token   string
}

// NewClient creates a GitHub API client, optionally using GITHUB_TOKEN if present.
func NewClient() *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		Token:   os.Getenv("GITHUB_TOKEN"),
	}
}

// SearchLanguages searches GitHub repositories tagged with a topic (default "programming-language").
func (c *Client) SearchLanguages(ctx context.Context, topic, query string, limit int) ([]Repo, error) {
	if topic == "" {
		topic = "programming-language"
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}

	q := fmt.Sprintf("topic:%s", topic)
	if strings.TrimSpace(query) != "" {
		q = q + " " + strings.TrimSpace(query)
	}

	endpoint := fmt.Sprintf("%s/search/repositories?q=%s&sort=stars&order=desc&per_page=%d",
		strings.TrimRight(c.BaseURL, "/"),
		url.QueryEscape(q),
		limit,
	)

	var payload struct {
		Items []Repo `json:"items"`
	}
	if err := c.getJSON(ctx, endpoint, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

// FetchRelease retrieves either the latest release or a specific tag release for owner/repo.
func (c *Client) FetchRelease(ctx context.Context, ownerRepo, tag string) (Release, error) {
	ownerRepo = strings.Trim(ownerRepo, "/")
	parts := strings.Split(ownerRepo, "/")
	if len(parts) != 2 || !isValidRepoSegment(parts[0]) || !isValidRepoSegment(parts[1]) {
		return Release{}, fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", ownerRepo)
	}

	base := strings.TrimRight(c.BaseURL, "/")
	var endpoint string
	if tag == "" || tag == "latest" {
		endpoint = fmt.Sprintf("%s/repos/%s/%s/releases/latest", base, url.PathEscape(parts[0]), url.PathEscape(parts[1]))
	} else {
		endpoint = fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", base, url.PathEscape(parts[0]), url.PathEscape(parts[1]), url.PathEscape(tag))
	}

	var rel Release
	if err := c.getJSON(ctx, endpoint, &rel); err != nil {
		return Release{}, err
	}
	return rel, nil
}

// ResolveArtifact finds the release asset matching the user's OS/Arch and builds a registry.Artifact.
func (c *Client) ResolveArtifact(ctx context.Context, ownerRepo, tag string, info sysinfo.Info) (registry.Artifact, error) {
	rel, err := c.FetchRelease(ctx, ownerRepo, tag)
	if err != nil {
		return registry.Artifact{}, err
	}

	candidates := make([]sysinfo.AssetCandidate, 0, len(rel.Assets))
	for _, a := range rel.Assets {
		candidates = append(candidates, sysinfo.AssetCandidate{
			Name:        a.Name,
			URL:         a.BrowserDownloadURL,
			Size:        a.Size,
			ContentType: a.ContentType,
		})
	}

	matched, err := sysinfo.MatchAsset(candidates, info)
	if err != nil {
		return registry.Artifact{}, fmt.Errorf("%s@%s: %w", ownerRepo, rel.TagName, err)
	}
	if matched.URL == "" {
		return registry.Artifact{}, fmt.Errorf("%s@%s: matched asset %q has empty download URL", ownerRepo, rel.TagName, matched.Name)
	}

	toolName := ownerRepo
	if idx := strings.LastIndex(ownerRepo, "/"); idx >= 0 {
		toolName = ownerRepo[idx+1:]
	}
	version := strings.TrimPrefix(rel.TagName, "v")
	if version == "" {
		version = "latest"
	}

	return registry.Artifact{
		Tool:        toolName,
		Version:     version,
		OS:          info.OS,
		Arch:        info.Arch,
		URL:         matched.URL,
		ArchiveType: sysinfo.ArchiveTypeFromName(matched.Name),
		BinDir:      "bin",
	}, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nrm-nova-runtime-manager/0.2")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("GitHub API rate limit or access denied (HTTP %d); set GITHUB_TOKEN to increase limits", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub API error: HTTP %d on %s", resp.StatusCode, endpoint)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func isValidRepoSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return !strings.ContainsAny(s, " \t\r\n?#\\/")
}
