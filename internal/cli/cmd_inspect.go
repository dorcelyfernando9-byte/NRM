package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"nrm/internal/bios"
	"nrm/internal/config"
	"nrm/internal/env"
	"nrm/internal/firewall"
	"nrm/internal/registry"
	"nrm/internal/sysinfo"
)

func (a *App) cmdList() error {
	globalTools := map[string]string{}
	if gCfg, err := config.LoadProject(filepath.Join(a.Paths.Home, config.ManifestFile)); err == nil {
		globalTools = gCfg.Tools
	}
	localTools := map[string]string{}
	if manifestPath, err := config.FindManifest("."); err == nil {
		if cfg, err := config.LoadProject(manifestPath); err == nil {
			localTools = cfg.Tools
		}
	}

	var rows [][]string
	toolDirs, err := os.ReadDir(a.Paths.Toolchains)
	if err == nil {
		for _, td := range toolDirs {
			if !td.IsDir() {
				continue
			}
			verDirs, err := os.ReadDir(filepath.Join(a.Paths.Toolchains, td.Name()))
			if err != nil {
				continue
			}
			for _, vd := range verDirs {
				if !vd.IsDir() {
					continue
				}
				status := "installed"
				if localTools[td.Name()] == vd.Name() {
					status = a.UI.Green("active (local)")
				} else if globalTools[td.Name()] == vd.Name() && localTools[td.Name()] == "" {
					status = a.UI.Cyan("active (global)")
				}
				rows = append(rows, []string{td.Name(), vd.Name(), status})
			}
		}
	}

	if len(rows) == 0 {
		a.UI.Info("No runtimes installed yet in %s", a.Paths.Toolchains)
		return nil
	}
	a.UI.Table([]string{"RUNTIME", "VERSION", "STATUS"}, rows)
	return nil
}

func (a *App) cmdPlugins() error {
	var projectPlugins map[string]config.PluginSpec
	if manifestPath, err := config.FindManifest("."); err == nil {
		if cfg, err := config.LoadProject(manifestPath); err == nil {
			projectPlugins = cfg.Plugins
		}
	}
	reg := registry.New(a.Paths.Plugins, projectPlugins)
	providers := reg.List()
	sort.Slice(providers, func(i, j int) bool {
		return providers[i].Name() < providers[j].Name()
	})
	var rows [][]string
	for _, p := range providers {
		rows = append(rows, []string{p.Name(), p.Description()})
	}
	a.UI.Table([]string{"PLUGIN", "DESCRIPTION"}, rows)
	return nil
}

func (a *App) cmdSysInfo() error {
	info := sysinfo.Detect()
	a.UI.Table([]string{"PROPERTY", "VALUE"}, [][]string{
		{"OS", info.OS},
		{"Arch", info.Arch},
		{"Distro", info.Distro},
		{"Libc", info.Libc},
		{"CPUs", fmt.Sprintf("%d", info.CPUs)},
		{"Shell", info.Shell},
		{"NRM_HOME", a.Paths.Home},
	})
	return nil
}

func (a *App) cmdDoctor(ctx context.Context) error {
	info := sysinfo.Detect()
	issues := 0

	a.UI.Info("═══ NRM Doctor v%s ═══", Version)
	a.UI.Info("NRM_HOME:  %s", a.Paths.Home)
	a.UI.Info("System:    %s/%s (%s, libc=%s, cpus=%d)", info.OS, info.Arch, info.Distro, info.Libc, info.CPUs)
	a.UI.Info("Shell:     %s", info.Shell)

	// --- Directories ---
	a.UI.Info("")
	a.UI.Info("── Directories ──")
	for _, d := range []struct{ name, path string }{
		{"Home", a.Paths.Home},
		{"Toolchains", a.Paths.Toolchains},
		{"Cache", a.Paths.Cache},
		{"Shims/bin", a.Paths.Shims},
		{"Plugins", a.Paths.Plugins},
	} {
		if st, err := os.Stat(d.path); err == nil && st.IsDir() {
			a.UI.Success("%-12s %s", d.name+":", d.path)
		} else {
			a.UI.Warn("%-12s %s (missing — will be created on first use)", d.name+":", d.path)
		}
	}

	// --- PATH health ---
	a.UI.Info("")
	a.UI.Info("── PATH health ──")
	pathEnv := os.Getenv("PATH")
	pathParts := strings.Split(pathEnv, string(os.PathListSeparator))
	nrmInPath := false
	for _, p := range pathParts {
		if p == a.Paths.Shims {
			nrmInPath = true
			break
		}
	}
	if nrmInPath {
		a.UI.Success("NRM shims directory is in PATH")
	} else {
		a.UI.Warn("NRM shims (%s) not found in PATH", a.Paths.Shims)
		a.UI.Info("  → Run: eval \"$(nrm env --shell %s)\"  or add the hook", info.Shell)
		issues++
	}

	// Detect competing version managers
	competitors := []struct{ name, marker string }{
		{"asdf", ".asdf"},
		{"mise", ".local/share/mise"},
		{"fnm", ".local/share/fnm"},
		{"nvm", ".nvm"},
		{"pyenv", ".pyenv"},
		{"rustup", ".rustup"},
		{"volta", ".volta"},
	}
	home, _ := os.UserHomeDir()
	for _, c := range competitors {
		marker := filepath.Join(home, c.marker)
		if _, err := os.Stat(marker); err == nil {
			a.UI.Warn("Detected %s (%s) — can conflict with NRM PATH injection", c.name, marker)
			issues++
		}
	}

	// --- GITHUB_TOKEN ---
	a.UI.Info("")
	a.UI.Info("── GitHub ──")
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		a.UI.Success("GITHUB_TOKEN is set (length %d)", len(tok))
	} else {
		a.UI.Warn("GITHUB_TOKEN not set — rate limit is 60 req/h (set token for 5000 req/h and private repos)")
	}

	// --- Manifest & tools ---
	a.UI.Info("")
	a.UI.Info("── Project ──")
	manifestPath, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		a.UI.Warn("No project config found: %v", err)
	} else {
		if manifestPath != "" {
			a.UI.Success("Manifest:  %s", manifestPath)
		} else {
			a.UI.Warn("No local %s (using global + legacy files)", config.ManifestFile)
		}

		if len(cfg.Tools) == 0 {
			a.UI.Info("No tools pinned")
		} else {
			missing := 0
			for _, tool := range sortedMapKeys(cfg.Tools) {
				ver := cfg.Tools[tool]
				marker := filepath.Join(a.Paths.ToolchainDir(tool, ver), ".nrm-ok")
				if _, err := os.Stat(marker); err == nil {
					a.UI.Success("%s@%s ready", tool, ver)
				} else {
					a.UI.Warn("%s@%s not installed (run 'nrm install')", tool, ver)
					missing++
					issues++
				}
			}
			if missing > 0 {
				a.UI.Info("  → %d runtime(s) missing", missing)
			}
		}

		if manifestPath != "" {
			lockPath := filepath.Join(filepath.Dir(manifestPath), config.LockFile)
			if _, err := os.Stat(lockPath); err == nil {
				a.UI.Success("Lockfile:  %s", lockPath)
			} else {
				a.UI.Warn("No %s (run 'nrm install' to generate a deterministic lock)", config.LockFile)
			}
		}
	}

	// --- Summary ---
	a.UI.Info("")
	if issues == 0 {
		a.UI.Success("Doctor: all checks passed ✓")
		return nil
	}
	a.UI.Warn("Doctor: found %d potential issue(s)", issues)
	return nil // non-fatal; just report
}

func (a *App) cmdWhich(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm which <binary>")
	}
	binName := args[0]
	_, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	computed := env.Compute(a.Paths, reg, cfg, os.Environ())

	for _, dir := range computed.PathDirs {
		candidate := filepath.Join(dir, binName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			fmt.Fprintln(a.UI.Out, candidate)
			return nil
		}
	}
	return fmt.Errorf("binary %q not found in active nrm runtimes", binName)
}

func (a *App) cmdWhere(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm where <tool>[@version]")
	}
	var tool, ver string
	if strings.Contains(args[0], "@") {
		var err error
		tool, ver, err = parseToolSpec(args[0])
		if err != nil {
			return err
		}
	} else {
		tool = args[0]
		_, cfg, err := a.loadMergedConfig(".")
		if err != nil {
			return err
		}
		ver = cfg.Tools[tool]
		if ver == "" {
			return fmt.Errorf("runtime %q is not active in current directory or global config", tool)
		}
	}
	dir := a.Paths.ToolchainDir(tool, ver)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("%s@%s is not installed", tool, ver)
	}
	fmt.Fprintln(a.UI.Out, dir)
	return nil
}

func (a *App) cmdBIOS() error {
	report := bios.POST(a.Paths)
	a.UI.Info("NRM BIOS (Danger.go v%s) — mode: %s (%s/%s)", report.BIOSVersion, report.BootMode, report.OS, report.Arch)
	for _, c := range report.Checks {
		switch {
		case c.OK:
			a.UI.Info("  [OK]   %s: %s", c.Name, c.Detail)
		case c.Warn:
			a.UI.Warn("  [WARN] %s: %s", c.Name, c.Detail)
		default:
			a.UI.Error(fmt.Sprintf("  [FAIL] %s: %s", c.Name, c.Detail), "")
		}
	}
	if !report.OK() {
		return fmt.Errorf("BIOS POST reported fatal errors")
	}
	return nil
}

func (a *App) cmdFirewall(args []string) error {
	pol := firewall.Default()
	if len(args) >= 2 && args[0] == "check" {
		if err := pol.CheckURL(args[1]); err != nil {
			return err
		}
		a.UI.Info("firewall: ALLOWED %s", args[1])
		return nil
	}
	a.UI.Info("NRM Firewall (Firewall.go) — active policy:")
	for _, line := range pol.Summary() {
		a.UI.Info("  - %s", line)
	}
	return nil
}
