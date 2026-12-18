package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nrm/internal/sysinfo"
)

func TestSearchLanguagesAndResolveArtifact(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/repositories":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []Repo{
					{
						FullName:    "ziglang/zig",
						Description: "General-purpose programming language",
						Language:    "Zig",
						Stars:       35000,
						Topics:      []string{"programming-language", "compiler"},
					},
				},
			})
		case "/repos/ziglang/zig/releases/latest":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v0.14.0",
				Assets: []Asset{
					{Name: "zig-linux-x86_64-0.14.0.tar.gz", BrowserDownloadURL: "https://example.com/zig-linux.tar.gz", Size: 1024},
					{Name: "zig-macos-aarch64-0.14.0.tar.gz", BrowserDownloadURL: "https://example.com/zig-mac.tar.gz", Size: 1024},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient()
	client.BaseURL = srv.URL

	repos, err := client.SearchLanguages(context.Background(), "programming-language", "zig", 10)
	if err != nil {
		t.Fatalf("SearchLanguages: %v", err)
	}
	if len(repos) != 1 || repos[0].FullName != "ziglang/zig" {
		t.Fatalf("unexpected repos: %+v", repos)
	}

	art, err := client.ResolveArtifact(context.Background(), "ziglang/zig", "latest", sysinfo.Info{
		OS:   "linux",
		Arch: "amd64",
		Libc: "glibc",
	})
	if err != nil {
		t.Fatalf("ResolveArtifact: %v", err)
	}
	if art.Tool != "zig" || art.Version != "0.14.0" || art.URL != "https://example.com/zig-linux.tar.gz" {
		t.Fatalf("unexpected artifact: %+v", art)
	}
}

func TestGitHubEdgeCasesAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/tool/releases/tags/v1.2.3":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v1.2.3",
				Assets: []Asset{
					{Name: "tool-linux-amd64", BrowserDownloadURL: "https://example.com/tool-bin"},
				},
			})
		case "/repos/org/ratelimit/releases/latest":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient()
	client.Token = "" // ignore any GITHUB_TOKEN in the host environment
	client.BaseURL = srv.URL

	// Specific tag + raw binary
	art, err := client.ResolveArtifact(context.Background(), "org/tool", "v1.2.3", sysinfo.Info{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("ResolveArtifact tag: %v", err)
	}
	if art.Version != "1.2.3" || art.ArchiveType != "raw" {
		t.Fatalf("unexpected tagged raw artifact: %+v", art)
	}

	// Invalid owner/repo variants
	for _, bad := range []string{"invalid-repo", "a/b/c", "../repo", "org/repo?x=1", "org/.."} {
		if _, err := client.FetchRelease(context.Background(), bad, "latest"); err == nil {
			t.Fatalf("expected error for invalid owner/repo %q", bad)
		}
	}

	// Rate limit 429
	_, err = client.FetchRelease(context.Background(), "org/ratelimit", "latest")
	if err == nil || !strings.Contains(err.Error(), "GITHUB_TOKEN") {
		t.Fatalf("expected rate-limit error mentioning GITHUB_TOKEN, got: %v", err)
	}

	// 404 Not Found
	if _, err := client.FetchRelease(context.Background(), "org/missing", "latest"); err == nil {
		t.Fatalf("expected 404 error")
	}
}
