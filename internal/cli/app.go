package cli

import (
	"context"
	"fmt"
	"runtime"

	"nrm/internal/config"
	"nrm/internal/ui"
)

const Version = "0.5.0"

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
	case "lua":
		err = a.cmdLua(ctx, rest)
	case "bios":
		err = a.cmdBIOS()
	case "firewall":
		err = a.cmdFirewall(rest)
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
  doctor                     Full environment diagnosis (PATH, competing managers, token, runtimes, lockfile)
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
