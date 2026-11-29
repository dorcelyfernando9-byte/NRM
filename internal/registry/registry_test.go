package registry

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nrm/internal/config"
)

func TestBuiltinAndCustomResolvers(t *testing.T) {
	reg := New("", map[string]config.PluginSpec{
		"zig": {
			URLTemplate: "https://ziglang.org/download/{{version}}/zig-{{os}}-{{arch}}-{{version}}.{{ext}}",
			ArchiveType: "tar.gz",
			BinDir:      ".",
			Description: "Zig compiler",
		},
	})

	goArt, err := reg.Resolve("go", "v1.27.3")
	if err != nil {
		t.Fatalf("Resolve go: %v", err)
	}
	if !strings.Contains(goArt.URL, "go1.27.3.") {
		t.Fatalf("unexpected go URL: %s", goArt.URL)
	}

	zigArt, err := reg.Resolve("zig", "0.14.0")
	if err != nil {
		t.Fatalf("Resolve zig: %v", err)
	}
	if !strings.Contains(zigArt.URL, "zig-") || zigArt.BinDir != "." {
		t.Fatalf("unexpected zig artifact: %+v", zigArt)
	}
}

func TestExtractTarGzFlattensSingleRoot(t *testing.T) {
	tmp := t.TempDir()
	tarPath := filepath.Join(tmp, "sample.tar.gz")

	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	content := []byte("#!/bin/sh\necho ok\n")
	hdr := &tar.Header{
		Name: "mytool-1.0/bin/mytool",
		Mode: 0o755,
		Size: int64(len(content)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	dest := filepath.Join(tmp, "installed")
	if err := ExtractArchive(tarPath, "tar.gz", dest, "mytool"); err != nil {
		t.Fatalf("ExtractArchive: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dest, "bin", "mytool")); err != nil {
		t.Fatalf("expected flattened binary at bin/mytool: %v", err)
	}
}

func TestExtractArchiveZipAndRawAndUnsupported(t *testing.T) {
	tmp := t.TempDir()

	// Zip archive with single top-level directory
	zipPath := filepath.Join(tmp, "sample.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	fw, err := zw.Create("tool-2.0/bin/myzip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("zip-payload")); err != nil {
		t.Fatal(err)
	}
	_ = zw.Close()
	_ = zf.Close()

	zipDest := filepath.Join(tmp, "zip-out")
	if err := ExtractArchive(zipPath, "zip", zipDest, "myzip"); err != nil {
		t.Fatalf("ExtractArchive zip: %v", err)
	}
	if _, err := os.Stat(filepath.Join(zipDest, "bin", "myzip")); err != nil {
		t.Fatalf("expected flattened zip binary: %v", err)
	}

	// Raw binary
	rawPath := filepath.Join(tmp, "rawbin")
	if err := os.WriteFile(rawPath, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rawDest := filepath.Join(tmp, "raw-out")
	if err := ExtractArchive(rawPath, "raw", rawDest, "rawtool"); err != nil {
		t.Fatalf("ExtractArchive raw: %v", err)
	}
	info, err := os.Stat(filepath.Join(rawDest, "bin", "rawtool"))
	if err != nil {
		t.Fatalf("expected raw binary at bin/rawtool: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("expected executable permissions on raw binary, got %v", info.Mode())
	}

	// Unsupported type
	if err := ExtractArchive(rawPath, "tar.xz", filepath.Join(tmp, "bad-out"), "x"); err == nil {
		t.Fatalf("expected error for unsupported archive type")
	}
}

func TestExtractArchiveZipSlipRejected(t *testing.T) {
	tmp := t.TempDir()

	// Tar.gz ZipSlip
	tarPath := filepath.Join(tmp, "evil.tar.gz")
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{
		Name: "../../evil.txt",
		Mode: 0o644,
		Size: 4,
	})
	_, _ = tw.Write([]byte("evil"))
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	if err := ExtractArchive(tarPath, "tar.gz", filepath.Join(tmp, "tar-dest"), "evil"); err == nil {
		t.Fatalf("expected ZipSlip error for tar.gz")
	}

	// Zip ZipSlip
	zipPath := filepath.Join(tmp, "evil.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	fw, _ := zw.Create("../evil.txt")
	_, _ = fw.Write([]byte("evil"))
	_ = zw.Close()
	_ = zf.Close()

	if err := ExtractArchive(zipPath, "zip", filepath.Join(tmp, "zip-dest"), "evil"); err == nil {
		t.Fatalf("expected ZipSlip error for zip")
	}
}

func TestExtractArchiveSymlinkEscapeAndPermissions(t *testing.T) {
	tmp := t.TempDir()
	outside := t.TempDir()

	// Symlink pointing to absolute outside dir
	absLinkTar := filepath.Join(tmp, "abs-symlink.tar.gz")
	f, err := os.Create(absLinkTar)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{
		Name:     "sub",
		Typeflag: tar.TypeSymlink,
		Linkname: outside,
	})
	_ = tw.WriteHeader(&tar.Header{
		Name: "sub/pwn.txt",
		Mode: 0o644,
		Size: 3,
	})
	_, _ = tw.Write([]byte("pwn"))
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	if err := ExtractArchive(absLinkTar, "tar.gz", filepath.Join(tmp, "dest1"), "tool"); err == nil {
		t.Fatalf("expected error for symlink pointing outside destDir")
	}
	if _, err := os.Stat(filepath.Join(outside, "pwn.txt")); !os.IsNotExist(err) {
		t.Fatalf("symlink escape wrote file outside destDir")
	}

	// Relative symlink escaping destDir
	relLinkTar := filepath.Join(tmp, "rel-symlink.tar.gz")
	f2, err := os.Create(relLinkTar)
	if err != nil {
		t.Fatal(err)
	}
	gz2 := gzip.NewWriter(f2)
	tw2 := tar.NewWriter(gz2)
	_ = tw2.WriteHeader(&tar.Header{
		Name:     "a/link",
		Typeflag: tar.TypeSymlink,
		Linkname: "../../../outside",
	})
	_ = tw2.Close()
	_ = gz2.Close()
	_ = f2.Close()

	if err := ExtractArchive(relLinkTar, "tar.gz", filepath.Join(tmp, "dest2"), "tool"); err == nil {
		t.Fatalf("expected error for relative symlink escaping destDir")
	}

	// Setuid/setgid bits stripped on regular files, valid relative symlink allowed
	goodTar := filepath.Join(tmp, "setuid.tar.gz")
	f3, err := os.Create(goodTar)
	if err != nil {
		t.Fatal(err)
	}
	gz3 := gzip.NewWriter(f3)
	tw3 := tar.NewWriter(gz3)
	_ = tw3.WriteHeader(&tar.Header{
		Name: "pkg/bin/tool",
		Mode: 0o4755,
		Size: 2,
	})
	_, _ = tw3.Write([]byte("ok"))
	_ = tw3.WriteHeader(&tar.Header{
		Name:     "pkg/bin/tool-alias",
		Typeflag: tar.TypeSymlink,
		Linkname: "tool",
	})
	_ = tw3.Close()
	_ = gz3.Close()
	_ = f3.Close()

	dest3 := filepath.Join(tmp, "dest3")
	if err := ExtractArchive(goodTar, "tar.gz", dest3, "tool"); err != nil {
		t.Fatalf("ExtractArchive valid tar: %v", err)
	}
	info, err := os.Stat(filepath.Join(dest3, "bin", "tool"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSetuid != 0 {
		t.Fatalf("expected setuid bit stripped, got mode %v", info.Mode())
	}

	// Unsafe toolName in raw mode
	rawFile := filepath.Join(tmp, "rawbin")
	_ = os.WriteFile(rawFile, []byte("x"), 0o644)
	if err := ExtractArchive(rawFile, "raw", filepath.Join(tmp, "dest4"), "../evil"); err == nil {
		t.Fatalf("expected error for unsafe raw toolName")
	}
}
