package semver

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Version represents a semantic version major.minor.patch.
type Version struct {
	Major int
	Minor int
	Patch int
	Raw   string
}

// Parse parses a version string like "v1.27.3", "1.24", or "22.12.0".
func Parse(s string) (Version, error) {
	raw := strings.TrimSpace(s)
	clean := strings.TrimPrefix(raw, "v")
	if idx := strings.IndexAny(clean, "-+"); idx >= 0 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return Version{}, fmt.Errorf("invalid semver %q", s)
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return Version{}, fmt.Errorf("invalid major in %q: %w", s, err)
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil {
		return Version{}, fmt.Errorf("invalid minor in %q: %w", s, err)
	}
	pat := 0
	if len(parts) == 3 {
		pat, err = strconv.Atoi(parts[2])
		if err != nil {
			return Version{}, fmt.Errorf("invalid patch in %q: %w", s, err)
		}
	}
	return Version{Major: maj, Minor: min, Patch: pat, Raw: strings.TrimPrefix(raw, "v")}, nil
}

// Compare returns -1 if v < o, 0 if v == o, +1 if v > o.
func (v Version) Compare(o Version) int {
	if v.Major != o.Major {
		if v.Major < o.Major {
			return -1
		}
		return 1
	}
	if v.Minor != o.Minor {
		if v.Minor < o.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != o.Patch {
		if v.Patch < o.Patch {
			return -1
		}
		return 1
	}
	return 0
}

// IsConstraint returns true if s uses a dynamic constraint (latest, lts, ^, ~, or 2-part prefix).
func IsConstraint(s string) bool {
	s = strings.TrimSpace(s)
	if s == "latest" || s == "lts" || strings.HasPrefix(s, "^") || strings.HasPrefix(s, "~") {
		return true
	}
	clean := strings.TrimPrefix(s, "v")
	return strings.Count(clean, ".") == 1
}

// ResolveBest selects the highest version from available that satisfies constraint.
func ResolveBest(constraint string, available []string) (string, error) {
	c := strings.TrimSpace(constraint)
	if len(available) == 0 {
		return "", fmt.Errorf("no available versions to resolve %q", constraint)
	}

	var parsed []Version
	for _, a := range available {
		// Skip pre-releases (e.g., 1.24rc1, 1.24.0-alpha)
		if strings.ContainsAny(strings.TrimPrefix(a, "v"), "-") || strings.Contains(a, "rc") || strings.Contains(a, "beta") || strings.Contains(a, "alpha") {
			continue
		}
		if v, err := Parse(a); err == nil {
			parsed = append(parsed, v)
		}
	}
	if len(parsed) == 0 {
		return "", fmt.Errorf("no stable versions found for %q", constraint)
	}

	sort.Slice(parsed, func(i, j int) bool {
		return parsed[i].Compare(parsed[j]) > 0 // descending
	})

	if c == "latest" || c == "lts" {
		return parsed[0].Raw, nil
	}

	switch {
	case strings.HasPrefix(c, "^"):
		base, err := Parse(strings.TrimPrefix(c, "^"))
		if err != nil {
			return "", err
		}
		for _, v := range parsed {
			if v.Major == base.Major && v.Compare(base) >= 0 {
				return v.Raw, nil
			}
		}
	case strings.HasPrefix(c, "~"):
		base, err := Parse(strings.TrimPrefix(c, "~"))
		if err != nil {
			return "", err
		}
		for _, v := range parsed {
			if v.Major == base.Major && v.Minor == base.Minor && v.Compare(base) >= 0 {
				return v.Raw, nil
			}
		}
	default:
		clean := strings.TrimPrefix(c, "v")
		if strings.Count(clean, ".") == 1 {
			base, err := Parse(clean)
			if err != nil {
				return "", err
			}
			for _, v := range parsed {
				if v.Major == base.Major && v.Minor == base.Minor {
					return v.Raw, nil
				}
			}
		}
		for _, v := range parsed {
			if v.Raw == clean {
				return v.Raw, nil
			}
		}
	}

	return "", fmt.Errorf("no version matching %q found", constraint)
}
