package config

import (
	"fmt"
	"strconv"
	"strings"
)

// Document represents a parsed TOML document as nested section maps.
// Top-level keys live under section "" (empty string).
type Document struct {
	Sections map[string]map[string]any
	Order    []string
}

// ParseTOML parses a clean subset of TOML (tables, strings, string arrays, ints, bools, comments).
func ParseTOML(src string) (*Document, error) {
	doc := &Document{
		Sections: map[string]map[string]any{"": {}},
		Order:    []string{""},
	}
	currentSection := ""
	lines := strings.Split(src, "\n")

	for i := 0; i < len(lines); i++ {
		line := stripTOMLComment(lines[i])
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Table header: [section] or [section.sub]
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.TrimSpace(line[1 : len(line)-1])
			if sec == "" {
				return nil, fmt.Errorf("line %d: empty table header", i+1)
			}
			currentSection = sec
			if _, ok := doc.Sections[sec]; !ok {
				doc.Sections[sec] = map[string]any{}
				doc.Order = append(doc.Order, sec)
			}
			continue
		}

		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 {
			return nil, fmt.Errorf("line %d: expected key = value, got %q", i+1, line)
		}
		key := strings.TrimSpace(line[:eqIdx])
		key = strings.Trim(key, `"'`)
		rawVal := strings.TrimSpace(line[eqIdx+1:])

		// Handle multi-line arrays
		for strings.HasPrefix(rawVal, "[") && !strings.HasSuffix(rawVal, "]") && i+1 < len(lines) {
			i++
			next := strings.TrimSpace(stripTOMLComment(lines[i]))
			rawVal += " " + next
		}

		val, err := parseTOMLValue(rawVal)
		if err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", i+1, key, err)
		}
		doc.Sections[currentSection][key] = val
	}

	return doc, nil
}

func stripTOMLComment(s string) string {
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inQuote == '"' {
			escaped = true
			continue
		}
		if c == '"' || c == '\'' {
			if inQuote == 0 {
				inQuote = c
			} else if inQuote == c {
				inQuote = 0
			}
			continue
		}
		if c == '#' && inQuote == 0 {
			return s[:i]
		}
	}
	return s
}

func parseTOMLValue(raw string) (any, error) {
	if raw == "" {
		return nil, fmt.Errorf("empty value")
	}
	if raw == "true" {
		return true, nil
	}
	if raw == "false" {
		return false, nil
	}
	if (strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`)) ||
		(strings.HasPrefix(raw, `'`) && strings.HasSuffix(raw, `'`)) {
		if len(raw) < 2 {
			return nil, fmt.Errorf("unterminated string %q", raw)
		}
		if raw[0] == '"' {
			unq, err := strconv.Unquote(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid string literal %q: %w", raw, err)
			}
			return unq, nil
		}
		inner := raw[1 : len(raw)-1]
		if strings.Contains(inner, `'`) {
			return nil, fmt.Errorf("invalid literal string %q", raw)
		}
		return inner, nil
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		inner := strings.TrimSpace(raw[1 : len(raw)-1])
		if inner == "" {
			return []string{}, nil
		}
		items := splitArrayItems(inner)
		res := make([]string, 0, len(items))
		for _, item := range items {
			v, err := parseTOMLValue(strings.TrimSpace(item))
			if err != nil {
				return nil, err
			}
			res = append(res, fmt.Sprint(v))
		}
		return res, nil
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return n, nil
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return f, nil
	}
	return nil, fmt.Errorf("unsupported value %q (expected string, number, bool or array)", raw)
}

func splitArrayItems(s string) []string {
	var items []string
	var cur strings.Builder
	inQuote := byte(0)
	escaped := false

	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' && inQuote == '"' {
			cur.WriteByte(c)
			escaped = true
			continue
		}
		if c == '"' || c == '\'' {
			if inQuote == 0 {
				inQuote = c
			} else if inQuote == c {
				inQuote = 0
			}
			cur.WriteByte(c)
			continue
		}
		if c == ',' && inQuote == 0 {
			if tok := strings.TrimSpace(cur.String()); tok != "" {
				items = append(items, tok)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if tok := strings.TrimSpace(cur.String()); tok != "" {
		items = append(items, tok)
	}
	return items
}

// QuoteTOML formats a string safely for TOML output.
func QuoteTOML(s string) string {
	return strconv.Quote(s)
}
