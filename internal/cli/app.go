package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"nrm/internal/config"
	"nrm/internal/env"
	"nrm/internal/github"
	"nrm/internal/installer"
	"nrm/internal/registry"
	"nrm/internal/runner"
	"nrm/internal/semver"
	"nrm/internal/sysinfo"
	"nrm/internal/tui"
	"nrm/internal/ui"
)

const Version = "0.4.0"

// App wires CLI subcommands to Nova Runtime Manager (NRM) subsystems.
type App struct {
	UI    *ui.Printer
	Paths config.Paths
}

// NewApp initializes App with default paths and UI printer.
func NewApp() (*App, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return nil, err
	}
	return &App{
		UI:    ui.New(),
		Paths: paths,
	}, nil
}

// Execute dispatches the CLI arguments and returns an exit code.
func (a *App) Execute(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.printHelp()
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	var err error
	switch cmd {
	case "-h", "--help", "help":
		a.printHelp()
		return 0
	case "-v", "--version", "version":
		fmt.Fprintf(a.UI.Out, "Nova Runtime Manager (nrm) %s (%s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "init":
		err = a.cmdInit(rest)
	case "install", "i":
		err = a.cmdInstall(ctx, rest)
	case "use":
		err = a.cmdUse(ctx, rest)
	case "uninstall", "rm":
		err = a.cmdUninstall(rest)
	case "prune":
		err = a.cmdPrune()
	case "which":
		err = a.cmdWhich(rest)
	case "where":
		err = a.cmdWhere(rest)
	case "completion":
		err = a.cmdCompletion(rest)
	case "discover", "search":
		err = a.cmdDiscover(ctx, rest)
	case "get":
		err = a.cmdGet(ctx, rest)
	case "outdated":
		err = a.cmdOutdated(ctx)
	case "upgrade":
		err = a.cmdUpgrade(ctx, rest)
	case "ui", "tui":
		err = a.cmdTUI(ctx)
	case "run", "r":
		err = a.cmdRun(ctx, rest)
	case "exec", "x":
		err = a.cmdExec(ctx, rest)
	case "list", "ls":
		err = a.cmdList()
	case "env":
		err = a.cmdEnv(ctx, rest)
	case "hook":
		err = a.cmdHook(rest)
	case "sysinfo":
		err = a.cmdSysInfo()
	case "doctor":
		err = a.cmdDoctor(ctx)
	case "plugins":
		err = a.cmdPlugins()
	default:
		a.UI.Error(fmt.Sprintf("unknown command %q", cmd), "run 'nrm help' to see available commands")
		return 2
	}

	if err != nil {
		a.UI.Error(err.Error(), "")
		return 1
	}
	return 0
}

func (a *App) printHelp() {
	fmt.Fprintf(a.UI.Out, `%s — Nova Runtime Manager (NRM): ultra-fast, zero-shim runtime & project manager

%s
  nrm <command> [arguments]

%s
  init                       Create nrm.toml (auto-detects Go, Rust, Node, Python)
  install [tool@ver|owner/repo[@tag]]
                             Install project runtimes in parallel & update nrm.lock
  use [--global|--dir path] <tool@ver>
                             Pin a runtime version per-directory or globally
  uninstall (rm) <tool@ver>  Remove an installed runtime version
  prune                      Clean download cache to free disk space
  which <binary>             Show resolved path to a binary in the active environment
  where <tool>[@ver]         Show installation directory of a runtime
  completion <bash|zsh|fish> Generate shell tab-completion script
  discover [query] [--topic t]
                             Search GitHub (topic:programming-language) for languages/runtimes
  get <owner/repo>[@tag]     Auto-match OS/Arch, download & install from GitHub Releases
  outdated                   Check if newer versions are available for pinned runtimes
  upgrade [tool...]          Upgrade pinned runtimes to latest stable versions
  ui (tui)                   Launch interactive TUI (GitHub, runtimes, tasks)
  run <task> [args]          Run a task from nrm.toml with dependency resolution
  exec -- <cmd>              Execute a command inside the isolated directory environment
  list (ls)                  Show installed runtimes and active local/global versions
  env [--shell sh]           Print shell export statements (no slow shims!)
  hook <bash|zsh|fish>       Print shell prompt hook for automatic per-directory switching
  sysinfo                    Inspect OS, architecture, libc, and compatibility profile
  plugins                    List built-in and custom declarative plugins
  doctor                     Diagnose environment, manifest, lockfile, and PATH health
  version                    Print nrm version

%s
  nrm sysinfo
  nrm discover --topic programming-language zig
  nrm get ziglang/zig
  nrm use --dir ./service-a go@1.22.0
  nrm use --dir ./service-b go@1.27.3
  nrm use --global node@22.12.0
`, a.UI.Bold("nrm"), a.UI.Cyan("USAGE:"), a.UI.Cyan("COMMANDS:"), a.UI.Cyan("EXAMPLES:"))
}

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

func (a *App) cmdDiscover(ctx context.Context, args []string) error {
	topic := "programming-language"
	limit := 15
	var queryParts []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--topic", "-t":
			if i+1 >= len(args) {
				return fmt.Errorf("--topic requires a value")
			}
			topic = args[i+1]
			i++
		default:
			queryParts = append(queryParts, args[i])
		}
	}
	query := strings.Join(queryParts, " ")

	a.UI.Info("Searching GitHub (topic:%s %s)...", topic, query)
	client := github.NewClient()
	repos, err := client.SearchLanguages(ctx, topic, query, limit)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		a.UI.Warn("No repositories found for topic:%s %q", topic, query)
		return nil
	}

	var rows [][]string
	for _, r := range repos {
		desc := r.Description
		if len(desc) > 58 {
			desc = desc[:55] + "..."
		}
		lang := r.Language
		if lang == "" {
			lang = "-"
		}
		rows = append(rows, []string{
			r.FullName,
			fmt.Sprintf("%d", r.Stars),
			lang,
			desc,
		})
	}
	a.UI.Table([]string{"REPOSITORY", "STARS", "LANG", "DESCRIPTION"}, rows)
	a.UI.Info("Install any compatible release with: %s", a.UI.Bold("nrm get <owner/repo>"))
	return nil
}

func (a *App) cmdGet(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm get <owner/repo>[@tag]")
	}
	if !strings.Contains(args[0], "/") {
		return fmt.Errorf("expected <owner/repo> (e.g. ziglang/zig), got %q", args[0])
	}
	return a.installIntoDir(ctx, ".", args[:1])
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
	a.UI.Info("NRM_HOME:  %s", a.Paths.Home)
	a.UI.Info("System:    %s/%s (%s, %s)", info.OS, info.Arch, info.Distro, info.Libc)

	manifestPath, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	if err := a.ensureInstalled(ctx, cfg); err != nil {
		return err
	}
	if manifestPath != "" {
		a.UI.Success("Manifest:  %s", manifestPath)
	} else {
		a.UI.Warn("No local %s found (checking global config)", config.ManifestFile)
	}

	missing := 0
	for _, tool := range sortedMapKeys(cfg.Tools) {
		ver := cfg.Tools[tool]
		marker := filepath.Join(a.Paths.ToolchainDir(tool, ver), ".nrm-ok")
		if _, err := os.Stat(marker); err == nil {
			a.UI.Success("%s@%s ready", tool, ver)
		} else {
			a.UI.Warn("%s@%s not installed (run 'nrm install')", tool, ver)
			missing++
		}
	}

	if manifestPath != "" {
		lockPath := filepath.Join(filepath.Dir(manifestPath), config.LockFile)
		if _, err := os.Stat(lockPath); err == nil {
			a.UI.Success("Lockfile:  %s", lockPath)
		} else {
			a.UI.Warn("No %s found (run 'nrm install' to generate)", config.LockFile)
		}
	}

	if missing > 0 {
		return fmt.Errorf("%d runtime(s) missing", missing)
	}
	return nil
}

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

func splitGitHubSpec(spec string) (string, string) {
	parts := strings.SplitN(spec, "@", 2)
	if len(parts) == 2 && parts[1] != "" {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	return strings.TrimSpace(spec), "latest"
}

func builtinRepoAlias(ownerRepo string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(ownerRepo)) {
	case "rust-lang/rust":
		return "rust", true
	case "golang/go":
		return "go", true
	case "nodejs/node":
		return "node", true
	case "python/cpython":
		return "python", true
	case "oven-sh/bun":
		return "bun", true
	default:
		return "", false
	}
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

func (a *App) cmdTUI(ctx context.Context) error {
	sys := sysinfo.Detect()
	_, cfg, _ := a.loadMergedConfig(".")

	// Pre-load a quick GitHub search for the TUI start
	gh := github.NewClient()
	repos, _ := gh.SearchLanguages(ctx, "programming-language", "", 100)

	// Build runtime items from installed toolchains
	var runtimeItems []tui.RuntimeItem
	activeTools := map[string]string{}
	if cfg != nil {
		activeTools = cfg.Tools
	}
	if toolDirs, err := os.ReadDir(a.Paths.Toolchains); err == nil {
		for _, td := range toolDirs {
			if !td.IsDir() {
				continue
			}
			if verDirs, err := os.ReadDir(filepath.Join(a.Paths.Toolchains, td.Name())); err == nil {
				for _, vd := range verDirs {
					if !vd.IsDir() {
						continue
					}
					status := "installed"
					if activeTools[td.Name()] == vd.Name() {
						status = "active"
					}
					runtimeItems = append(runtimeItems, tui.RuntimeItem{
						Tool: td.Name(), Version: vd.Name(), Status: status,
					})
				}
			}
		}
	}

	// Build task items from project config
	var taskItems []tui.TaskItem
	if cfg != nil {
		taskNames := make([]string, 0, len(cfg.Tasks))
		for k := range cfg.Tasks {
			taskNames = append(taskNames, k)
		}
		sort.Strings(taskNames)
		for _, name := range taskNames {
			t := cfg.Tasks[name]
			taskItems = append(taskItems, tui.TaskItem{Name: name, Desc: t.Desc, Cmd: t.Cmd})
		}
	}

	m := tui.NewModel(sys, repos, runtimeItems, taskItems)

	return tui.RunInteractive(ctx, m, func(act tui.Action) error {
		switch act.Type {
		case tui.ActionInstallGitHub:
			return a.cmdGet(ctx, []string{act.Value})
		case tui.ActionUseRuntime:
			return a.cmdUse(ctx, []string{act.Value})
		case tui.ActionUninstallRuntime:
			return a.cmdUninstall([]string{act.Value})
		case tui.ActionRunTask:
			return a.cmdRun(ctx, []string{act.Value})
		case tui.ActionSearchGitHub:
			freshRepos, err := gh.SearchLanguages(ctx, "programming-language", act.Value, 100)
			if err != nil {
				return err
			}
			m.Query = ""
			m.SetRepos(freshRepos)
		}
		return nil
	})
}

func (a *App) cmdCompletion(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm completion <bash|zsh|fish>")
	}
	cmds := "init install use uninstall prune which where discover get run exec list env hook sysinfo plugins doctor completion version help"
	switch args[0] {
	case "bash":
		fmt.Fprintf(a.UI.Out, "_nrm_completions() {\n  local cur=\"${COMP_WORDS[COMP_CWORD]}\"\n  if [ \"$COMP_CWORD\" -eq 1 ]; then\n    COMPREPLY=( $(compgen -W %q -- \"$cur\") )\n  fi\n}\ncomplete -F _nrm_completions nrm\n", cmds)
	case "zsh":
		fmt.Fprintf(a.UI.Out, "#compdef nrm\n_nrm() {\n  local -a commands\n  commands=(%s)\n  _describe 'command' commands\n}\ncompdef _nrm nrm\n", cmds)
	case "fish":
		for _, c := range strings.Fields(cmds) {
			fmt.Fprintf(a.UI.Out, "complete -c nrm -f -n '__fish_use_subcommand' -a %s\n", c)
		}
	default:
		return fmt.Errorf("unsupported shell %q (supported: bash, zsh, fish)", args[0])
	}
	return nil
}
