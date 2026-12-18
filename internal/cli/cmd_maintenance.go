package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"nrm/internal/config"
	"nrm/internal/registry"
	"nrm/internal/semver"
)

func (a *App) cmdUninstall(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm uninstall <tool@version>")
	}
	for _, spec := range args {
		tool, ver, err := parseToolSpec(spec)
		if err != nil {
			return err
		}
		dir := a.Paths.ToolchainDir(tool, ver)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return fmt.Errorf("%s@%s is not installed", tool, ver)
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		a.UI.Success("Removed %s@%s", tool, ver)
	}
	return nil
}

func (a *App) cmdPrune() error {
	entries, err := os.ReadDir(a.Paths.Cache)
	if err != nil {
		if os.IsNotExist(err) {
			a.UI.Info("Cache is already empty")
			return nil
		}
		return err
	}
	var removed int
	var freed int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			freed += info.Size()
		}
		if err := os.RemoveAll(filepath.Join(a.Paths.Cache, e.Name())); err == nil {
			removed++
		}
	}
	a.UI.Success("Pruned %d cached artifact(s) (%.2f MB freed)", removed, float64(freed)/(1024*1024))
	return nil
}

func (a *App) cmdOutdated(ctx context.Context) error {
	_, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	if len(cfg.Tools) == 0 {
		a.UI.Info("No runtimes pinned")
		return nil
	}
	vf := registry.NewVersionFetcher()
	var rows [][]string
	for _, tool := range sortedMapKeys(cfg.Tools) {
		current := cfg.Tools[tool]
		latest, err := vf.Latest(ctx, tool)
		if err != nil {
			rows = append(rows, []string{tool, current, "?", "upstream unavailable"})
			continue
		}
		cv, err1 := semver.Parse(current)
		lv, err2 := semver.Parse(latest)
		status := "up-to-date"
		if err1 == nil && err2 == nil && cv.Compare(lv) < 0 {
			status = a.UI.Yellow("outdated → " + latest)
		}
		rows = append(rows, []string{tool, current, latest, status})
	}
	a.UI.Table([]string{"RUNTIME", "PINNED", "LATEST", "STATUS"}, rows)
	return nil
}

func (a *App) cmdUpgrade(ctx context.Context, args []string) error {
	manifestPath, cfg, err := a.loadOrEmptyManifest(".")
	if err != nil {
		return err
	}
	vf := registry.NewVersionFetcher()
	targets := args
	if len(targets) == 0 {
		for k := range cfg.Tools {
			targets = append(targets, k)
		}
		sort.Strings(targets)
	}
	var upgraded []string
	for _, tool := range targets {
		if _, ok := cfg.Tools[tool]; !ok {
			a.UI.Warn("runtime %q not in nrm.toml, skipping", tool)
			continue
		}
		latest, err := vf.Latest(ctx, tool)
		if err != nil {
			a.UI.Warn("Cannot fetch latest for %s: %v", tool, err)
			continue
		}
		if cfg.Tools[tool] == latest {
			a.UI.Info("%s@%s is already latest", tool, latest)
			continue
		}
		old := cfg.Tools[tool]
		cfg.Tools[tool] = latest
		upgraded = append(upgraded, fmt.Sprintf("%s@%s → %s", tool, old, latest))
	}
	if len(upgraded) == 0 {
		a.UI.Info("All runtimes are up-to-date")
		return nil
	}
	if manifestPath != "" {
		if err := config.SaveProject(manifestPath, cfg); err != nil {
			return err
		}
	}
	return a.installIntoDir(ctx, ".", nil)
}
