package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindLuaBinaryUsesEnvironPath(t *testing.T) {
	dir := t.TempDir()
	fakeLua := filepath.Join(dir, "lua")
	if err := os.WriteFile(fakeLua, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindLuaBinary([]string{"PATH=" + dir})
	if err != nil {
		t.Fatalf("FindLuaBinary failed: %v", err)
	}
	if got != fakeLua {
		t.Fatalf("got %q, want %q", got, fakeLua)
	}
}

func TestWithLuaEnvInjectsModuleAndRoot(t *testing.T) {
	env := withLuaEnv([]string{"FOO=bar", "LUA_PATH=/custom/?.lua"}, "/tmp/nrm-mod", "/proj")
	foundPath := ""
	foundRoot := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "LUA_PATH=") {
			foundPath = strings.TrimPrefix(kv, "LUA_PATH=")
		}
		if strings.HasPrefix(kv, "NRM_PROJECT_ROOT=") {
			foundRoot = strings.TrimPrefix(kv, "NRM_PROJECT_ROOT=")
		}
	}
	if !strings.Contains(foundPath, "/tmp/nrm-mod/?.lua;/custom/?.lua") {
		t.Fatalf("unexpected LUA_PATH: %q", foundPath)
	}
	if foundRoot != "/proj" {
		t.Fatalf("unexpected NRM_PROJECT_ROOT: %q", foundRoot)
	}
}
