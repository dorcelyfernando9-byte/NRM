package sysinfo

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Info describes the host OS, CPU architecture, libc, and environment.
type Info struct {
	OS     string
	Arch   string
	CPUs   int
	Distro string
	Libc   string
	Shell  string
}

// Detect inspects the current operating system, architecture, distro, and libc.
func Detect() Info {
	info := Info{
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		CPUs:   runtime.NumCPU(),
		Distro: runtime.GOOS,
		Libc:   "unknown",
		Shell:  filepath.Base(os.Getenv("SHELL")),
	}
	if info.Shell == "" || info.Shell == "." {
		info.Shell = "sh"
	}

	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "PRETTY_NAME=") {
					info.Distro = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
					break
				}
			}
		}
		if matches, _ := filepath.Glob("/lib/ld-musl-*.so*"); len(matches) > 0 {
			info.Libc = "musl"
		} else {
			info.Libc = "glibc"
		}
	} else if runtime.GOOS == "darwin" {
		info.Libc = "libSystem"
	} else if runtime.GOOS == "windows" {
		info.Libc = "msvc"
	}

	return info
}

// AssetCandidate represents a downloadable release asset (e.g. from GitHub Releases).
type AssetCandidate struct {
	Name        string
	URL         string
	Size        int64
	ContentType string
}

// MatchAsset picks the best matching release asset for the host OS/Arch.
func MatchAsset(assets []AssetCandidate, info Info) (AssetCandidate, error) {
	osAliases := map[string][]string{
		"linux":   {"linux", "unknown-linux-gnu", "unknown-linux-musl"},
		"darwin":  {"darwin", "macos", "osx", "apple-darwin", "mac"},
		"windows": {"windows", "win64", "win32", "pc-windows-msvc", "pc-windows-gnu"},
	}[info.OS]
	if len(osAliases) == 0 {
		osAliases = []string{info.OS}
	}

	archAliases := map[string][]string{
		"amd64": {"amd64", "x86_64", "x64", "64bit"},
		"arm64": {"arm64", "aarch64"},
		"386":   {"386", "i686", "x86"},
	}[info.Arch]
	if len(archAliases) == 0 {
		archAliases = []string{info.Arch}
	}

	var best AssetCandidate
	bestScore := -1

	for _, a := range assets {
		low := strings.ToLower(a.Name)

		// Skip checksums, signatures, source tarballs, and OS-specific package installers
		if strings.HasSuffix(low, ".sha256") ||
			strings.HasSuffix(low, ".sha512") ||
			strings.HasSuffix(low, ".sig") ||
			strings.HasSuffix(low, ".asc") ||
			strings.HasSuffix(low, ".sbom") ||
			strings.HasSuffix(low, ".deb") ||
			strings.HasSuffix(low, ".rpm") ||
			strings.HasSuffix(low, ".msi") ||
			strings.HasSuffix(low, ".pkg") ||
			strings.Contains(low, "source") ||
			strings.Contains(low, "-src.") {
			continue
		}

		// Must be a supported archive or raw binary
		archiveScore := 0
		switch {
		case strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz"):
			archiveScore = 30
		case strings.HasSuffix(low, ".zip"):
			if info.OS == "windows" {
				archiveScore = 35
			} else {
				archiveScore = 25
			}
		case !strings.Contains(filepath.Base(low), ".") || strings.HasSuffix(low, ".exe"):
			archiveScore = 15
		default:
			continue
		}

		osMatched := false
		for _, alias := range osAliases {
			if hasAliasToken(low, alias) {
				osMatched = true
				break
			}
		}
		if !osMatched {
			continue
		}

		archMatched := false
		for _, alias := range archAliases {
			if hasAliasToken(low, alias) {
				archMatched = true
				break
			}
		}
		if !archMatched {
			continue
		}

		score := 100 + archiveScore
		if info.OS == "linux" && info.Libc == "glibc" && strings.Contains(low, "gnu") {
			score += 10
		}
		if info.OS == "linux" && info.Libc == "musl" && strings.Contains(low, "musl") {
			score += 10
		}

		if score > bestScore {
			bestScore = score
			best = a
		}
	}

	if bestScore < 0 {
		return AssetCandidate{}, fmt.Errorf("no compatible release asset found for %s/%s (%s)", info.OS, info.Arch, info.Libc)
	}
	return best, nil
}

// ArchiveTypeFromName infers archive type from asset filename.
func ArchiveTypeFromName(name string) string {
	low := strings.ToLower(name)
	switch {
	case strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz"):
		return "tar.gz"
	case strings.HasSuffix(low, ".zip"):
		return "zip"
	default:
		return "raw"
	}
}

func hasAliasToken(name, alias string) bool {
	if alias == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(name[start:], alias)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(alias)

		leftOK := pos == 0 || !isAlnum(name[pos-1])
		rightOK := end == len(name) || !isAlnum(name[end])
		if leftOK && rightOK {
			// Avoid matching "x86" against "x86_64"
			if alias == "x86" && strings.HasPrefix(name[end:], "_64") {
				start = pos + 1
				continue
			}
			return true
		}
		start = pos + 1
	}
}

func isAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}
