//go:build windows

package tui

import (
	"os"
	"strconv"
)

// termSize returns (rows, cols) of the terminal, defaulting to 24x80.
func termSize() (int, int) {
	if s := os.Getenv("LINES"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			cols := 80
			if c := os.Getenv("COLUMNS"); c != "" {
				if cn, err := strconv.Atoi(c); err == nil && cn > 0 {
					cols = cn
				}
			}
			return n, cols
		}
	}
	return 24, 80
}
