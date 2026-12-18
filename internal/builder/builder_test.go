package builder

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestLuaCandidateTargets(t *testing.T) {
	got54 := luaCandidateTargets("linux", "5.4.7")
	want54 := []string{"linux-readline", "linux", "posix"}
	if !reflect.DeepEqual(got54, want54) {
		t.Fatalf("linux 5.4.7: got %v, want %v", got54, want54)
	}

	got53 := luaCandidateTargets("linux", "5.3.6")
	want53 := []string{"linux", "posix"}
	if !reflect.DeepEqual(got53, want53) {
		t.Fatalf("linux 5.3.6: got %v, want %v", got53, want53)
	}

	gotMac := luaCandidateTargets("darwin", "5.4.7")
	if !reflect.DeepEqual(gotMac, []string{"macosx", "posix"}) {
		t.Fatalf("darwin: got %v", gotMac)
	}
}

func TestIsLua54OrNewer(t *testing.T) {
	cases := map[string]bool{
		"5.4.7":  true,
		"v5.4.0": true,
		"5.5.0":  true,
		"6.0.0":  true,
		"5.3.6":  false,
		"5.1.5":  false,
		"bad":    false,
	}
	for v, want := range cases {
		if got := isLua54OrNewer(v); got != want {
			t.Errorf("isLua54OrNewer(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestBuildLuaFallbackAndInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell Makefile test runs on unix")
	}
	dir := t.TempDir()
	// Simulated Lua Makefile: fails on linux-readline, succeeds on linux, installs bin/lua.
	makefile := `
.PHONY: linux-readline linux posix clean install
linux-readline:
	@echo "readline missing" >&2; exit 1
linux:
	@mkdir -p src && printf '#!/bin/sh\necho "Lua 5.4.7"\n' > src/lua && chmod +x src/lua
posix:
	@exit 1
clean:
	@rm -rf src
install:
	@mkdir -p $(INSTALL_TOP)/bin && cp src/lua $(INSTALL_TOP)/bin/lua
`
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Build(context.Background(), dir, Spec{
		Kind:    "lua-make",
		Tool:    "lua",
		Version: "5.4.7",
		GOOS:    "linux",
	}, nil)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "lua")); err != nil {
		t.Fatalf("expected installed binary bin/lua: %v", err)
	}
}
