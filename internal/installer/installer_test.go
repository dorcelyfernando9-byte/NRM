package installer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nrm/internal/config"
	"nrm/internal/firewall"
	"nrm/internal/registry"
	"nrm/internal/ui"
)

func buildTestTarGz(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := []byte("echo hello-from-tool\n")
	if err := tw.WriteHeader(&tar.Header{
		Name: "tool-1.0/bin/hello",
		Mode: 0o755,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestInstallAllParallelAndCached(t *testing.T) {
	tarBytes := buildTestTarGz(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarBytes)
	}))
	defer srv.Close()

	home := t.TempDir()
	paths := config.Paths{
		Home:       home,
		Toolchains: filepath.Join(home, "toolchains"),
		Cache:      filepath.Join(home, "cache"),
		Plugins:    filepath.Join(home, "plugins"),
		Shims:      filepath.Join(home, "bin"),
	}

	inst := New(paths, ui.New())
	inst.Firewall = firewall.Permissive()
	arts := []registry.Artifact{
		{
			Tool:        "hello",
			Version:     "1.0.0",
			OS:          "linux",
			Arch:        "amd64",
			URL:         srv.URL + "/hello.tar.gz",
			ArchiveType: "tar.gz",
			BinDir:      "bin",
		},
	}

	// First install: downloads & extracts
	res1, err := inst.InstallAll(context.Background(), arts, map[string]config.LockEntry{}, 2)
	if err != nil {
		t.Fatalf("InstallAll 1: %v", err)
	}
	if res1[0].Cached || res1[0].SHA256 == "" {
		t.Fatalf("expected fresh download with sha256, got %+v", res1[0])
	}
	if _, err := os.Stat(filepath.Join(paths.ToolchainDir("hello", "1.0.0"), "bin", "hello")); err != nil {
		t.Fatalf("binary missing after install: %v", err)
	}

	// Second install: hits cache and preserves SHA256 from .nrm-ok
	res2, err := inst.InstallAll(context.Background(), arts, map[string]config.LockEntry{}, 2)
	if err != nil {
		t.Fatalf("InstallAll 2: %v", err)
	}
	if !res2[0].Cached {
		t.Fatalf("expected cached result on second run")
	}
	if res2[0].SHA256 != res1[0].SHA256 {
		t.Fatalf("expected cached SHA256 %q, got %q", res1[0].SHA256, res2[0].SHA256)
	}

	// Concurrent duplicate URLs and tool@version should not race
	_ = os.RemoveAll(paths.ToolchainDir("hello", "1.0.0"))
	_ = os.RemoveAll(paths.Cache)
	dupArts := []registry.Artifact{arts[0], arts[0], arts[0]}
	resDup, err := inst.InstallAll(context.Background(), dupArts, map[string]config.LockEntry{}, 3)
	if err != nil {
		t.Fatalf("InstallAll duplicate concurrent: %v", err)
	}
	if len(resDup) != 3 || resDup[0].SHA256 == "" {
		t.Fatalf("unexpected duplicate install results: %+v", resDup)
	}

	// Lockfile mismatch should fail
	_ = os.RemoveAll(paths.ToolchainDir("hello", "1.0.0"))
	badLock := map[string]config.LockEntry{
		"hello": {Tool: "hello", Version: "1.0.0", URL: arts[0].URL, SHA256: "0000deadbeef"},
	}
	if _, err := inst.InstallAll(context.Background(), arts, badLock, 1); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}
}
