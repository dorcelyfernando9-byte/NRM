package bios

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"nrm/internal/config"
)

// Version identifies the NRM BIOS / POST subsystem ("Danger.go 2").
const Version = "2.0"

// Check represents a single Power-On Self-Test (POST) verification.
type Check struct {
	Name   string
	OK     bool
	Warn   bool
	Detail string
}

// Report holds the full startup POST diagnostics for NRM.
type Report struct {
	BIOSVersion string
	BootMode    string
	OS          string
	Arch        string
	Checks      []Check
}

// OK returns true when no fatal POST check failed.
func (r Report) OK() bool {
	for _, c := range r.Checks {
		if !c.OK && !c.Warn {
			return false
		}
	}
	return true
}

// BootMode returns the active NRM boot mode: "normal", "safe", or "danger".
func BootMode() string {
	switch os.Getenv("NRM_BOOT_MODE") {
	case "safe":
		return "safe"
	case "danger":
		return "danger"
	default:
		if os.Getenv("NRM_ALLOW_INSECURE") == "1" || os.Getenv("NRM_ALLOW_PRIVATE_HOSTS") == "1" {
			return "danger"
		}
		return "normal"
	}
}

// POST executes Power-On Self-Test checks modeled after a PC BIOS.
func POST(paths config.Paths) Report {
	r := Report{
		BIOSVersion: Version,
		BootMode:    BootMode(),
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
	}

	// 1. Supported OS / Architecture
	supportedOS := runtime.GOOS == "linux" || runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "freebsd"
	r.Checks = append(r.Checks, Check{
		Name:   "platform",
		OK:     supportedOS,
		Detail: fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
	})

	// 2. NRM_HOME resolution and writability
	homeOK := paths.Home != ""
	homeDetail := paths.Home
	if homeOK {
		if err := os.MkdirAll(paths.Home, 0o755); err != nil {
			homeOK = false
			homeDetail = fmt.Sprintf("cannot create %s: %v", paths.Home, err)
		} else {
			probe := filepath.Join(paths.Home, ".bios-probe")
			if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
				homeOK = false
				homeDetail = fmt.Sprintf("not writable: %v", err)
			} else {
				_ = os.Remove(probe)
				homeDetail = fmt.Sprintf("%s (writable)", paths.Home)
			}
		}
	}
	r.Checks = append(r.Checks, Check{
		Name:   "nrm_home",
		OK:     homeOK,
		Detail: homeDetail,
	})

	// 3. Risky / Danger flags check
	insecure := os.Getenv("NRM_ALLOW_INSECURE") == "1"
	priv := os.Getenv("NRM_ALLOW_PRIVATE_HOSTS") == "1"
	if insecure || priv {
		r.Checks = append(r.Checks, Check{
			Name:   "danger_flags",
			OK:     false,
			Warn:   true,
			Detail: fmt.Sprintf("relaxed firewall active (NRM_ALLOW_INSECURE=%t, NRM_ALLOW_PRIVATE_HOSTS=%t)", insecure, priv),
		})
	} else {
		r.Checks = append(r.Checks, Check{
			Name:   "danger_flags",
			OK:     true,
			Detail: "strict mode (no relaxed firewall overrides)",
		})
	}

	// 4. GitHub token presence (informational)
	if os.Getenv("GITHUB_TOKEN") != "" {
		r.Checks = append(r.Checks, Check{
			Name:   "github_token",
			OK:     true,
			Detail: "configured (5000 req/h)",
		})
	} else {
		r.Checks = append(r.Checks, Check{
			Name:   "github_token",
			OK:     false,
			Warn:   true,
			Detail: "not set (anonymous rate limit: 60 req/h)",
		})
	}

	return r
}
