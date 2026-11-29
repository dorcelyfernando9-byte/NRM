package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, ManifestFile)

	orig := &ProjectConfig{
		Name: "demo-app",
		Tools: map[string]string{
			"go":   "1.27.3",
			"node": "22.12.0",
		},
		Env: map[string]string{
			"APP_ENV": "test",
		},
		Tasks: map[string]TaskSpec{
			"lint": {Cmd: "go vet ./..."},
			"build": {
				Cmd:     "go build ./...",
				Desc:    "Build project",
				Depends: []string{"lint"},
			},
		},
	}

	if err := SaveProject(manifest, orig); err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	loaded, err := LoadProject(manifest)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}

	if loaded.Name != orig.Name {
		t.Fatalf("name mismatch: got %q, want %q", loaded.Name, orig.Name)
	}
	if loaded.Tools["go"] != "1.27.3" || loaded.Tools["node"] != "22.12.0" {
		t.Fatalf("tools mismatch: %+v", loaded.Tools)
	}
	if loaded.Env["APP_ENV"] != "test" {
		t.Fatalf("env mismatch: %+v", loaded.Env)
	}
	if loaded.Tasks["build"].Desc != "Build project" || len(loaded.Tasks["build"].Depends) != 1 || loaded.Tasks["build"].Depends[0] != "lint" {
		t.Fatalf("task build mismatch: %+v", loaded.Tasks["build"])
	}
}

func TestFindManifestWalksUp(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, ManifestFile)
	if err := os.WriteFile(manifest, []byte("[tools]\ngo = \"1.27.3\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	found, err := FindManifest(sub)
	if err != nil {
		t.Fatalf("FindManifest: %v", err)
	}
	if found != manifest {
		t.Fatalf("got %q, want %q", found, manifest)
	}
}

func TestLockSaveLoad(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, LockFile)

	entries := []LockEntry{
		{Tool: "go", Version: "1.27.3", OS: "linux", Arch: "amd64", URL: "https://example.com/go.tar.gz", SHA256: "abc123"},
	}
	if err := SaveLock(lockPath, entries); err != nil {
		t.Fatalf("SaveLock: %v", err)
	}
	got, err := LoadLock(lockPath)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}
	if got["go"].SHA256 != "abc123" || got["go"].Version != "1.27.3" {
		t.Fatalf("unexpected lock entry: %+v", got["go"])
	}
}

func TestParseTOMLInvalidStrings(t *testing.T) {
	cases := []string{
		"name = \"\n",
		"name = '\n",
		"name = \"bad\\qescape\"\n",
		"name = \"a\" \"b\"\n",
		"name = 'a'b'\n",
	}
	for _, tc := range cases {
		if _, err := ParseTOML(tc); err == nil {
			t.Fatalf("expected parse error for %q", tc)
		}
	}
}
