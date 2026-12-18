package bios

import (
	"path/filepath"
	"testing"

	"nrm/internal/config"
)

func TestPOSTPassesInTempHome(t *testing.T) {
	home := t.TempDir()
	paths := config.Paths{
		Home:       home,
		Toolchains: filepath.Join(home, "toolchains"),
		Cache:      filepath.Join(home, "cache"),
		Plugins:    filepath.Join(home, "plugins"),
		Shims:      filepath.Join(home, "bin"),
	}
	report := POST(paths)
	if report.BIOSVersion != "2.0" {
		t.Fatalf("expected BIOS v2.0, got %q", report.BIOSVersion)
	}
	if !report.OK() {
		t.Fatalf("expected POST to succeed, got %+v", report.Checks)
	}
}

func TestBootModeDangerWhenInsecure(t *testing.T) {
	t.Setenv("NRM_BOOT_MODE", "")
	t.Setenv("NRM_ALLOW_INSECURE", "1")
	if got := BootMode(); got != "danger" {
		t.Fatalf("expected danger boot mode, got %q", got)
	}
}
