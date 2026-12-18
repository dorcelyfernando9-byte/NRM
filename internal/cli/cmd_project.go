package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"nrm/internal/config"
	"nrm/internal/env"
	"nrm/internal/github"
	"nrm/internal/installer"
	"nrm/internal/registry"
	"nrm/internal/runner"
	"nrm/internal/semver"
	"nrm/internal/sysinfo"
)

func (a *App) cmdInit(args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	target := filepath.Join(cwd, config.ManifestFile)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s already exists in %s", config.ManifestFile, cwd)
	}

	cfg := &config.ProjectConfig{
		Name:  filepath.Base(cwd),
		Tools: map[string]string{},
		Env:   map[string]string{},
		Tasks: map[string]config.TaskSpec{},
	}

	if _, err := os.Stat(filepath.Join(cwd, "go.mod")); err == nil {
		cfg.Tools["go"] = "1.27.3"
		cfg.Tasks["test"] = config.TaskSpec{Cmd: "go test ./...", Desc: "Run Go unit tests"}
		cfg.Tasks["build"] = config.TaskSpec{Cmd: "go build ./...", Desc: "Build Go packages", Depends: []string{"test"}}
	}
	if _, err := os.Stat(filepath.Join(cwd, "Cargo.toml")); err == nil {
		cfg.Tools["rust"] = "1.83.0"
		cfg.Tasks["test"] = config.TaskSpec{Cmd: "cargo test", Desc: "Run Rust tests"}
		cfg.Tasks["build"] = config.TaskSpec{Cmd: "cargo build --release", Desc: "Build release binary"}
	}
	if _, err := os.Stat(filepath.Join(cwd, "package.json")); err == nil {
		cfg.Tools["node"] = "22.12.0"
		cfg.Tasks["dev"] = config.TaskSpec{Cmd: "npm run dev", Desc: "Start dev server"}
	}
	if _, err := os.Stat(filepath.Join(cwd, "pyproject.toml")); err == nil {
		cfg.Tools["python"] = "3.12.8"
		cfg.Tasks["test"] = config.TaskSpec{Cmd: "python -m pytest", Desc: "Run Python tests"}
	}
	if len(cfg.Tools) == 0 {
		cfg.Tools["go"] = "1.27.3"
		cfg.Tasks["hello"] = config.TaskSpec{Cmd: "echo 'Hello from Nova Runtime Manager!'", Desc: "Sample task"}
	}

	if err := config.SaveProject(target, cfg); err != nil {
		return err
	}
	a.UI.Success("Created %s (%d runtimes, %d tasks)", config.ManifestFile, len(cfg.Tools), len(cfg.Tasks))
	a.UI.Info("Next: run %s to install runtimes", a.UI.Bold("nrm install"))
	return nil
}

func (a *App) cmdInstall(ctx context.Context, args []string) error {
	return a.installIntoDir(ctx, ".", args)
}

func (a *App) cmdUse(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm use [--global | --dir <path>] <tool@version> [...]")
	}

	targetDir := "."
	global := false
	var specs []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--global", "-g":
			global = true
		case "--dir", "-d":
			if i+1 >= len(args) {
				return fmt.Errorf("--dir requires a path")
			}
			targetDir = args[i+1]
			i++
		default:
			specs = append(specs, args[i])
		}
	}

	if len(specs) == 0 {
		return fmt.Errorf("expected at least one <tool>@<version>")
	}
	if global {
		if err := a.Paths.Ensure(); err != nil {
			return err
		}
		targetDir = a.Paths.Home
	}
	return a.installIntoDir(ctx, targetDir, specs)
}

func (a *App) installIntoDir(ctx context.Context, targetDir string, specs []string) error {
	var manifestPath string
	var cfg *config.ProjectConfig
	var err error

	if targetDir != "." {
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return err
		}
		manifestPath = filepath.Join(targetDir, config.ManifestFile)
		if _, statErr := os.Stat(manifestPath); statErr == nil {
			cfg, err = config.LoadProject(manifestPath)
			if err != nil {
				return err
			}
		} else {
			cfg = emptyConfig(filepath.Base(targetDir))
		}
	} else {
		manifestPath, cfg, err = a.loadOrEmptyManifest(".")
		if err != nil {
			return err
		}
	}

	var ghArtifacts []registry.Artifact
	if len(specs) > 0 {
		sys := sysinfo.Detect()
		gh := github.NewClient()
		for _, spec := range specs {
			if strings.Contains(spec, "/") {
				ownerRepo, tag := splitGitHubSpec(spec)
				if builtinTool, ok := builtinRepoAlias(ownerRepo); ok {
					ver := tag
					if ver == "" {
						ver = "latest"
					}
					a.UI.Info("Mapping %s to built-in provider %s@%s", ownerRepo, builtinTool, ver)
					cfg.Tools[builtinTool] = ver
					continue
				}
				a.UI.Info("Checking GitHub release %s (%s) for %s/%s (%s)...", ownerRepo, tag, sys.OS, sys.Arch, sys.Libc)
				art, err := gh.ResolveArtifact(ctx, ownerRepo, tag, sys)
				if err != nil {
					return err
				}
				cfg.Tools[art.Tool] = art.Version
				ghArtifacts = append(ghArtifacts, art)
				continue
			}

			tool, ver, err := parseToolSpec(spec)
			if err != nil {
				return err
			}
			cfg.Tools[tool] = ver
		}
		if manifestPath == "" {
			cwd, _ := os.Getwd()
			manifestPath = filepath.Join(cwd, config.ManifestFile)
		}
		if err := config.SaveProject(manifestPath, cfg); err != nil {
			return err
		}
	}

	if len(cfg.Tools) == 0 {
		return fmt.Errorf("no runtimes configured in %s", config.ManifestFile)
	}

	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	vf := registry.NewVersionFetcher()
	ghByTool := map[string]registry.Artifact{}
	for _, ga := range ghArtifacts {
		ghByTool[ga.Tool] = ga
	}

	var artifacts []registry.Artifact
	resolvedVersions := map[string]string{}
	for _, tool := range sortedMapKeys(cfg.Tools) {
		if ga, ok := ghByTool[tool]; ok {
			artifacts = append(artifacts, ga)
			continue
		}
		ver := cfg.Tools[tool]
		if semver.IsConstraint(ver) {
			resolved, rErr := vf.ResolveConstraint(ctx, tool, ver)
			if rErr != nil {
				return fmt.Errorf("resolve %s@%s: %w", tool, ver, rErr)
			}
			a.UI.Info("Resolved %s@%s → %s", tool, ver, resolved)
			ver = resolved
			resolvedVersions[tool] = resolved
		}
		art, err := reg.Resolve(tool, ver)
		if err != nil {
			return err
		}
		artifacts = append(artifacts, art)
	}
	if len(resolvedVersions) > 0 && manifestPath != "" {
		for k, v := range resolvedVersions {
			cfg.Tools[k] = v
		}
		_ = config.SaveProject(manifestPath, cfg)
	}

	lockPath := filepath.Join(filepath.Dir(manifestPath), config.LockFile)
	existingLock, _ := config.LoadLock(lockPath)
	if existingLock == nil {
		existingLock = map[string]config.LockEntry{}
	}

	inst := installer.New(a.Paths, a.UI)
	results, err := inst.InstallAll(ctx, artifacts, existingLock, 4)
	if err != nil {
		return err
	}

	var lockEntries []config.LockEntry
	for _, r := range results {
		sha := r.SHA256
		if sha == "" {
			if prev, ok := existingLock[r.Artifact.Tool]; ok {
				sha = prev.SHA256
			}
		}
		lockEntries = append(lockEntries, config.LockEntry{
			Tool:    r.Artifact.Tool,
			Version: r.Artifact.Version,
			OS:      r.Artifact.OS,
			Arch:    r.Artifact.Arch,
			URL:     r.Artifact.URL,
			SHA256:  sha,
		})
		if r.Cached {
			a.UI.Success("%s@%s (cached)", r.Artifact.Tool, r.Artifact.Version)
		} else {
			a.UI.Success("%s@%s installed in %s", r.Artifact.Tool, r.Artifact.Version, r.Duration.Round(1000000))
		}
	}

	if err := config.SaveLock(lockPath, lockEntries); err != nil {
		return err
	}
	a.UI.Info("Pinned in %s", manifestPath)
	return nil
}

func (a *App) cmdRun(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm run <task> [args...]")
	}
	manifestPath, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	if err := a.ensureInstalled(ctx, cfg); err != nil {
		return err
	}

	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	computed := env.Compute(a.Paths, reg, cfg, os.Environ())
	mergedEnv := env.MergeEnv(os.Environ(), computed)

	root := "."
	if manifestPath != "" {
		root = filepath.Dir(manifestPath)
	}
	r := &runner.Runner{
		ProjectRoot: root,
		Tasks:       cfg.Tasks,
		Environ:     mergedEnv,
		UI:          a.UI,
	}
	return r.Run(ctx, args[0], args[1:])
}

func (a *App) cmdExec(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm exec -- <command> [args...]")
	}

	_, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	if err := a.ensureInstalled(ctx, cfg); err != nil {
		return err
	}

	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	computed := env.Compute(a.Paths, reg, cfg, os.Environ())
	mergedEnv := env.MergeEnv(os.Environ(), computed)

	bin := args[0]
	if !strings.ContainsAny(bin, `/\`) {
		for _, dir := range filepath.SplitList(computed.FullPATH) {
			candidate := filepath.Join(dir, bin)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				bin = candidate
				break
			}
		}
	}

	cmd := exec.CommandContext(ctx, bin, args[1:]...)
	cmd.Env = mergedEnv
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func (a *App) cmdEnv(ctx context.Context, args []string) error {
	shell := "bash"
	for i := 0; i < len(args); i++ {
		if args[i] == "--shell" && i+1 < len(args) {
			shell = args[i+1]
			i++
		}
	}
	_, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	computed := env.Compute(a.Paths, reg, cfg, os.Environ())
	fmt.Fprint(a.UI.Out, env.ShellExports(shell, computed))
	return nil
}

func (a *App) cmdHook(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm hook <bash|zsh|fish>")
	}
	script, err := env.ShellHook(args[0])
	if err != nil {
		return err
	}
	fmt.Fprint(a.UI.Out, script)
	return nil
}

func (a *App) ensureInstalled(ctx context.Context, cfg *config.ProjectConfig) error {
	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	inst := installer.New(a.Paths, a.UI)
	var missing []registry.Artifact
	for tool, ver := range cfg.Tools {
		marker := filepath.Join(a.Paths.ToolchainDir(tool, ver), ".nrm-ok")
		if _, err := os.Stat(marker); err != nil {
			art, err2 := reg.Resolve(tool, ver)
			if err2 == nil {
				missing = append(missing, art)
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	a.UI.Info("Auto-installing %d missing runtime(s)...", len(missing))
	_, err := inst.InstallAll(ctx, missing, map[string]config.LockEntry{}, 4)
	return err
}
