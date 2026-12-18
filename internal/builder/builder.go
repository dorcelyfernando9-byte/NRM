package builder

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"nrm/internal/ui"
)

// Spec describes how to compile a source-only toolchain inside destDir.
type Spec struct {
	Kind    string // e.g. "lua-make"
	Tool    string
	Version string
	GOOS    string
}

// Build compiles a source archive already extracted into destDir.
// It runs only stdlib tools (make + C compiler) to keep nrm zero-dependency.
func Build(ctx context.Context, destDir string, spec Spec, printer *ui.Printer) error {
	switch spec.Kind {
	case "lua-make":
		return buildLua(ctx, destDir, spec, printer)
	default:
		return fmt.Errorf("unsupported source build kind %q for %s", spec.Kind, spec.Tool)
	}
}

// buildLua compiles official Lua source tarballs directly into destDir/bin,
// destDir/lib, and destDir/include using `make <target>` + `make install INSTALL_TOP=<destDir>`.
func buildLua(ctx context.Context, destDir string, spec Spec, printer *ui.Printer) error {
	makeBin, err := findMake()
	if err != nil {
		return err
	}
	ccBin, err := findCC()
	if err != nil {
		return err
	}

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}

	targets := luaCandidateTargets(spec.GOOS, spec.Version)
	jobs := runtime.NumCPU()
	if jobs < 1 {
		jobs = 1
	}

	var buildLog bytes.Buffer
	builtTarget := ""

	for _, target := range targets {
		if printer != nil {
			printer.Info("Building %s@%s from source (target=%s, cc=%s, -j%d)...",
				spec.Tool, spec.Version, target, filepath.Base(ccBin), jobs)
		}

		// Clean previous attempt artifacts before retrying with a fallback target.
		if builtTarget == "" && buildLog.Len() > 0 {
			_ = runCmd(ctx, absDest, &buildLog, makeBin, "clean")
		}

		buildArgs := []string{
			target,
			"-j" + strconv.Itoa(jobs),
			"CC=" + ccBin,
		}
		if err := runCmd(ctx, absDest, &buildLog, makeBin, buildArgs...); err == nil {
			builtTarget = target
			break
		}
		if printer != nil && target != targets[len(targets)-1] {
			printer.Warn("%s build with target %q failed; trying fallback...", spec.Tool, target)
		}
	}

	if builtTarget == "" {
		logPath := filepath.Join(absDest, ".nrm-build.log")
		_ = os.WriteFile(logPath, buildLog.Bytes(), 0o644)
		return fmt.Errorf("failed to build %s@%s from source (tried %s); see %s",
			spec.Tool, spec.Version, strings.Join(targets, ", "), logPath)
	}

	if printer != nil {
		printer.Info("Installing %s@%s into %s...", spec.Tool, spec.Version, absDest)
	}
	installArgs := []string{"install", "INSTALL_TOP=" + absDest}
	if err := runCmd(ctx, absDest, &buildLog, makeBin, installArgs...); err != nil {
		logPath := filepath.Join(absDest, ".nrm-build.log")
		_ = os.WriteFile(logPath, buildLog.Bytes(), 0o644)
		return fmt.Errorf("failed to install %s@%s into %s; see %s",
			spec.Tool, spec.Version, absDest, logPath)
	}

	binName := "lua"
	if spec.GOOS == "windows" {
		binName = "lua.exe"
	}
	luaBin := filepath.Join(absDest, "bin", binName)
	if _, err := os.Stat(luaBin); err != nil {
		return fmt.Errorf("%s build completed but %s is missing", spec.Tool, luaBin)
	}
	return nil
}

// luaCandidateTargets returns ordered Make targets for Lua based on OS and version.
// On Linux, modern Lua (5.4+) provides `linux-readline` when libreadline is present,
// falling back to `linux` or `posix` if headers are missing.
func luaCandidateTargets(goos, version string) []string {
	switch goos {
	case "linux":
		if isLua54OrNewer(version) {
			return []string{"linux-readline", "linux", "posix"}
		}
		return []string{"linux", "posix"}
	case "darwin":
		return []string{"macosx", "posix"}
	case "freebsd":
		return []string{"freebsd", "posix"}
	case "windows":
		return []string{"mingw", "generic"}
	default:
		return []string{"posix", "generic"}
	}
}

func isLua54OrNewer(version string) bool {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > 5 || (major == 5 && minor >= 4)
}

func findMake() (string, error) {
	for _, name := range []string{"make", "gmake", "mingw32-make"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("building from source requires 'make' on PATH (install build-essential on Debian/Ubuntu, Xcode CLI tools on macOS, or MSYS2 on Windows)")
}

func findCC() (string, error) {
	if envCC := strings.TrimSpace(os.Getenv("CC")); envCC != "" {
		if p, err := exec.LookPath(envCC); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("CC=%q not found on PATH", envCC)
	}
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("building from source requires a C compiler (cc, gcc, or clang) on PATH")
}

func runCmd(ctx context.Context, dir string, logBuf *bytes.Buffer, name string, args ...string) error {
	fmt.Fprintf(logBuf, "\n$ %s %s\n", name, strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout = logBuf
	cmd.Stderr = logBuf
	return cmd.Run()
}
