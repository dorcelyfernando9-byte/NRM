package sysinfo

import "testing"

func TestMatchAssetLinuxAmd64(t *testing.T) {
	info := Info{OS: "linux", Arch: "amd64", Libc: "glibc"}
	assets := []AssetCandidate{
		{Name: "lang-1.2.0-darwin-arm64.tar.gz", URL: "https://example.com/mac.tar.gz"},
		{Name: "lang-1.2.0-x86_64-unknown-linux-gnu.tar.gz.sha256", URL: "https://example.com/sha"},
		{Name: "lang-1.2.0-x86_64-unknown-linux-gnu.tar.gz", URL: "https://example.com/linux.tar.gz"},
		{Name: "lang-1.2.0-x86_64-pc-windows-msvc.zip", URL: "https://example.com/win.zip"},
	}

	best, err := MatchAsset(assets, info)
	if err != nil {
		t.Fatalf("MatchAsset: %v", err)
	}
	if best.Name != "lang-1.2.0-x86_64-unknown-linux-gnu.tar.gz" {
		t.Fatalf("unexpected match: %s", best.Name)
	}
}

func TestMatchAssetNoCompatible(t *testing.T) {
	info := Info{OS: "linux", Arch: "arm64", Libc: "glibc"}
	assets := []AssetCandidate{
		{Name: "lang-1.0.0-windows-amd64.zip", URL: "https://example.com/win.zip"},
	}
	if _, err := MatchAsset(assets, info); err == nil {
		t.Fatalf("expected error when no asset matches OS/Arch")
	}
}

func TestMatchAssetLibcAndArchivePreference(t *testing.T) {
	// Musl preference on Linux musl
	muslInfo := Info{OS: "linux", Arch: "amd64", Libc: "musl"}
	assets := []AssetCandidate{
		{Name: "tool-x86_64-unknown-linux-gnu.tar.gz", URL: "https://example.com/gnu.tar.gz"},
		{Name: "tool-x86_64-unknown-linux-musl.tar.gz", URL: "https://example.com/musl.tar.gz"},
		{Name: "tool-x86_64-unknown-linux-musl.tar.gz.sig", URL: "https://example.com/sig"},
		{Name: "tool-x86_64-unknown-linux-musl.deb", URL: "https://example.com/deb"},
	}
	best, err := MatchAsset(assets, muslInfo)
	if err != nil {
		t.Fatalf("MatchAsset musl: %v", err)
	}
	if best.Name != "tool-x86_64-unknown-linux-musl.tar.gz" {
		t.Fatalf("expected musl tarball, got %s", best.Name)
	}

	// Windows prefers .zip over .tar.gz
	winInfo := Info{OS: "windows", Arch: "amd64", Libc: "msvc"}
	winAssets := []AssetCandidate{
		{Name: "tool-windows-x86_64.tar.gz", URL: "https://example.com/win.tar.gz"},
		{Name: "tool-windows-x86_64.zip", URL: "https://example.com/win.zip"},
		{Name: "tool-windows-x86_64.msi", URL: "https://example.com/win.msi"},
	}
	bestWin, err := MatchAsset(winAssets, winInfo)
	if err != nil {
		t.Fatalf("MatchAsset windows: %v", err)
	}
	if bestWin.Name != "tool-windows-x86_64.zip" {
		t.Fatalf("expected windows zip, got %s", bestWin.Name)
	}
}

func TestArchiveTypeFromName(t *testing.T) {
	cases := map[string]string{
		"foo.tar.gz": "tar.gz",
		"foo.TGZ":    "tar.gz",
		"foo.zip":    "zip",
		"foo-linux":  "raw",
	}
	for name, want := range cases {
		if got := ArchiveTypeFromName(name); got != want {
			t.Fatalf("ArchiveTypeFromName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestMatchAssetBoundaryTokens(t *testing.T) {
	// 386 must NOT match x86_64
	info386 := Info{OS: "linux", Arch: "386", Libc: "glibc"}
	assets := []AssetCandidate{
		{Name: "tool-linux-x86_64.tar.gz", URL: "https://example.com/64.tar.gz"},
	}
	if _, err := MatchAsset(assets, info386); err == nil {
		t.Fatalf("expected 386 not to match x86_64 asset")
	}

	// darwin "mac" must NOT match "emacs" or "machine"
	darwinInfo := Info{OS: "darwin", Arch: "arm64", Libc: "libSystem"}
	macAssets := []AssetCandidate{
		{Name: "emacs-linux-arm64.tar.gz", URL: "https://example.com/emacs.tar.gz"},
		{Name: "machine-arm64.tar.gz", URL: "https://example.com/machine.tar.gz"},
	}
	if _, err := MatchAsset(macAssets, darwinInfo); err == nil {
		t.Fatalf("expected darwin not to match emacs/machine")
	}
}
