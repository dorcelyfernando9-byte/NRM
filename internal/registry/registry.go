package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"nrm/internal/config"
)

// Artifact describes a downloadable toolchain archive for the current OS/Arch.
type Artifact struct {
	Tool        string
	Version     string
	OS          string
	Arch        string
	URL         string
	ArchiveType string // "tar.gz", "zip", "raw"
	BinDir      string // relative path inside extracted root where binaries live
	StripPrefix int    // number of leading path components to strip (0 = auto-detect single root dir)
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

func (pythonProvider) Name() string        { return "python" }
func (pythonProvider) Description() string { return "Python standalone relocatable toolchain" }
func (pythonProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	version = strings.TrimPrefix(version, "v")
	// Uses python-build-standalone release convention; users can also override via [plugins.python]
	target := rustTarget(goos, goarch)
	if target == "" {
		return Artifact{}, fmt.Errorf("unsupported platform %s/%s for python", goos, goarch)
	}
	return Artifact{
		Tool:        "python",
		Version:     version,
		OS:          goos,
		Arch:        goarch,
		URL:         fmt.Sprintf("https://github.com/astral-sh/python-build-standalone/releases/latest/download/cpython-%s-%s-install_only.tar.gz", version, target),
		ArchiveType: "tar.gz",
		BinDir:      "bin",
	}, nil
}

// --- Declarative Template Plugin ---

type templateProvider struct {
	name string
	spec config.PluginSpec
}

func (t templateProvider) Name() string        { return t.name }
func (t templateProvider) Description() string { return t.spec.Description }
func (t templateProvider) Resolve(version, goos, goarch string) (Artifact, error) {
	ext := "tar.gz"
	if t.spec.ArchiveType == "zip" {
		ext = "zip"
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
	archType := t.spec.ArchiveType
	if archType == "" {
		archType = "tar.gz"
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
