package ui

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Printer handles structured, color-aware CLI output.
type Printer struct {
	Out     io.Writer
	Err     io.Writer
	NoColor bool
	mu      sync.Mutex
}

// New creates a Printer respecting NO_COLOR and terminal detection.
func New() *Printer {
	noColor := os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb"
	return &Printer{
		Out:     os.Stdout,
		Err:     os.Stderr,
		NoColor: noColor,
	}
}

func (p *Printer) color(code, s string) string {
	if p.NoColor {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func (p *Printer) Bold(s string) string   { return p.color("1", s) }
func (p *Printer) Dim(s string) string    { return p.color("2", s) }
func (p *Printer) Green(s string) string  { return p.color("32", s) }
func (p *Printer) Yellow(s string) string { return p.color("33", s) }
func (p *Printer) Cyan(s string) string   { return p.color("36", s) }
func (p *Printer) Red(s string) string    { return p.color("31", s) }

// RGB returns a true-color ANSI foreground sequence.
func (p *Printer) RGB(r, g, b int, s string) string {
	if p.NoColor {
		return s
	}
	return fmt.Sprintf("\033[38;2;%d;%d;%dm%s\033[0m", r, g, b, s)
}

// NeonGradient renders s with a neon cycling gradient across each character.
// palette cycles: red → yellow → green → cyan → blue → magenta → back.
func (p *Printer) NeonGradient(s string) string {
	if p.NoColor || len(s) == 0 {
		return s
	}
	neonPalette := [][3]int{
		{255, 0, 80},   // neon red
		{255, 100, 0},  // neon orange
		{255, 230, 0},  // neon yellow
		{0, 255, 80},   // neon green
		{0, 230, 255},  // neon cyan
		{0, 100, 255},  // neon blue
		{180, 0, 255},  // neon purple
	}
	runes := []rune(s)
	var b strings.Builder
	for i, ch := range runes {
		idx := i % len(neonPalette)
		c := neonPalette[idx]
		fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm%s\033[0m", c[0], c[1], c[2], string(ch))
	}
	return b.String()
}

// Success prints a green checkmark line.
func (p *Printer) Success(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintf(p.Out, "%s %s\n", p.Green("✓"), fmt.Sprintf(format, args...))
}

// Info prints a cyan info bullet.
func (p *Printer) Info(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintf(p.Out, "%s %s\n", p.Cyan("→"), fmt.Sprintf(format, args...))
}

// Warn prints a yellow warning line.
func (p *Printer) Warn(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintf(p.Err, "%s %s\n", p.Yellow("!"), fmt.Sprintf(format, args...))
}

// Error prints a red error line with optional actionable hint.
func (p *Printer) Error(msg string, hint string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintf(p.Err, "%s %s\n", p.Red("✗"), p.Bold(msg))
	if hint != "" {
		fmt.Fprintf(p.Err, "  %s %s\n", p.Dim("hint:"), hint)
	}
}

// Table prints aligned columns without external dependencies.
func (p *Printer) Table(headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, r := range rows {
		for i := 0; i < len(headers) && i < len(r); i++ {
			if len(r[i]) > widths[i] {
				widths[i] = len(r[i])
			}
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for i, h := range headers {
		fmt.Fprintf(p.Out, "%-*s", widths[i]+2, p.Bold(h))
	}
	fmt.Fprintln(p.Out)

	for i := range headers {
		fmt.Fprintf(p.Out, "%-*s", widths[i]+2, p.Dim(strings.Repeat("─", widths[i])))
	}
	fmt.Fprintln(p.Out)

	for _, r := range rows {
		for i := range headers {
			val := ""
			if i < len(r) {
				val = r[i]
			}
			fmt.Fprintf(p.Out, "%-*s", widths[i]+2, val)
		}
		fmt.Fprintln(p.Out)
	}
}

// DownloadSession tracks bytes, speed, and duration across multiple downloads.
type DownloadSession struct {
	TotalBytes int64
	StartTime  time.Time
}

// NewDownloadSession starts a session timer.
func NewDownloadSession() *DownloadSession {
	return &DownloadSession{StartTime: time.Now()}
}

// Add records downloaded bytes.
func (s *DownloadSession) Add(n int64) {
	atomic.AddInt64(&s.TotalBytes, n)
}

// Summary returns a human-readable session report.
func (s *DownloadSession) Summary() string {
	elapsed := time.Since(s.StartTime).Seconds()
	total := atomic.LoadInt64(&s.TotalBytes)
	mb := float64(total) / (1024 * 1024)
	var speed float64
	if elapsed > 0 {
		speed = mb / elapsed
	}
	return fmt.Sprintf("%.2f MB downloaded • avg speed %.2f MB/s • elapsed %.1fs", mb, speed, elapsed)
}

// neonRedGradient generates colors for a neon red gradient across `n` positions.
// Goes from deep dark red → vivid red → hot pink/neon red.
func neonRedGradient(pos, total int) [3]int {
	if total <= 1 {
		return [3]int{255, 0, 60}
	}
	t := float64(pos) / float64(total-1)
	// dark crimson (120,0,20) → vivid red (255,0,0) → neon hot-pink (255,20,120)
	var r, g, b float64
	if t < 0.5 {
		s := t * 2
		r = 120 + s*(255-120)
		g = 0
		b = 20 + s*(0-20)
	} else {
		s := (t - 0.5) * 2
		r = 255
		g = s * 20
		b = s * 120
	}
	return [3]int{int(r), int(g), int(b)}
}

// ProgressBar renders and updates a neon gradient progress bar in-place.
type ProgressBar struct {
	Label     string
	Total     int64
	Width     int
	printer   *Printer
	current   int64
	startTime time.Time
	mu        sync.Mutex
	done      bool
	session   *DownloadSession
}

// NewProgressBar creates a ProgressBar. total=0 means indeterminate (spinner).
func NewProgressBar(label string, total int64, printer *Printer, session *DownloadSession) *ProgressBar {
	w := 36
	return &ProgressBar{
		Label:     label,
		Total:     total,
		Width:     w,
		printer:   printer,
		startTime: time.Now(),
		session:   session,
	}
}

// Set updates the current byte count and redraws.
func (pb *ProgressBar) Set(current int64) {
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if pb.done {
		return
	}
	pb.current = current
	pb.render()
}

// Finish marks the bar complete and prints a final summary line.
func (pb *ProgressBar) Finish(downloaded int64) {
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if pb.done {
		return
	}
	pb.done = true
	pb.current = downloaded
	elapsed := time.Since(pb.startTime).Seconds()
	mb := float64(downloaded) / (1024 * 1024)
	speed := 0.0
	if elapsed > 0 {
		speed = mb / elapsed
	}
	if pb.session != nil {
		pb.session.Add(downloaded)
	}

	// Final line: clear current, print completed bar + stats
	fmt.Fprintf(pb.printer.Out, "\r\033[2K")
	bar := pb.neonBar(pb.Width, 1.0)
	var label string
	if pb.printer.NoColor {
		label = fmt.Sprintf("[DONE] %s", pb.Label)
	} else {
		label = fmt.Sprintf("%s %s", pb.printer.NeonGradient("▓ DONE"), pb.Label)
	}
	fmt.Fprintf(pb.printer.Out, "%s %s  %s %.2f MB %s %.2f MB/s\n",
		label, bar,
		pb.printer.Cyan("⬇"),
		mb,
		pb.printer.Cyan("⚡"),
		speed,
	)
}

func (pb *ProgressBar) render() {
	elapsed := time.Since(pb.startTime).Seconds()
	mb := float64(pb.current) / (1024 * 1024)
	speed := 0.0
	if elapsed > 0 {
		speed = mb / elapsed
	}

	var pct float64
	if pb.Total > 0 {
		pct = math.Min(1.0, float64(pb.current)/float64(pb.Total))
	} else {
		// Indeterminate spinner: animate phase with time
		pct = math.Mod(elapsed*0.4, 1.0)
	}

	bar := pb.neonBar(pb.Width, pct)
	pctStr := fmt.Sprintf("%3.0f%%", pct*100)
	if pb.Total == 0 {
		pctStr = "..."
	}

	fmt.Fprintf(pb.printer.Out, "\r\033[2K  %s %s %s  %.2f MB  %.2f MB/s ",
		pb.printer.Dim(pb.Label),
		bar,
		pb.printer.Bold(pctStr),
		mb,
		speed,
	)
}

func (pb *ProgressBar) neonBar(width int, pct float64) string {
	if pb.printer.NoColor {
		filled := int(pct * float64(width))
		return "[" + strings.Repeat("=", filled) + strings.Repeat("-", width-filled) + "]"
	}
	filled := int(pct * float64(width))
	var b strings.Builder
	b.WriteString("\033[2m[\033[0m")
	for i := 0; i < width; i++ {
		c := neonRedGradient(i, width)
		if i < filled {
			fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm█\033[0m", c[0], c[1], c[2])
		} else if i == filled && filled < width {
			// leading edge glow — slightly brighter
			fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm▌\033[0m", c[0], c[1], c[2])
		} else {
			fmt.Fprintf(&b, "\033[2m░\033[0m")
		}
	}
	b.WriteString("\033[2m]\033[0m")
	return b.String()
}
