package cli

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"nrm/internal/config"
)

// loadMergedConfig loads global (~/.nrm/nrm.toml), overlays legacy version files
// (.tool-versions, .nvmrc, .python-version, rust-toolchain.toml, go.mod),
// and finally overlays local nrm.toml on top.
func (a *App) loadMergedConfig(dir string) (string, *config.ProjectConfig, error) {
	merged := emptyConfig("")
	globalPath := filepath.Join(a.Paths.Home, config.ManifestFile)
	if gCfg, err := config.LoadProject(globalPath); err == nil {
		mergeInto(merged, gCfg)
	}

	absDir, _ := filepath.Abs(dir)
	for k, v := range config.DetectLegacyTools(absDir) {
		merged.Tools[k] = v
	}

	manifestPath, err := config.FindManifest(dir)
	if err != nil {
		if len(merged.Tools) == 0 && len(merged.Tasks) == 0 {
			return "", nil, err
		}
		return "", merged, nil
	}
	localCfg, err := config.LoadProject(manifestPath)
	if err != nil {
		return "", nil, err
	}
	mergeInto(merged, localCfg)
	return manifestPath, merged, nil
}

func mergeInto(dst, src *config.ProjectConfig) {
	if src.Name != "" {
		dst.Name = src.Name
	}
	for k, v := range src.Tools {
		dst.Tools[k] = v
	}
	for k, v := range src.Env {
		dst.Env[k] = v
	}
	for k, v := range src.Tasks {
		dst.Tasks[k] = v
	}
	for k, v := range src.Plugins {
		dst.Plugins[k] = v
	}
}

func emptyConfig(name string) *config.ProjectConfig {
	return &config.ProjectConfig{
		Name:    name,
		Tools:   map[string]string{},
		Env:     map[string]string{},
		Tasks:   map[string]config.TaskSpec{},
		Plugins: map[string]config.PluginSpec{},
	}
}

func (a *App) loadOrEmptyManifest(dir string) (string, *config.ProjectConfig, error) {
	manifestPath, err := config.FindManifest(dir)
	if err != nil {
		return "", emptyConfig(""), nil
	}
	cfg, err := config.LoadProject(manifestPath)
	if err != nil {
		return "", nil, err
	}
	return manifestPath, cfg, nil
}

func parseToolSpec(spec string) (string, string, error) {
	parts := strings.SplitN(spec, "@", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid runtime spec %q (expected <tool>@<version>, e.g. go@1.27.3)", spec)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
