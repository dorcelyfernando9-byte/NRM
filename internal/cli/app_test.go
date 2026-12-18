package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nrm/internal/config"
	"nrm/internal/ui"
)

func newTestApp(t *testing.T, home string) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	app := &App{
		UI: &ui.Printer{
			Out:     &outBuf,
			Err:     &errBuf,
			NoColor: true,
		},
		Paths: config.Paths{
			Home:       home,
			Toolchains: filepath.Join(home, "toolchains"),
			Cache:      filepath.Join(home, "cache"),
			Plugins:    filepath.Join(home, "plugins"),
			Shims:      filepath.Join(home, "bin"),
		},
	}
	if err := app.Paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	return app, &outBuf, &errBuf
}

// markInstalled fakes an installed toolchain so tests never touch the network.
func markInstalled(t *testing.T, home, tool, ver string) string {
	t.Helper()
	dir := filepath.Join(home, "toolchains", tool, ver)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".nrm-ok"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "bin")
}

func TestPerDirectoryVersionIsolation(t *testing.T) {
	home := t.TempDir()
	// Create fake installed toolchains for go@1.22.0, go@1.27.3, and global node@22.12.0
	for _, tc := range []struct{ tool, ver string }{
		{"go", "1.22.0"},
		{"go", "1.27.3"},
		{"node", "22.12.0"},
	} {
		binDir := filepath.Join(home, "toolchains", tc.tool, tc.ver, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "toolchains", tc.tool, tc.ver, ".nrm-ok"), []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Global config: node@22.12.0
	if err := config.SaveProject(filepath.Join(home, config.ManifestFile), &config.ProjectConfig{
		Tools: map[string]string{"node": "22.12.0"},
	}); err != nil {
		t.Fatal(err)
	}

	// Project A: go@1.22.0
	dirA := t.TempDir()
	if err := config.SaveProject(filepath.Join(dirA, config.ManifestFile), &config.ProjectConfig{
		Name:  "proj-a",
		Tools: map[string]string{"go": "1.22.0"},
	}); err != nil {
		t.Fatal(err)
	}

	// Project B: go@1.27.3
	dirB := t.TempDir()
	if err := config.SaveProject(filepath.Join(dirB, config.ManifestFile), &config.ProjectConfig{
		Name:  "proj-b",
		Tools: map[string]string{"go": "1.27.3"},
	}); err != nil {
		t.Fatal(err)
	}

	origWD, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWD) }()

	// Verify dirA gets go@1.22.0 + global node@22.12.0
	if err := os.Chdir(dirA); err != nil {
		t.Fatal(err)
	}
	appA, outA, _ := newTestApp(t, home)
	if code := appA.Execute(context.Background(), []string{"env", "--shell", "bash"}); code != 0 {
		t.Fatalf("env in dirA failed with code %d", code)
	}
	envA := outA.String()
	if !strings.Contains(envA, filepath.Join("go", "1.22.0", "bin")) {
		t.Fatalf("expected go@1.22.0 in dirA env, got:\n%s", envA)
	}
	if strings.Contains(envA, filepath.Join("go", "1.27.3", "bin")) {
		t.Fatalf("dirA leaked go@1.27.3:\n%s", envA)
	}
	if !strings.Contains(envA, filepath.Join("node", "22.12.0", "bin")) {
		t.Fatalf("expected global node@22.12.0 in dirA env, got:\n%s", envA)
	}

	// Verify dirB gets go@1.27.3
	if err := os.Chdir(dirB); err != nil {
		t.Fatal(err)
	}
	appB, outB, _ := newTestApp(t, home)
	if code := appB.Execute(context.Background(), []string{"env", "--shell", "bash"}); code != 0 {
		t.Fatalf("env in dirB failed with code %d", code)
	}
	envB := outB.String()
	if !strings.Contains(envB, filepath.Join("go", "1.27.3", "bin")) {
		t.Fatalf("expected go@1.27.3 in dirB env, got:\n%s", envB)
	}
	if strings.Contains(envB, filepath.Join("go", "1.22.0", "bin")) {
		t.Fatalf("dirB leaked go@1.22.0:\n%s", envB)
	}
}

func TestCLISubcommandsAndErrors(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	origWD, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWD) }()
	if err := os.Chdir(proj); err != nil {
		t.Fatal(err)
	}

	app, out, errOut := newTestApp(t, home)
	if code := app.Execute(context.Background(), []string{"init"}); code != 0 {
		t.Fatalf("init failed: %s", errOut.String())
	}
	if _, err := os.Stat(filepath.Join(proj, config.ManifestFile)); err != nil {
		t.Fatalf("nrm.toml not created: %v", err)
	}

	out.Reset()
	if code := app.Execute(context.Background(), []string{"sysinfo"}); code != 0 {
		t.Fatalf("sysinfo failed: %s", errOut.String())
	}
	if !strings.Contains(out.String(), "NRM_HOME") {
		t.Fatalf("sysinfo missing NRM_HOME: %s", out.String())
	}

	out.Reset()
	markInstalled(t, home, "go", "1.27.3") // init pins go@1.27.3; avoid auto-install
	if code := app.Execute(context.Background(), []string{"run", "hello"}); code != 0 {
		t.Fatalf("run hello failed: %s", errOut.String())
	}

	// Error cases
	if code := app.Execute(context.Background(), []string{"use", "invalid-spec"}); code == 0 {
		t.Fatalf("expected non-zero exit for invalid tool spec")
	}
	if code := app.Execute(context.Background(), []string{"get", "not-a-repo"}); code == 0 {
		t.Fatalf("expected non-zero exit for invalid github repo")
	}
	if code := app.Execute(context.Background(), []string{"run", "nonexistent-task"}); code == 0 {
		t.Fatalf("expected non-zero exit for missing task")
	}
}

func TestWhichWhereUninstallPruneCompletion(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	origWD, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWD) }()
	if err := os.Chdir(proj); err != nil {
		t.Fatal(err)
	}

	// Legacy .tool-versions compatibility without nrm.toml
	if err := os.WriteFile(filepath.Join(proj, ".tool-versions"), []byte("go 1.24.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(home, "toolchains", "go", "1.24.0", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goBin := filepath.Join(binDir, "go")
	if err := os.WriteFile(goBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "cache", "dummy.tar.gz"), []byte("1234"), 0o644); err != nil {
		// Ensure cache dir exists first
		_ = os.MkdirAll(filepath.Join(home, "cache"), 0o755)
		if err := os.WriteFile(filepath.Join(home, "cache", "dummy.tar.gz"), []byte("1234"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	app, out, errOut := newTestApp(t, home)

	if code := app.Execute(context.Background(), []string{"which", "go"}); code != 0 {
		t.Fatalf("which go failed: %s", errOut.String())
	}
	if !strings.Contains(out.String(), goBin) {
		t.Fatalf("which go returned %q, want %q", out.String(), goBin)
	}

	out.Reset()
	if code := app.Execute(context.Background(), []string{"where", "go"}); code != 0 {
		t.Fatalf("where go failed: %s", errOut.String())
	}
	if !strings.Contains(out.String(), filepath.Join("go", "1.24.0")) {
		t.Fatalf("where go returned %q", out.String())
	}

	out.Reset()
	if code := app.Execute(context.Background(), []string{"completion", "zsh"}); code != 0 {
		t.Fatalf("completion zsh failed: %s", errOut.String())
	}
	if !strings.Contains(out.String(), "#compdef nrm") {
		t.Fatalf("unexpected completion output: %s", out.String())
	}

	if code := app.Execute(context.Background(), []string{"prune"}); code != 0 {
		t.Fatalf("prune failed: %s", errOut.String())
	}
	if code := app.Execute(context.Background(), []string{"uninstall", "go@1.24.0"}); code != 0 {
		t.Fatalf("uninstall failed: %s", errOut.String())
	}
	if _, err := os.Stat(filepath.Join(home, "toolchains", "go", "1.24.0")); !os.IsNotExist(err) {
		t.Fatalf("expected toolchain directory to be removed")
	}
}

func TestCLIEdgeCasesAndSubcommands(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	origWD, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWD) }()
	if err := os.Chdir(proj); err != nil {
		t.Fatal(err)
	}

	app, out, errOut := newTestApp(t, home)

	// Help and version
	if code := app.Execute(context.Background(), []string{"--help"}); code != 0 {
		t.Fatalf("--help exited %d", code)
	}
	out.Reset()
	if code := app.Execute(context.Background(), []string{"version"}); code != 0 || !strings.Contains(out.String(), Version) {
		t.Fatalf("version failed: code=%d out=%q", code, out.String())
	}

	// Unknown command returns exit code 2
	if code := app.Execute(context.Background(), []string{"not-a-command"}); code != 2 {
		t.Fatalf("expected exit code 2 for unknown command, got %d", code)
	}

	// Init with go.mod, then duplicate init fails
	if err := os.WriteFile(filepath.Join(proj, "go.mod"), []byte("module demo\n\ngo 1.24.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := app.Execute(context.Background(), []string{"init"}); code != 0 {
		t.Fatalf("init failed: %s", errOut.String())
	}
	if code := app.Execute(context.Background(), []string{"init"}); code == 0 {
		t.Fatalf("expected duplicate init to fail")
	}

	// list and plugins never need the network.
	for _, sub := range []string{"list", "plugins"} {
		out.Reset()
		errOut.Reset()
		if code := app.Execute(context.Background(), []string{sub}); code != 0 {
			t.Fatalf("%s failed: %s", sub, errOut.String())
		}
	}

	// Invalid hook / completion / which / where / uninstall errors
	for _, args := range [][]string{
		{"hook", "powershell"},
		{"completion", "powershell"},
		{"which", "definitely-missing-binary-xyz"},
		{"where", "missing-tool"},
		{"uninstall", "badspec"},
		{"uninstall", "go@9.9.9"},
	} {
		if code := app.Execute(context.Background(), args); code == 0 {
			t.Fatalf("expected non-zero exit for %v", args)
		}
	}

	// exec -- runs with isolated tool on PATH
	binDir := markInstalled(t, home, "go", "1.27.3")
	marker := filepath.Join(proj, "exec-ok.txt")
	fakeTool := filepath.Join(binDir, "my-isolated-tool")
	if err := os.WriteFile(fakeTool, []byte("#!/bin/sh\necho ok > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code := app.Execute(context.Background(), []string{"exec", "--", "my-isolated-tool"}); code != 0 {
		t.Fatalf("exec failed: %s", errOut.String())
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected isolated tool to run via exec: %v", err)
	}

	// doctor succeeds once runtime is present (.nrm-ok marker, created above)
	out.Reset()
	errOut.Reset()
	if code := app.Execute(context.Background(), []string{"doctor"}); code != 0 {
		t.Fatalf("expected doctor to pass after runtime installed (code=%d): %s", code, errOut.String())
	}
}
