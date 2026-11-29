//go:build !windows

package tui

import (
	"os"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

// termSize returns (rows, cols) of the terminal, defaulting to 24x80.
func termSize() (int, int) {
	type winsize struct {
		Row, Col, Xpixel, Ypixel uint16
	}
	ws := &winsize{}
	var tiocgwinsz uintptr = 0x5413 // Linux
	if runtime.GOOS == "darwin" || runtime.GOOS == "freebsd" {
		tiocgwinsz = 0x40087468
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL,
		uintptr(1), tiocgwinsz, uintptr(unsafe.Pointer(ws))); errno == 0 {
		if ws.Row > 0 && ws.Col > 0 {
			return int(ws.Row), int(ws.Col)
		}
	}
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
