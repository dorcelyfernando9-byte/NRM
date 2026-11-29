package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectLegacyTools(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, ".tool-versions"), []byte("# asdf\nnodejs 22.12.0\nbun 1.1.38\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".python-version"), []byte("3.12.8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.24.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rust-toolchain.toml"), []byte("[toolchain]\nchannel = \"1.83.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := DetectLegacyTools(dir)
	if got["node"] != "22.12.0" || got["bun"] != "1.1.38" || got["python"] != "3.12.8" || got["go"] != "1.24.1" || got["rust"] != "1.83.0" {
		t.Fatalf("unexpected legacy tools: %+v", got)
	}
}

func TestDetectLegacyToolsNvmrcAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".nvmrc"), []byte("v20.11.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := DetectLegacyTools(dir)
	if got["node"] != "20.11.0" {
		t.Fatalf("expected .nvmrc v20.11.0 -> 20.11.0, got %+v", got)
	}

	// .node-version takes precedence over .nvmrc
	if err := os.WriteFile(filepath.Join(dir, ".node-version"), []byte("22.1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = DetectLegacyTools(dir)
	if got["node"] != "22.1.0" {
		t.Fatalf("expected .node-version precedence, got %+v", got)
	}

	// .tool-versions takes precedence over .node-version / .nvmrc
	if err := os.WriteFile(filepath.Join(dir, ".tool-versions"), []byte("nodejs 22.12.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = DetectLegacyTools(dir)
	if got["node"] != "22.12.0" {
		t.Fatalf("expected .tool-versions precedence, got %+v", got)
	}
}

func TestDetectLegacyToolsEmptyDir(t *testing.T) {
	got := DetectLegacyTools(t.TempDir())
	if len(got) != 0 {
		t.Fatalf("expected empty map for empty dir, got %+v", got)
	}
}
