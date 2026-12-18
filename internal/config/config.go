package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	ManifestFile = "nrm.toml"
	LockFile     = "nrm.lock"
)

// ProjectConfig models nrm.toml: declarative toolchains, env vars, tasks, and custom plugins.
type ProjectConfig struct {
	Name    string            // [project] name
	Tools   map[string]string // [tools] lang = "version"
	Env     map[string]string // [env] KEY = "value"
	Tasks   map[string]TaskSpec
	Plugins map[string]PluginSpec
}

// TaskSpec defines a runnable project task in [tasks.<name>] or [tasks] shorthand.
type TaskSpec struct {
	Cmd     string
	Desc    string
	Depends []string
	Dir     string
	Runtime string // optional: "lua" to run via nrm's Lua runner
}

// PluginSpec defines a custom declarative language/tool plugin in [plugins.<name>].
type PluginSpec struct {
	URLTemplate string // Supports {{version}}, {{os}}, {{arch}}, {{ext}}
	BinDir      string // Relative path inside extracted archive (default "bin")
	ArchiveType string // "tar.gz", "zip", or "raw"
	Description string
}

// LockEntry records the exact resolved artifact and checksum for reproducibility.
type LockEntry struct {
	Tool    string
	Version string
	OS      string
	Arch    string
	URL     string
	SHA256  string
}

// Paths holds nrm's global directory layout (~/.nrm by default or $NRM_HOME).
type Paths struct {
	Home       string
	Toolchains string
	Cache      string
	Plugins    string
	Shims      string
}

// DefaultPaths resolves $NRM_HOME or ~/.nrm.
func DefaultPaths() (Paths, error) {
	home := os.Getenv("NRM_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return Paths{}, fmt.Errorf("resolve home directory: %w", err)
		}
		home = filepath.Join(userHome, ".nrm")
	}
	return Paths{
		Home:       home,
		Toolchains: filepath.Join(home, "toolchains"),
		Cache:      filepath.Join(home, "cache"),
		Plugins:    filepath.Join(home, "plugins"),
		Shims:      filepath.Join(home, "bin"),
	}, nil
}

// Ensure creates all global nrm directories if missing.
func (p Paths) Ensure() error {
	for _, dir := range []string{p.Home, p.Toolchains, p.Cache, p.Plugins, p.Shims} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// ToolchainDir returns the installation directory for a specific tool@version.
func (p Paths) ToolchainDir(tool, version string) string {
	return filepath.Join(p.Toolchains, tool, version)
}

// FindManifest walks up from startDir looking for nrm.toml.
func FindManifest(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, ManifestFile)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("%s not found in %s or any parent directory", ManifestFile, startDir)
		}
		dir = parent
	}
}

// LoadProject reads and parses nrm.toml.
func LoadProject(path string) (*ProjectConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := ParseTOML(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	cfg := &ProjectConfig{
		Tools:   map[string]string{},
		Env:     map[string]string{},
		Tasks:   map[string]TaskSpec{},
		Plugins: map[string]PluginSpec{},
	}

	if proj, ok := doc.Sections["project"]; ok {
		if name, ok := proj["name"].(string); ok {
			cfg.Name = name
		}
	}
	if tools, ok := doc.Sections["tools"]; ok {
		for k, v := range tools {
			cfg.Tools[k] = fmt.Sprint(v)
		}
	}
	if env, ok := doc.Sections["env"]; ok {
		for k, v := range env {
			cfg.Env[k] = fmt.Sprint(v)
		}
	}
	if tasks, ok := doc.Sections["tasks"]; ok {
		for k, v := range tasks {
			cfg.Tasks[k] = TaskSpec{Cmd: fmt.Sprint(v)}
		}
	}

	for secName, kv := range doc.Sections {
		if strings.HasPrefix(secName, "tasks.") {
			taskName := strings.TrimPrefix(secName, "tasks.")
			spec := cfg.Tasks[taskName]
			if v, ok := kv["cmd"].(string); ok {
				spec.Cmd = v
			}
			if v, ok := kv["desc"].(string); ok {
				spec.Desc = v
			}
			if v, ok := kv["dir"].(string); ok {
				spec.Dir = v
			}
			if v, ok := kv["runtime"].(string); ok {
				spec.Runtime = v
			}
			if v, ok := kv["depends"].([]string); ok {
				spec.Depends = v
			}
			cfg.Tasks[taskName] = spec
		}
		if strings.HasPrefix(secName, "plugins.") {
			pluginName := strings.TrimPrefix(secName, "plugins.")
			spec := PluginSpec{BinDir: "bin", ArchiveType: "tar.gz"}
			if v, ok := kv["url"].(string); ok {
				spec.URLTemplate = v
			}
			if v, ok := kv["bin_dir"].(string); ok {
				spec.BinDir = v
			}
			if v, ok := kv["archive"].(string); ok {
				spec.ArchiveType = v
			}
			if v, ok := kv["desc"].(string); ok {
				spec.Description = v
			} else if v, ok := kv["description"].(string); ok {
				spec.Description = v
			}
			cfg.Plugins[pluginName] = spec
		}
	}

	return cfg, nil
}

// SaveProject serializes ProjectConfig cleanly to nrm.toml.
func SaveProject(path string, cfg *ProjectConfig) error {
	var b strings.Builder
	b.WriteString("# Managed by nrm — universal toolchain & project manager\n\n")
	if cfg.Name != "" {
		b.WriteString("[project]\n")
		b.WriteString(fmt.Sprintf("name = %s\n\n", QuoteTOML(cfg.Name)))
	}

	b.WriteString("[tools]\n")
	for _, k := range sortedKeys(cfg.Tools) {
		b.WriteString(fmt.Sprintf("%s = %s\n", k, QuoteTOML(cfg.Tools[k])))
	}
	b.WriteString("\n")

	if len(cfg.Env) > 0 {
		b.WriteString("[env]\n")
		for _, k := range sortedKeys(cfg.Env) {
			b.WriteString(fmt.Sprintf("%s = %s\n", k, QuoteTOML(cfg.Env[k])))
		}
		b.WriteString("\n")
	}

	if len(cfg.Tasks) > 0 {
		var taskNames []string
		for k := range cfg.Tasks {
			taskNames = append(taskNames, k)
		}
		sort.Strings(taskNames)

		var simple []string
		var detailed []string
		for _, k := range taskNames {
			t := cfg.Tasks[k]
			if t.Desc == "" && len(t.Depends) == 0 && t.Dir == "" && t.Runtime == "" {
				simple = append(simple, k)
			} else {
				detailed = append(detailed, k)
			}
		}

		if len(simple) > 0 {
			b.WriteString("[tasks]\n")
			for _, k := range simple {
				b.WriteString(fmt.Sprintf("%s = %s\n", k, QuoteTOML(cfg.Tasks[k].Cmd)))
			}
			b.WriteString("\n")
		}
		for _, k := range detailed {
			t := cfg.Tasks[k]
			b.WriteString(fmt.Sprintf("[tasks.%s]\n", k))
			if t.Desc != "" {
				b.WriteString(fmt.Sprintf("desc = %s\n", QuoteTOML(t.Desc)))
			}
			b.WriteString(fmt.Sprintf("cmd = %s\n", QuoteTOML(t.Cmd)))
			if t.Dir != "" {
				b.WriteString(fmt.Sprintf("dir = %s\n", QuoteTOML(t.Dir)))
			}
			if t.Runtime != "" {
				b.WriteString(fmt.Sprintf("runtime = %s\n", QuoteTOML(t.Runtime)))
			}
			if len(t.Depends) > 0 {
				quoted := make([]string, len(t.Depends))
				for i, d := range t.Depends {
					quoted[i] = QuoteTOML(d)
				}
				b.WriteString(fmt.Sprintf("depends = [%s]\n", strings.Join(quoted, ", ")))
			}
			b.WriteString("\n")
		}
	}

	// Preserve [plugins.*] sections
	if len(cfg.Plugins) > 0 {
		var names []string
		for k := range cfg.Plugins {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			p := cfg.Plugins[name]
			b.WriteString(fmt.Sprintf("[plugins.%s]\n", name))
			if p.Description != "" {
				b.WriteString(fmt.Sprintf("desc = %s\n", QuoteTOML(p.Description)))
			}
			if p.URLTemplate != "" {
				b.WriteString(fmt.Sprintf("url = %s\n", QuoteTOML(p.URLTemplate)))
			}
			if p.BinDir != "" && p.BinDir != "bin" {
				b.WriteString(fmt.Sprintf("bin_dir = %s\n", QuoteTOML(p.BinDir)))
			}
			if p.ArchiveType != "" && p.ArchiveType != "tar.gz" {
				b.WriteString(fmt.Sprintf("archive = %s\n", QuoteTOML(p.ArchiveType)))
			}
			b.WriteString("\n")
		}
	}

	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// SaveLock writes nrm.lock with exact resolved URLs and SHA256 checksums.
func SaveLock(path string, entries []LockEntry) error {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Tool < entries[j].Tool
	})
	var b strings.Builder
	b.WriteString("# Auto-generated by nrm. Do not edit manually.\n\n")
	for _, e := range entries {
		b.WriteString(fmt.Sprintf("[lock.%s]\n", e.Tool))
		b.WriteString(fmt.Sprintf("version = %s\n", QuoteTOML(e.Version)))
		b.WriteString(fmt.Sprintf("os = %s\n", QuoteTOML(e.OS)))
		b.WriteString(fmt.Sprintf("arch = %s\n", QuoteTOML(e.Arch)))
		b.WriteString(fmt.Sprintf("url = %s\n", QuoteTOML(e.URL)))
		b.WriteString(fmt.Sprintf("sha256 = %s\n\n", QuoteTOML(e.SHA256)))
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// LoadLock reads nrm.lock if present.
func LoadLock(path string) (map[string]LockEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := ParseTOML(string(data))
	if err != nil {
		return nil, err
	}
	out := map[string]LockEntry{}
	for sec, kv := range doc.Sections {
		if !strings.HasPrefix(sec, "lock.") {
			continue
		}
		tool := strings.TrimPrefix(sec, "lock.")
		out[tool] = LockEntry{
			Tool:    tool,
			Version: fmt.Sprint(kv["version"]),
			OS:      fmt.Sprint(kv["os"]),
			Arch:    fmt.Sprint(kv["arch"]),
			URL:     fmt.Sprint(kv["url"]),
			SHA256:  fmt.Sprint(kv["sha256"]),
		}
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
