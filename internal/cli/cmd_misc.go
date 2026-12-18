package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"nrm/internal/env"
	"nrm/internal/github"
	"nrm/internal/registry"
	"nrm/internal/runner"
	"nrm/internal/sysinfo"
	"nrm/internal/tui"
)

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

func (a *App) cmdLua(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: nrm lua <script.lua> [args...] | nrm lua -e <code> [args...]")
	}
	manifestPath, cfg, err := a.loadMergedConfig(".")
	if err != nil {
		return err
	}
	reg := registry.New(a.Paths.Plugins, cfg.Plugins)
	computed := env.Compute(a.Paths, reg, cfg, os.Environ())
	mergedEnv := env.MergeEnv(os.Environ(), computed)

	luaBin, err := runner.FindLuaBinary(mergedEnv)
	if err != nil {
		return err
	}

	root := "."
	if manifestPath != "" {
		root = filepath.Dir(manifestPath)
	}
	if args[0] == "-e" {
		if len(args) < 2 {
			return fmt.Errorf("usage: nrm lua -e <code> [args...]")
		}
		return runner.RunLuaCode(ctx, luaBin, root, mergedEnv, args[1], args[2:])
	}
	scriptPath := args[0]
	if !filepath.IsAbs(scriptPath) {
		abs, absErr := filepath.Abs(scriptPath)
		if absErr == nil {
			scriptPath = abs
		}
	}
	return runner.RunLuaScript(ctx, luaBin, root, mergedEnv, scriptPath, args[1:])
}
