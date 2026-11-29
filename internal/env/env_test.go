package env

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nrm/internal/config"
	"nrm/internal/registry"
)

func TestComputeIsolationAndPrecedence(t *testing.T) {
	home := t.TempDir()
	paths := config.Paths{
		Home:       home,
		Toolchains: filepath.Join(home, "toolchains"),
		Cache:      filepath.Join(home, "cache"),
		Plugins:    filepath.Join(home, "plugins"),
		Shims:      filepath.Join(home, "bin"),
	}

	goOldBin := filepath.Join(paths.ToolchainDir("go", "1.22.0"), "bin")
	goNewBin := filepath.Join(paths.ToolchainDir("go", "1.27.3"), "bin")
	if err := os.MkdirAll(goOldBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(goNewBin, 0o755); err != nil {
		t.Fatal(err)
	}

	reg := registry.New(paths.Plugins, nil)
	cfg := &config.ProjectConfig{
		Tools: map[string]string{"go": "1.27.3"},
		Env: map[string]string{
			"MY_VAR":   "hello world",
			"FROM_ENV": "${BASE_ONLY}",
		},
	}

	baseEnv := []string{
		"PATH=" + goOldBin + "/." + string(os.PathListSeparator) + "/usr/local/bin" + string(os.PathListSeparator) + "/usr/bin",
		"HOME=/tmp/home",
		"BASE_ONLY=from-base",
	}

	computed := Compute(paths, reg, cfg, baseEnv)
	if computed.Vars["GOROOT"] != paths.ToolchainDir("go", "1.27.3") {
		t.Fatalf("expected GOROOT=%q, got %q", paths.ToolchainDir("go", "1.27.3"), computed.Vars["GOROOT"])
	}
	if computed.Vars["MY_VAR"] != "hello world" {
		t.Fatalf("expected MY_VAR, got %q", computed.Vars["MY_VAR"])
	}
	if computed.Vars["FROM_ENV"] != "from-base" {
		t.Fatalf("expected FROM_ENV expanded from baseEnv, got %q", computed.Vars["FROM_ENV"])
	}
	if strings.Contains(computed.FullPATH, goOldBin) {
		t.Fatalf("old toolchain path leaked into FullPATH: %s", computed.FullPATH)
	}
	if !strings.HasPrefix(computed.FullPATH, goNewBin+string(os.PathListSeparator)) {
		t.Fatalf("expected new toolchain bin at start of FullPATH, got %s", computed.FullPATH)
	}
	if !strings.Contains(computed.FullPATH, "/usr/local/bin") {
		t.Fatalf("expected system PATH preserved, got %s", computed.FullPATH)
	}
}

func TestMergeEnvNoDuplicates(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"FOO=old",
		"BAR=keep",
		"MALFORMED_NO_EQ",
	}
	c := ComputedEnv{
		FullPATH: "/custom/bin:/usr/bin",
		Vars:     map[string]string{"FOO": "new", "BAZ": "added"},
	}
	merged := MergeEnv(base, c)

	counts := map[string]int{}
	vals := map[string]string{}
	for _, kv := range merged {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			t.Fatalf("unexpected malformed entry in merged env: %q", kv)
		}
		k, v := kv[:idx], kv[idx+1:]
		counts[k]++
		vals[k] = v
	}

	if counts["PATH"] != 1 || vals["PATH"] != "/custom/bin:/usr/bin" {
		t.Fatalf("unexpected PATH: count=%d val=%q", counts["PATH"], vals["PATH"])
	}
	if counts["FOO"] != 1 || vals["FOO"] != "new" {
		t.Fatalf("unexpected FOO: count=%d val=%q", counts["FOO"], vals["FOO"])
	}
	if vals["BAR"] != "keep" || vals["BAZ"] != "added" {
		t.Fatalf("missing expected vars: %+v", vals)
	}
}

func TestShellExportsQuoting(t *testing.T) {
	c := ComputedEnv{
		FullPATH: "/dir with spaces/bin:/usr/bin",
		Vars: map[string]string{
			"QUOTE":      "it's $SAFE `echo nope`",
			"BACKSLASH":  `C:\path\`,
			"BAD;rm -rf": "injected",
			"1INVALID":   "bad",
		},
	}

	bashOut := ShellExports("bash", c)
	if !strings.Contains(bashOut, "export PATH='/dir with spaces/bin:/usr/bin'") {
		t.Fatalf("unexpected bash PATH export: %s", bashOut)
	}
	if !strings.Contains(bashOut, "export QUOTE='it'\"'\"'s $SAFE `echo nope`'") {
		t.Fatalf("unsafe bash quoting: %s", bashOut)
	}
	if strings.Contains(bashOut, "BAD") || strings.Contains(bashOut, "1INVALID") {
		t.Fatalf("invalid env key was not filtered in bash: %s", bashOut)
	}

	fishOut := ShellExports("fish", c)
	if !strings.Contains(fishOut, "set -gx PATH '/dir with spaces/bin:/usr/bin';") {
		t.Fatalf("unexpected fish PATH export: %s", fishOut)
	}
	if !strings.Contains(fishOut, `set -gx QUOTE 'it\'s $SAFE `+"`echo nope`';") {
		t.Fatalf("unsafe fish quoting: %s", fishOut)
	}
	if !strings.Contains(fishOut, `set -gx BACKSLASH 'C:\\path\\';`) {
		t.Fatalf("fish backslash not escaped: %s", fishOut)
	}
	if strings.Contains(fishOut, "BAD") || strings.Contains(fishOut, "1INVALID") {
		t.Fatalf("invalid env key was not filtered in fish: %s", fishOut)
	}
}

func TestShellHookSupportedAndUnsupported(t *testing.T) {
	for _, sh := range []string{"bash", "zsh", "fish"} {
		out, err := ShellHook(sh)
		if err != nil {
			t.Fatalf("ShellHook(%q) error: %v", sh, err)
		}
		if !strings.Contains(out, "_nrm_hook") {
			t.Fatalf("ShellHook(%q) missing _nrm_hook: %s", sh, out)
		}
	}
	if _, err := ShellHook("powershell"); err == nil {
		t.Fatalf("expected error for unsupported shell")
	}
}
