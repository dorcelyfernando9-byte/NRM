package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"nrm/internal/config"
	"nrm/internal/ui"
)

// Runner executes project tasks with dependency resolution and isolated environment.
type Runner struct {
	ProjectRoot string
	Tasks       map[string]config.TaskSpec
	Environ     []string
	UI          *ui.Printer
}

// Run resolves task dependencies (detecting cycles) and executes them in order.
func (r *Runner) Run(ctx context.Context, name string, extraArgs []string) error {
	order, err := r.resolveOrder(name)
	if err != nil {
		return err
	}

	for i, taskName := range order {
		spec := r.Tasks[taskName]
		cmdLine := spec.Cmd
		// Pass extra CLI args only to the final requested task
		if i == len(order)-1 && len(extraArgs) > 0 {
			cmdLine = cmdLine + " " + strings.Join(extraArgs, " ")
		}

		if spec.Desc != "" {
			r.UI.Info("Running %s (%s): %s", r.UI.Bold(taskName), spec.Desc, r.UI.Dim(cmdLine))
		} else {
			r.UI.Info("Running %s: %s", r.UI.Bold(taskName), r.UI.Dim(cmdLine))
		}

		if strings.EqualFold(spec.Runtime, "lua") {
			var taskExtra []string
			if i == len(order)-1 {
				taskExtra = extraArgs
			}
			if err := r.execLuaTask(ctx, spec.Cmd, spec.Dir, taskExtra); err != nil {
				return fmt.Errorf("task %q (lua) failed: %w", taskName, err)
			}
		} else if err := r.execCommand(ctx, cmdLine, spec.Dir); err != nil {
			return fmt.Errorf("task %q failed: %w", taskName, err)
		}
	}
	return nil
}

func (r *Runner) resolveOrder(target string) ([]string, error) {
	var order []string
	state := map[string]int{} // 0=unvisited, 1=visiting, 2=done

	var visit func(string) error
	visit = func(name string) error {
		spec, ok := r.Tasks[name]
		if !ok {
			return fmt.Errorf("unknown task %q", name)
		}
		switch state[name] {
		case 1:
			return fmt.Errorf("cyclic task dependency detected at %q", name)
		case 2:
			return nil
		}
		state[name] = 1
		for _, dep := range spec.Depends {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[name] = 2
		order = append(order, name)
		return nil
	}

	if err := visit(target); err != nil {
		return nil, err
	}
	return order, nil
}

func (r *Runner) execCommand(ctx context.Context, cmdLine, relDir string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", cmdLine)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", cmdLine)
	}

	workDir := r.ProjectRoot
	if relDir != "" {
		workDir = filepath.Join(r.ProjectRoot, relDir)
	}
	cmd.Dir = workDir
	cmd.Env = r.Environ
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func (r *Runner) execLuaTask(ctx context.Context, cmdLine, relDir string, extraArgs []string) error {
	luaBin, err := FindLuaBinary(r.Environ)
	if err != nil {
		return err
	}
	workDir := r.ProjectRoot
	if relDir != "" {
		workDir = filepath.Join(r.ProjectRoot, relDir)
	}
	trimmed := strings.TrimSpace(cmdLine)
	if strings.HasSuffix(trimmed, ".lua") {
		scriptPath := trimmed
		if !filepath.IsAbs(scriptPath) {
			scriptPath = filepath.Join(workDir, scriptPath)
		}
		return RunLuaScript(ctx, luaBin, workDir, r.Environ, scriptPath, extraArgs)
	}
	return RunLuaCode(ctx, luaBin, workDir, r.Environ, trimmed, extraArgs)
}
