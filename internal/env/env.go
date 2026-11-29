package env

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"nrm/internal/config"
	"nrm/internal/registry"
)

// ComputedEnv holds the resolved environment variables and PATH entries for a project.
type ComputedEnv struct {
	PathDirs []string
	Vars     map[string]string
	FullPATH string
}

// Compute builds the isolated environment for a project without slow shims.
func Compute(paths config.Paths, reg *registry.Registry, cfg *config.ProjectConfig, baseEnv []string) ComputedEnv {
	var pathDirs []string
	vars := map[string]string{}

	toolNames := make([]string, 0, len(cfg.Tools))
	for name := range cfg.Tools {
		toolNames = append(toolNames, name)
	}
	sort.Strings(toolNames)

	for _, name := range toolNames {
		ver := cfg.Tools[name]
		art, err := reg.Resolve(name, ver)
		binRel := "bin"
		if err == nil && art.BinDir != "" {
			binRel = art.BinDir
		}
		toolRoot := paths.ToolchainDir(name, ver)
		binDir := toolRoot
		if binRel != "." {
			candidate := filepath.Join(toolRoot, binRel)
			if _, err := os.Stat(candidate); err == nil {
				binDir = candidate
			}
		}
		if _, err := os.Stat(binDir); err == nil {
			pathDirs = append(pathDirs, binDir)
		}
		// Set language-specific root vars cleanly when applicable
		if name == "go" {
			vars["GOROOT"] = toolRoot
		}
		if name == "rust" {
			cargoBin := filepath.Join(toolRoot, "cargo", "bin")
			if _, err := os.Stat(cargoBin); err == nil {
				pathDirs = append(pathDirs, cargoBin)
			}
		}
	}

	baseMap := make(map[string]string, len(baseEnv))
	for _, kv := range baseEnv {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			baseMap[kv[:idx]] = kv[idx+1:]
		}
	}

	for k, v := range cfg.Env {
		vars[k] = os.Expand(v, func(name string) string {
			return baseMap[name]
		})
	}

	// Filter out any previously injected nrm toolchain paths so project switching is clean
	existingPATH := baseMap["PATH"]
	cleanToolchains := filepath.Clean(paths.Toolchains)
	var cleaned []string
	for _, p := range filepath.SplitList(existingPATH) {
		if p == "" {
			continue
		}
		cleanP := filepath.Clean(p)
		if cleanP == cleanToolchains || strings.HasPrefix(cleanP, cleanToolchains+string(os.PathSeparator)) {
			continue
		}
		cleaned = append(cleaned, p)
	}

	fullParts := append([]string{}, pathDirs...)
	fullParts = append(fullParts, cleaned...)
	fullPATH := strings.Join(fullParts, string(os.PathListSeparator))

	return ComputedEnv{
		PathDirs: pathDirs,
		Vars:     vars,
		FullPATH: fullPATH,
	}
}

// MergeEnv returns a process environ slice with ComputedEnv applied.
func MergeEnv(base []string, c ComputedEnv) []string {
	out := make([]string, 0, len(base)+len(c.Vars)+1)
	seen := map[string]bool{"PATH": true}
	for k := range c.Vars {
		seen[k] = true
	}

	for _, kv := range base {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		key := kv[:idx]
		if seen[key] {
			continue
		}
		out = append(out, kv)
	}

	out = append(out, "PATH="+c.FullPATH)
	for k, v := range c.Vars {
		out = append(out, k+"="+v)
	}
	return out
}

// ShellExports formats environment exports for bash/zsh/fish.
func ShellExports(shell string, c ComputedEnv) string {
	var b strings.Builder
	keys := make([]string, 0, len(c.Vars))
	for k := range c.Vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	switch shell {
	case "fish":
		b.WriteString(fmt.Sprintf("set -gx PATH %s;\n", fishQuote(c.FullPATH)))
		for _, k := range keys {
			if !isValidEnvKey(k) {
				continue
			}
			b.WriteString(fmt.Sprintf("set -gx %s %s;\n", k, fishQuote(c.Vars[k])))
		}
	default: // bash / zsh
		b.WriteString(fmt.Sprintf("export PATH=%s\n", shellQuote(c.FullPATH)))
		for _, k := range keys {
			if !isValidEnvKey(k) {
				continue
			}
			b.WriteString(fmt.Sprintf("export %s=%s\n", k, shellQuote(c.Vars[k])))
		}
	}
	return b.String()
}

// ShellHook returns the lightweight prompt hook script for automatic project activation.
func ShellHook(shell string) (string, error) {
	switch shell {
	case "bash":
		return `_nrm_hook() {
  if [ -f "nrm.toml" ] || [ -n "$NRM_ACTIVE_MANIFEST" ]; then
    eval "$(nrm env --shell bash 2>/dev/null)"
  fi
}
if [[ ";${PROMPT_COMMAND:-};" != *";_nrm_hook;"* ]]; then
  PROMPT_COMMAND="_nrm_hook${PROMPT_COMMAND:+;$PROMPT_COMMAND}"
fi
`, nil
	case "zsh":
		return `_nrm_hook() {
  if [[ -f "nrm.toml" ]] || [[ -n "$NRM_ACTIVE_MANIFEST" ]]; then
    eval "$(nrm env --shell zsh 2>/dev/null)"
  fi
}
autoload -Uz add-zsh-hook
add-zsh-hook chpwd _nrm_hook
_nrm_hook
`, nil
	case "fish":
		return `function _nrm_hook --on-variable PWD
  if test -f nrm.toml; or set -q NRM_ACTIVE_MANIFEST
    nrm env --shell fish 2>/dev/null | source
  end
end
_nrm_hook
`, nil
	default:
		return "", fmt.Errorf("unsupported shell %q (supported: bash, zsh, fish)", shell)
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func fishQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return "'" + s + "'"
}

func isValidEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if i == 0 {
			if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_') {
				return false
			}
		} else {
			if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
				return false
			}
		}
	}
	return true
}
