package registry

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"nrm/internal/config"
)

// Artifact describes a downloadable toolchain archive for the current OS/Arch.
type Artifact struct {
	Tool            string
	Version         string
	OS              string
	Arch            string
	URL             string
	ArchiveType     string // "tar.gz", "zip", "raw"
	BinDir          string // relative path inside extracted root where binaries live
	StripPrefix     int    // number of leading path components to strip (0 = auto-detect single root dir)
	SourceBuildHint string // non-empty when the archive contains source code requiring manual compilation
	BuildKind       string // optional automatic source build pipeline (e.g. "lua-make")
}

// Provider resolves a tool+version to a concrete downloadable Artifact.
type Provider interface {
	Name() string
	Description() string
	Resolve(version, goos, goarch string) (Artifact, error)
}

// Registry holds built-in and user-defined declarative plugin providers.
type Registry struct {
	providers map[string]Provider
}

// New creates a Registry preloaded with built-in ecosystems and optional project/global plugins.
func New(pluginsDir string, projectPlugins map[string]config.PluginSpec) *Registry {
	r := &Registry{
		providers: map[string]Provider{},
	}

	builtins := []Provider{
		goProvider{},
		nodeProvider{},
		rustProvider{},
		bunProvider{},
		pythonProvider{},
		zigProvider{},
		denoProvider{},
		javaProvider{},
		dotnetProvider{},
		rubyProvider{},
		phpProvider{},
		luaProvider{},
		elixirProvider{},
	}
	for _, p := range builtins {
		r.providers[p.Name()] = p
	}

	// Load global declarative plugins from ~/.nrm/plugins/*.toml
	if pluginsDir != "" {
		entries, err := os.ReadDir(pluginsDir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
					continue
				}
				data, err := os.ReadFile(filepath.Join(pluginsDir, e.Name()))
				if err != nil {
					continue
				}
				doc, err := config.ParseTOML(string(data))
				if err != nil {
					continue
				}
				name := strings.TrimSuffix(e.Name(), ".toml")
				kv := doc.Sections[""]
				spec := config.PluginSpec{
					URLTemplate: fmt.Sprint(kv["url"]),
					BinDir:      strOrDefault(kv["bin_dir"], "bin"),
					ArchiveType: strOrDefault(kv["archive"], "tar.gz"),
					Description: strOrDefault(kv["desc"], "Custom global plugin"),
				}
				if spec.URLTemplate != "" && spec.URLTemplate != "<nil>" {
					r.providers[name] = templateProvider{name: name, spec: spec}
				}
			}
		}
	}

	// Project-level plugins override global/built-in definitions.
	for name, spec := range projectPlugins {
		if spec.URLTemplate != "" {
			r.providers[name] = templateProvider{name: name, spec: spec}
		}
	}

	return r
}

func strOrDefault(v any, def string) string {
	if v == nil {
		return def
	}
	s := fmt.Sprint(v)
	if s == "" || s == "<nil>" {
		return def
	}
	return s
}

// List returns all registered provider names and descriptions.
func (r *Registry) List() []Provider {
	out := make([]Provider, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, p)
	}
	return out
}

// Resolve resolves tool@version for the host OS/Arch.
func (r *Registry) Resolve(tool, version string) (Artifact, error) {
	p, ok := r.providers[tool]
	if !ok {
		return Artifact{}, fmt.Errorf("unknown tool %q (add a [plugins.%s] section in nrm.toml or ~/.nrm/plugins/%s.toml)", tool, tool, tool)
	}
	return p.Resolve(version, runtime.GOOS, runtime.GOARCH)
}

// --- Built-in Providers ---

type goProvider struct{}

func (goProvider) Name() string        { return "go" }
func (goProvider) Description() string { return "Go programming language toolchain" }
func (goProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	ext := "tar.gz"
	archType := "tar.gz"
	if goos == "windows" {
		ext = "zip"
		archType = "zip"
	}
	return Artifact{
		Tool:        "go",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://go.dev/dl/go%s.%s-%s.%s", version, goos, goarch, ext),
		ArchiveType: archType,
		BinDir:      "bin",
	}, nil
}

type nodeProvider struct{}

func (nodeProvider) Name() string        { return "node" }
func (nodeProvider) Description() string { return "Node.js JavaScript runtime & npm" }
func (nodeProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	osName := goos
	if osName == "windows" {
		osName = "win"
	}
	archName := map[string]string{
		"amd64": "x64",
		"arm64": "arm64",
	}[goarch]
	if archName == "" {
		archName = goarch
	}
	ext := "tar.gz"
	archType := "tar.gz"
	if goos == "windows" {
		ext = "zip"
		archType = "zip"
	}
	return Artifact{
		Tool:        "node",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://nodejs.org/dist/v%s/node-v%s-%s-%s.%s", version, version, osName, archName, ext),
		ArchiveType: archType,
		BinDir:      "bin",
	}, nil
}

type rustProvider struct{}

func (rustProvider) Name() string        { return "rust" }
func (rustProvider) Description() string { return "Rust compiler (rustc) & Cargo" }
func (rustProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	target := rustTarget(goos, goarch)
	if target == "" {
		return Artifact{}, fmt.Errorf("unsupported platform %s/%s for rust", goos, goarch)
	}
	return Artifact{
		Tool:        "rust",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://static.rust-lang.org/dist/rust-%s-%s.tar.gz", version, target),
		ArchiveType: "tar.gz",
		BinDir:      "rustc/bin",
	}, nil
}

func rustTarget(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "x86_64-unknown-linux-gnu"
	case "linux/arm64":
		return "aarch64-unknown-linux-gnu"
	case "darwin/amd64":
		return "x86_64-apple-darwin"
	case "darwin/arm64":
		return "aarch64-apple-darwin"
	case "windows/amd64":
		return "x86_64-pc-windows-msvc"
	case "windows/arm64":
		return "aarch64-pc-windows-msvc"
	default:
		return ""
	}
}

type bunProvider struct{}

func (bunProvider) Name() string        { return "bun" }
func (bunProvider) Description() string { return "Bun all-in-one JavaScript/TypeScript runtime" }
func (bunProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	archName := map[string]string{
		"amd64": "x64",
		"arm64": "aarch64",
	}[goarch]
	if archName == "" {
		archName = goarch
	}
	return Artifact{
		Tool:        "bun",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://github.com/oven-sh/bun/releases/download/bun-v%s/bun-%s-%s.zip", version, goos, archName),
		ArchiveType: "zip",
		BinDir:      ".",
	}, nil
}

type pythonProvider struct{}

func (pythonProvider) Name() string { return "python" }
func (pythonProvider) Description() string {
	return "Python standalone (astral-sh/python-build-standalone)"
}
func (pythonProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	target := rustTarget(goos, goarch)
	if target == "" {
		return Artifact{}, fmt.Errorf("unsupported platform %s/%s for python", goos, goarch)
	}
	// Resolve real asset URL from GitHub releases (includes +YYYYMMDD build tag).
	url, resolvedVer, err := resolvePythonStandaloneURL(version, target)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{
		Tool:        "python",
		Version:     resolvedVer,
		OS:          goos,
		Arch:        goarch,
		URL:         url,
		ArchiveType: "tar.gz",
		BinDir:      "bin",
	}, nil
}

// resolvePythonStandaloneURL finds a matching install_only asset from
// astral-sh/python-build-standalone releases via the GitHub API.
func resolvePythonStandaloneURL(wantVersion, target string) (url, resolvedVersion string, err error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/astral-sh/python-build-standalone/releases?per_page=15", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nrm-nova-runtime-manager/0.5")
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("python release lookup: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("python release lookup: HTTP %d", resp.StatusCode)
	}
	var releases []struct {
		TagName    string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return "", "", err
	}
	prefix := "cpython-" + wantVersion
	suffix := "-" + target + "-install_only.tar.gz"
	// Prefer exact version match, then prefix match (e.g. 3.12 matches 3.12.7+...).
	for _, rel := range releases {
		if rel.Prerelease {
			continue
		}
		for _, a := range rel.Assets {
			if !strings.HasSuffix(a.Name, suffix) {
				continue
			}
			if strings.HasPrefix(a.Name, prefix+"+") || strings.HasPrefix(a.Name, prefix+"-") || a.Name == prefix+suffix {
				// cpython-3.12.7+20241016-x86_64-... → version 3.12.7+20241016
				ver := strings.TrimPrefix(a.Name, "cpython-")
				ver = strings.TrimSuffix(ver, suffix)
				return a.BrowserDownloadURL, ver, nil
			}
		}
	}
	// Fallback: any install_only for this target whose version starts with wantVersion major.minor
	for _, rel := range releases {
		if rel.Prerelease {
			continue
		}
		for _, a := range rel.Assets {
			if strings.Contains(a.Name, wantVersion) && strings.HasSuffix(a.Name, suffix) && strings.HasPrefix(a.Name, "cpython-") {
				ver := strings.TrimPrefix(a.Name, "cpython-")
				ver = strings.TrimSuffix(ver, suffix)
				return a.BrowserDownloadURL, ver, nil
			}
		}
	}
	return "", "", fmt.Errorf("no python-build-standalone asset for %s on %s (try a fuller version like 3.12.7)", wantVersion, target)
}

type zigProvider struct{}

func (zigProvider) Name() string        { return "zig" }
func (zigProvider) Description() string { return "Zig programming language toolchain" }
func (zigProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	archName := map[string]string{
		"amd64": "x86_64",
		"arm64": "aarch64",
	}[goarch]
	if archName == "" {
		archName = goarch
	}
	osName := goos
	if goos == "darwin" {
		osName = "macos"
	}
	ext := "tar.xz"
	archType := "tar.xz"
	if goos == "windows" {
		ext = "zip"
		archType = "zip"
	}
	return Artifact{
		Tool:        "zig",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://ziglang.org/download/%s/zig-%s-%s-%s.%s", version, osName, archName, version, ext),
		ArchiveType: archType,
		BinDir:      ".",
	}, nil
}

type denoProvider struct{}

func (denoProvider) Name() string        { return "deno" }
func (denoProvider) Description() string { return "Deno JavaScript/TypeScript runtime" }
func (denoProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	target := map[string]string{
		"linux/amd64":   "x86_64-unknown-linux-gnu",
		"linux/arm64":   "aarch64-unknown-linux-gnu",
		"darwin/amd64":  "x86_64-apple-darwin",
		"darwin/arm64":  "aarch64-apple-darwin",
		"windows/amd64": "x86_64-pc-windows-msvc",
		"windows/arm64": "aarch64-pc-windows-msvc",
	}[goos+"/"+goarch]
	if target == "" {
		return Artifact{}, fmt.Errorf("unsupported platform %s/%s for deno", goos, goarch)
	}
	ext := "zip"
	if goos != "windows" {
		ext = "zip" // Deno ships zip for all platforms
	}
	return Artifact{
		Tool:        "deno",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://github.com/denoland/deno/releases/download/v%s/deno-%s.zip", version, target),
		ArchiveType: ext,
		BinDir:      ".",
	}, nil
}

type javaProvider struct{}

func (javaProvider) Name() string { return "java" }
func (javaProvider) Description() string {
	return "Eclipse Temurin (OpenJDK) — LTS & current releases"
}

// Resolve builds a download URL via the Adoptium API.
// Accepts versions like "21", "21.0.5", "17", "11", "8".
// The API endpoint redirects to the correct archive for the platform.
func (javaProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	// Extract major feature version (21 from "21.0.5+11" or "21")
	feature := version
	if idx := strings.IndexAny(version, ".-+"); idx > 0 {
		feature = version[:idx]
	}

	osName := map[string]string{
		"linux":   "linux",
		"darwin":  "mac",
		"windows": "windows",
	}[goos]
	if osName == "" {
		return Artifact{}, fmt.Errorf("unsupported OS %q for java", goos)
	}

	archName := map[string]string{
		"amd64": "x64",
		"arm64": "aarch64",
		"386":   "x86",
	}[goarch]
	if archName == "" {
		return Artifact{}, fmt.Errorf("unsupported arch %q for java", goarch)
	}

	ext := "tar.gz"
	archType := "tar.gz"
	if goos == "windows" {
		ext = "zip"
		archType = "zip"
	}

	// Adoptium v3 binary API — returns a redirect to the exact build.
	// Using /latest/{feature}/ga/... keeps URLs stable across patch releases.
	url := fmt.Sprintf(
		"https://api.adoptium.net/v3/binary/latest/%s/ga/%s/%s/jdk/hotspot/normal/eclipse?project=jdk",
		feature, osName, archName,
	)

	// If the user requested a full version (e.g. 21.0.5), prefer the versioned endpoint when possible.
	// For simplicity and reliability we stick to the "latest GA of that major" which is what most
	// people want. Full pin can still be done via a declarative plugin.
	_ = ext // used only for ArchiveType; the API serves the correct format

	return Artifact{
		Tool:        "java",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         url,
		ArchiveType: archType,
		BinDir:      "bin",
	}, nil
}

type dotnetProvider struct{}

func (dotnetProvider) Name() string        { return "dotnet" }
func (dotnetProvider) Description() string { return ".NET SDK (official Microsoft builds)" }
func (dotnetProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	osName := map[string]string{
		"linux": "linux", "darwin": "osx", "windows": "win",
	}[goos]
	archName := map[string]string{
		"amd64": "x64", "arm64": "arm64",
	}[goarch]
	if osName == "" || archName == "" {
		return Artifact{}, fmt.Errorf("unsupported platform %s/%s for dotnet", goos, goarch)
	}
	ext, archType := "tar.gz", "tar.gz"
	if goos == "windows" {
		ext, archType = "zip", "zip"
	}
	return Artifact{
		Tool: "dotnet", Version: version, OS: goos, Arch: goarch,
		URL: fmt.Sprintf("https://dotnetcli.azureedge.net/dotnet/Sdk/%s/dotnet-sdk-%s-%s-%s.%s",
			version, version, osName, archName, ext),
		ArchiveType: archType, BinDir: ".",
	}, nil
}

type rubyProvider struct{}

func (rubyProvider) Name() string        { return "ruby" }
func (rubyProvider) Description() string { return "Ruby language (official source tarball)" }
func (rubyProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	// Official source — user builds with configure/make; for binary installs prefer a plugin.
	majorMinor := version
	if parts := strings.Split(version, "."); len(parts) >= 2 {
		majorMinor = parts[0] + "." + parts[1]
	}
	return Artifact{
		Tool: "ruby", Version: version, OS: goos, Arch: goarch,
		URL:         fmt.Sprintf("https://cache.ruby-lang.org/pub/ruby/%s/ruby-%s.tar.gz", majorMinor, version),
		ArchiveType: "tar.gz", BinDir: "bin",
		SourceBuildHint: "ruby downloads source code; run ./configure --prefix=<dir> && make && make install inside the extracted directory (or use a precompiled plugin).",
	}, nil
}

type phpProvider struct{}

func (phpProvider) Name() string        { return "php" }
func (phpProvider) Description() string { return "PHP (windows builds / source for unix)" }
func (phpProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	if goos == "windows" {
		archName := map[string]string{"amd64": "x64", "386": "x86"}[goarch]
		if archName == "" {
			return Artifact{}, fmt.Errorf("unsupported arch %s for php on windows", goarch)
		}
		// VS16 non-thread-safe builds from windows.php.net
		return Artifact{
			Tool: "php", Version: version, OS: goos, Arch: goarch,
			URL:         fmt.Sprintf("https://windows.php.net/downloads/releases/php-%s-nts-Win32-vs16-%s.zip", version, archName),
			ArchiveType: "zip", BinDir: ".",
		}, nil
	}
	// Unix: official source tarball
	return Artifact{
		Tool: "php", Version: version, OS: goos, Arch: goarch,
		URL:         fmt.Sprintf("https://www.php.net/distributions/php-%s.tar.gz", version),
		ArchiveType: "tar.gz", BinDir: "bin",
		SourceBuildHint: "php on Unix downloads source code; run ./configure --prefix=<dir> && make && make install inside the extracted directory (or use a precompiled plugin).",
	}, nil
}

type luaProvider struct{}

func (luaProvider) Name() string { return "lua" }
func (luaProvider) Description() string {
	return "Lua interpreter & compiler (auto-built from official source)"
}
func (luaProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	return Artifact{
		Tool:        "lua",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://www.lua.org/ftp/lua-%s.tar.gz", version),
		ArchiveType: "tar.gz",
		BinDir:      "bin",
		BuildKind:   "lua-make",
	}, nil
}

type elixirProvider struct{}

func (elixirProvider) Name() string        { return "elixir" }
func (elixirProvider) Description() string { return "Elixir (precompiled OTP builds from GitHub)" }
func (elixirProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	url, err := resolveElixirReleaseURL(version)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{
		Tool: "elixir", Version: version, OS: goos, Arch: goarch,
		URL:         url,
		ArchiveType: "zip", BinDir: "bin",
	}, nil
}

// resolveElixirReleaseURL queries GitHub releases for elixir-lang/elixir and picks
// the highest available elixir-otp-<N>.zip asset for the requested version.
func resolveElixirReleaseURL(version string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	endpoint := fmt.Sprintf("https://api.github.com/repos/elixir-lang/elixir/releases/tags/v%s", version)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nrm-nova-runtime-manager/0.5")
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("elixir release lookup: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("elixir release lookup for v%s: HTTP %d", version, resp.StatusCode)
	}
	var rel struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", err
	}
	bestName := ""
	bestURL := ""
	for _, a := range rel.Assets {
		if strings.HasPrefix(a.Name, "elixir-otp-") && strings.HasSuffix(a.Name, ".zip") {
			if bestName == "" || a.Name > bestName {
				bestName = a.Name
				bestURL = a.BrowserDownloadURL
			}
		}
	}
	if bestURL == "" {
		return "", fmt.Errorf("no precompiled elixir-otp-*.zip asset found for v%s", version)
	}
	return bestURL, nil
}

// --- Declarative Template Plugin ---

type templateProvider struct {
	name string
	spec config.PluginSpec
}

func (t templateProvider) Name() string        { return t.name }
func (t templateProvider) Description() string { return t.spec.Description }
func (t templateProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	archType := t.spec.ArchiveType
	if archType == "" {
		archType = "tar.gz"
	}
	// {{ext}} mirrors ArchiveType (supports tar.gz, tar.xz, zip, tgz, txz, raw)
	ext := archType
	switch archType {
	case "tar.gz", "tgz":
		ext = "tar.gz"
	case "tar.xz", "txz":
		ext = "tar.xz"
	case "zip":
		ext = "zip"
	case "raw":
		ext = "bin"
	}
	replacer := strings.NewReplacer(
		"{{version}}", version,
		"{{os}}", goos,
		"{{arch}}", goarch,
		"{{ext}}", ext,
	)
	binDir := t.spec.BinDir
	if binDir == "" {
		binDir = "bin"
	}
	return Artifact{
		Tool:        t.name,
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         replacer.Replace(t.spec.URLTemplate),
		ArchiveType: archType,
		BinDir:      binDir,
	}, nil
}
