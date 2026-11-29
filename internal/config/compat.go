package config

import (
	"os"
	"path/filepath"
	"strings"
)

// DetectLegacyTools reads standard version files in dir (.tool-versions, .nvmrc,
// .node-version, .python-version, rust-toolchain.toml, go.mod) so NRM works
// out-of-the-box with projects coming from asdf, mise, fnm, uv, or rustup.
func DetectLegacyTools(dir string) map[string]string {
	tools := map[string]string{}

	// 1. .tool-versions (asdf / mise)
	if data, err := os.ReadFile(filepath.Join(dir, ".tool-versions")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			if line == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				tool := fields[0]
				if tool == "nodejs" {
					tool = "node"
				}
				tools[tool] = fields[1]
			}
		}
	}

	// 2. .nvmrc / .node-version (fnm / nvm)
	for _, f := range []string{".node-version", ".nvmrc"} {
		if data, err := os.ReadFile(filepath.Join(dir, f)); err == nil {
			v := strings.TrimSpace(string(data))
			v = strings.TrimPrefix(v, "v")
			if v != "" && tools["node"] == "" {
				tools["node"] = v
			}
		}
	}

	// 3. .python-version (pyenv / uv)
	if data, err := os.ReadFile(filepath.Join(dir, ".python-version")); err == nil {
		v := strings.TrimSpace(strings.SplitN(string(data), "\n", 2)[0])
		if v != "" && tools["python"] == "" {
			tools["python"] = v
		}
	}

	// 4. rust-toolchain.toml (rustup)
	if data, err := os.ReadFile(filepath.Join(dir, "rust-toolchain.toml")); err == nil {
		if doc, err := ParseTOML(string(data)); err == nil {
			if tc, ok := doc.Sections["toolchain"]; ok {
				if ch, ok := tc["channel"].(string); ok && ch != "" && tools["rust"] == "" {
					tools["rust"] = ch
				}
			}
		}
	}

	// 5. go.mod (`go 1.24.0` directive)
	if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && tools["go"] == "" {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "go ") {
				v := strings.TrimSpace(strings.TrimPrefix(line, "go "))
				if v != "" {
					tools["go"] = v
				}
				break
			}
		}
	}

	return tools
}
