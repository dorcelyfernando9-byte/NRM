package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nrm/internal/config"
	"nrm/internal/ui"
)

func TestRunnerDAGAndCycleDetection(t *testing.T) {
	dir := t.TempDir()
	outFile := filepath.Join(dir, "order.txt")

	r := &Runner{
		ProjectRoot: dir,
		Environ:     os.Environ(),
		UI:          ui.New(),
		Tasks: map[string]config.TaskSpec{
			"first":  {Cmd: "printf '1,' >> order.txt"},
			"second": {Cmd: "printf '2,' >> order.txt", Depends: []string{"first"}},
			"third":  {Cmd: "printf '3' >> order.txt", Depends: []string{"second"}},
			"cycleA": {Cmd: "true", Depends: []string{"cycleB"}},
			"cycleB": {Cmd: "true", Depends: []string{"cycleA"}},
		},
	}

	if err := r.Run(context.Background(), "third", nil); err != nil {
		t.Fatalf("Run third: %v", err)
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "1,2,3" {
		t.Fatalf("unexpected execution order: %q", string(data))
	}

	err = r.Run(context.Background(), "cycleA", nil)
	if err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("expected cycle error, got: %v", err)
	}
}

func TestRunnerDiamondDAGExtraArgsAndErrors(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(dir, "diamond.txt")

	r := &Runner{
		ProjectRoot: dir,
		Environ:     os.Environ(),
		UI:          ui.New(),
		Tasks: map[string]config.TaskSpec{
			"base":   {Cmd: "printf 'base,' >> diamond.txt"},
			"left":   {Cmd: "printf 'left,' >> diamond.txt", Depends: []string{"base"}},
			"right":  {Cmd: "printf 'right,' >> diamond.txt", Depends: []string{"base"}},
			"top":    {Cmd: "printf '%s' >> diamond.txt", Depends: []string{"left", "right"}},
			"self":   {Cmd: "true", Depends: []string{"self"}},
			"subdir": {Cmd: "pwd > pwd.txt", Dir: "sub"},
			"fail":   {Cmd: "exit 1"},
			"after":  {Cmd: "touch should_not_exist", Depends: []string{"fail"}},
		},
	}

	if err := r.Run(context.Background(), "top", []string{"end"}); err != nil {
		t.Fatalf("Run diamond: %v", err)
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "base,left,right,end" {
		t.Fatalf("expected base once and extraArgs only on top, got %q", string(data))
	}

	// Self-cycle
	if err := r.Run(context.Background(), "self", nil); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("expected self-cycle error, got: %v", err)
	}

	// Unknown task
	if err := r.Run(context.Background(), "missing", nil); err == nil || !strings.Contains(err.Error(), "unknown task") {
		t.Fatalf("expected unknown task error, got: %v", err)
	}

	// Relative working dir
	if err := r.Run(context.Background(), "subdir", nil); err != nil {
		t.Fatalf("Run subdir: %v", err)
	}
	pwdOut, err := os.ReadFile(filepath.Join(subDir, "pwd.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(pwdOut)) != subDir {
		t.Fatalf("expected pwd %q, got %q", subDir, strings.TrimSpace(string(pwdOut)))
	}

	// Failing dependency aborts downstream
	if err := r.Run(context.Background(), "after", nil); err == nil {
		t.Fatalf("expected failing dependency error")
	}
	if _, err := os.Stat(filepath.Join(dir, "should_not_exist")); !os.IsNotExist(err) {
		t.Fatalf("downstream task ran despite failed dependency")
	}
}
