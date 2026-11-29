package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"nrm/internal/github"
	"nrm/internal/sysinfo"
)

// Tab identifies the active TUI view.
type Tab int

const (
	TabGitHub Tab = iota
	TabRuntimes
	TabTasks
)

// RuntimeItem represents an installed runtime shown in the Runtimes tab.
type RuntimeItem struct {
	Tool    string
	Version string
	Status  string
}

// TaskItem represents a project task shown in the Tasks tab.
type TaskItem struct {
	Name string
	Desc string
	Cmd  string
}

// ActionType represents an action triggered by the user in the TUI.
type ActionType int

const (
	ActionNone ActionType = iota
	ActionQuit
	ActionSearchGitHub
	ActionInstallGitHub
	ActionUseRuntime
	ActionUninstallRuntime
	ActionRunTask
)

// Action is returned by HandleKey when an external operation is requested.
type Action struct {
	Type  ActionType
	Value string // e.g. "ziglang/zig", "go@1.27.3", "build", or search query
}

// Model holds the pure state of the NRM interactive TUI.
type Model struct {
	ActiveTab       Tab
	Repos           []github.Repo
	Runtimes        []RuntimeItem
	Tasks           []TaskItem
	Cursor          int
	SearchMode      bool   // true = typing in search bar
	Query           string // search/filter query (GitHub tab)
	ListFilter      string // live filter for Runtimes/Tasks tabs
	StatusLine      string
	Sys             sysinfo.Info
	Topic           string
	FilteredRepo    []github.Repo
	FilteredRuntime []RuntimeItem
	FilteredTask    []TaskItem
}

// NewModel initializes a TUI Model with system info and initial data.
func NewModel(sys sysinfo.Info, repos []github.Repo, runtimes []RuntimeItem, tasks []TaskItem) *Model {
	m := &Model{
		ActiveTab: TabGitHub,
		Repos:     repos,
		Runtimes:  runtimes,
		Tasks:     tasks,
		Sys:       sys,
		Topic:     "programming-language",
		StatusLine: fmt.Sprintf("System: %s/%s (%s) — Tab/→: cambiar tab | /: buscar | ↑↓ scroll | Enter: seleccionar | q: salir",
			sys.OS, sys.Arch, sys.Libc),
	}
	m.applyFilter()
	return m
}

// SetRepos updates the GitHub repository list and refreshes the filter.
func (m *Model) SetRepos(repos []github.Repo) {
	m.Repos = repos
	m.Cursor = 0
	m.applyFilter()
	m.StatusLine = fmt.Sprintf("Cargados %d repositorios de GitHub", len(m.FilteredRepo))
}

func (m *Model) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(m.Query))
	// GitHub repos
	if q == "" {
		m.FilteredRepo = m.Repos
	} else {
		var out []github.Repo
		for _, r := range m.Repos {
			if strings.Contains(strings.ToLower(r.FullName), q) ||
				strings.Contains(strings.ToLower(r.Description), q) ||
				strings.Contains(strings.ToLower(r.Language), q) {
				out = append(out, r)
			}
		}
		m.FilteredRepo = out
	}

	// Runtimes & Tasks — filtered by ListFilter (applies to all tabs)
	lf := strings.ToLower(strings.TrimSpace(m.ListFilter))
	if lf == "" {
		m.FilteredRuntime = m.Runtimes
		m.FilteredTask = m.Tasks
	} else {
		var rr []RuntimeItem
		for _, r := range m.Runtimes {
			if strings.Contains(strings.ToLower(r.Tool), lf) ||
				strings.Contains(strings.ToLower(r.Version), lf) ||
				strings.Contains(strings.ToLower(r.Status), lf) {
				rr = append(rr, r)
			}
		}
		m.FilteredRuntime = rr
		var tt []TaskItem
		for _, t := range m.Tasks {
			if strings.Contains(strings.ToLower(t.Name), lf) ||
				strings.Contains(strings.ToLower(t.Desc), lf) ||
				strings.Contains(strings.ToLower(t.Cmd), lf) {
				tt = append(tt, t)
			}
		}
		m.FilteredTask = tt
	}

	if m.Cursor >= m.currentLen() {
		m.Cursor = 0
	}
}

func (m *Model) currentLen() int {
	switch m.ActiveTab {
	case TabGitHub:
		return len(m.FilteredRepo)
	case TabRuntimes:
		return len(m.FilteredRuntime)
	case TabTasks:
		return len(m.FilteredTask)
	default:
		return 0
	}
}

// HandleKey processes a single key token ("up", "down", "tab", "enter", "esc", "backspace", or rune).
func (m *Model) HandleKey(key string) Action {
	if m.SearchMode {
		switch key {
		case "esc":
			m.SearchMode = false
			// Clear filters
			m.Query = ""
			m.ListFilter = ""
			m.applyFilter()
			m.StatusLine = "Búsqueda limpiada"
		case "enter":
			m.SearchMode = false
			if m.ActiveTab == TabGitHub {
				return Action{Type: ActionSearchGitHub, Value: m.Query}
			}
			// other tabs: filter already applied live
		case "backspace":
			switch m.ActiveTab {
			case TabGitHub:
				if len(m.Query) > 0 {
					m.Query = m.Query[:len(m.Query)-1]
					m.applyFilter()
				}
			default:
				if len(m.ListFilter) > 0 {
					m.ListFilter = m.ListFilter[:len(m.ListFilter)-1]
					m.applyFilter()
				}
			}
		default:
			if len(key) == 1 && key[0] >= 32 && key[0] <= 126 {
				switch m.ActiveTab {
				case TabGitHub:
					m.Query += key
				default:
					m.ListFilter += key
				}
				m.applyFilter()
			}
		}
		return Action{Type: ActionNone}
	}

	switch key {
	case "q", "ctrl+c":
		return Action{Type: ActionQuit}
	case "esc":
		// If there's an active filter, clear it; otherwise quit
		if m.Query != "" || m.ListFilter != "" {
			m.Query = ""
			m.ListFilter = ""
			m.applyFilter()
			m.StatusLine = "Filtro limpiado"
		} else {
			return Action{Type: ActionQuit}
		}
	case "tab", "right":
		m.ActiveTab = (m.ActiveTab + 1) % 3
		m.Cursor = 0
	case "left":
		m.ActiveTab = (m.ActiveTab + 2) % 3
		m.Cursor = 0
	case "up", "k":
		if m.Cursor > 0 {
			m.Cursor--
		}
	case "down", "j":
		if m.Cursor+1 < m.currentLen() {
			m.Cursor++
		}
	case "/", "s":
		m.SearchMode = true
		switch m.ActiveTab {
		case TabGitHub:
			m.StatusLine = "Escribe cualquier lenguaje/repo (ej: python, deno, kotlin, zig) y pulsa Enter..."
		default:
			m.StatusLine = "Filtrar lista (live) | Esc: limpiar..."
		}
	case "d":
		if m.ActiveTab == TabRuntimes && m.Cursor < len(m.FilteredRuntime) {
			r := m.FilteredRuntime[m.Cursor]
			return Action{Type: ActionUninstallRuntime, Value: r.Tool + "@" + r.Version}
		}
	case "enter":
		switch m.ActiveTab {
		case TabGitHub:
			if m.Cursor < len(m.FilteredRepo) {
				return Action{Type: ActionInstallGitHub, Value: m.FilteredRepo[m.Cursor].FullName}
			}
		case TabRuntimes:
			if m.Cursor < len(m.FilteredRuntime) {
				r := m.FilteredRuntime[m.Cursor]
				return Action{Type: ActionUseRuntime, Value: r.Tool + "@" + r.Version}
			}
		case TabTasks:
			if m.Cursor < len(m.FilteredTask) {
				return Action{Type: ActionRunTask, Value: m.FilteredTask[m.Cursor].Name}
			}
		}
	}
	return Action{Type: ActionNone}
}

// scrollWindow calculates start index so cursor is always visible.
// Returns (start, visibleCount).
func scrollWindow(cursor, total, available int) (int, int) {
	if total <= 0 || available <= 0 {
		return 0, 0
	}
	if available >= total {
		return 0, total
	}
	// Keep cursor in center when possible
	start := cursor - available/2
	if start < 0 {
		start = 0
	}
	if start+available > total {
		start = total - available
	}
	return start, available
}

// Render builds the full terminal frame string.
func (m *Model) Render() string {
	rows, cols := termSize()
	_ = cols

	var b strings.Builder
	b.WriteString("\033[H\033[2J")

	// Layout: header=4, search bar=2, footer=3 → list gets the rest
	const headerLines = 4
	const searchBarLines = 2 // always shown at bottom
	const footerLines = 3
	listArea := rows - headerLines - searchBarLines - footerLines
	if listArea < 4 {
		listArea = 4
	}

	b.WriteString("\033[1;36mNova Runtime Manager (NRM) — Interactive Console\033[0m\n")

	tabs := []struct {
		id   Tab
		name string
	}{
		{TabGitHub, "1. GitHub"},
		{TabRuntimes, "2. Runtimes"},
		{TabTasks, "3. Tasks"},
	}
	for _, t := range tabs {
		if t.id == m.ActiveTab {
			b.WriteString(fmt.Sprintf(" \033[1;44;37m %s \033[0m ", t.name))
		} else {
			b.WriteString(fmt.Sprintf(" \033[2m %s \033[0m ", t.name))
		}
	}
	b.WriteString("\n")

	// ── Search bar (always visible right under tabs) ──────────────────────
	activeFilter := m.Query
	if m.ActiveTab != TabGitHub {
		activeFilter = m.ListFilter
	}
	if m.SearchMode {
		b.WriteString(fmt.Sprintf(" \033[1;33m🔍 Buscar:\033[0m \033[1;40;37m %s_ \033[0m  \033[2m(Enter: buscar en GitHub | Esc: limpiar)\033[0m\n\n",
			activeFilter))
	} else if activeFilter != "" {
		b.WriteString(fmt.Sprintf(" \033[33m🔍 Filtro:\033[0m \033[1m%s\033[0m  \033[2m(/ o s: editar | Esc: limpiar)\033[0m\n\n",
			activeFilter))
	} else {
		b.WriteString(" \033[2m🔍 Pulsa \033[1;33m/\033[0m\033[2m o \033[1;33ms\033[0m\033[2m para buscar cualquier lenguaje (python, deno, kotlin, zig, etc.)\033[0m\n\n")
	}

	switch m.ActiveTab {
	case TabGitHub:
		list := m.FilteredRepo
		if len(list) == 0 {
			b.WriteString("  \033[2m(Sin resultados. Usa / para buscar en GitHub.)\033[0m\n")
		} else {
			start, visible := scrollWindow(m.Cursor, len(list), listArea)
			end := start + visible
			if end > len(list) {
				end = len(list)
			}
			if len(list) > listArea {
				b.WriteString(fmt.Sprintf("\033[2m  [%d/%d]\033[0m\n", m.Cursor+1, len(list)))
			}
			for i := start; i < end; i++ {
				r := list[i]
				prefix := "  "
				if i == m.Cursor {
					prefix = "\033[1;32m▶ \033[0m"
				}
				desc := r.Description
				if len(desc) > 48 {
					desc = desc[:45] + "..."
				}
				b.WriteString(fmt.Sprintf("%s\033[1m%-32s\033[0m ★%-6d %-14s \033[2m%s\033[0m\n",
					prefix, r.FullName, r.Stars, r.Language, desc))
			}
		}
		if m.Cursor < len(m.FilteredRepo) {
			sel := m.FilteredRepo[m.Cursor]
			b.WriteString(fmt.Sprintf("\n\033[2mSeleccionado: %s | Enter: instalar (%s/%s)\033[0m\n",
				sel.FullName, m.Sys.OS, m.Sys.Arch))
		}

	case TabRuntimes:
		list := m.FilteredRuntime
		if len(list) == 0 {
			if len(m.Runtimes) == 0 {
				b.WriteString("  \033[2m(Sin runtimes instalados. Usa 'nrm use'.)\033[0m\n")
			} else {
				b.WriteString(fmt.Sprintf("  \033[2m(Sin resultados para %q)\033[0m\n", m.ListFilter))
			}
		} else {
			start, visible := scrollWindow(m.Cursor, len(list), listArea)
			end := start + visible
			if end > len(list) {
				end = len(list)
			}
			if len(list) > listArea {
				b.WriteString(fmt.Sprintf("\033[2m  [%d/%d]\033[0m\n", m.Cursor+1, len(list)))
			}
			for i := start; i < end; i++ {
				r := list[i]
				prefix := "  "
				if i == m.Cursor {
					prefix = "\033[1;32m▶ \033[0m"
				}
				b.WriteString(fmt.Sprintf("%s\033[1m%-14s\033[0m %-12s \033[2m%s\033[0m\n",
					prefix, r.Tool, r.Version, r.Status))
			}
		}
		b.WriteString("\n\033[2mEnter: activar | d: desinstalar\033[0m\n")

	case TabTasks:
		list := m.FilteredTask
		if len(list) == 0 {
			if len(m.Tasks) == 0 {
				b.WriteString("  \033[2m(Sin tasks en nrm.toml.)\033[0m\n")
			} else {
				b.WriteString(fmt.Sprintf("  \033[2m(Sin resultados para %q)\033[0m\n", m.ListFilter))
			}
		} else {
			start, visible := scrollWindow(m.Cursor, len(list), listArea)
			end := start + visible
			if end > len(list) {
				end = len(list)
			}
			if len(list) > listArea {
				b.WriteString(fmt.Sprintf("\033[2m  [%d/%d]\033[0m\n", m.Cursor+1, len(list)))
			}
			for i := start; i < end; i++ {
				t := list[i]
				prefix := "  "
				if i == m.Cursor {
					prefix = "\033[1;32m▶ \033[0m"
				}
				b.WriteString(fmt.Sprintf("%s\033[1m%-16s\033[0m %-30s \033[2m%s\033[0m\n",
					prefix, t.Name, t.Desc, t.Cmd))
			}
		}
		b.WriteString("\n\033[2mEnter: ejecutar task\033[0m\n")
	}

	b.WriteString("\n\033[2m/ o s: buscar  ↑↓: navegar  Tab: cambiar tab  Enter: instalar/usar  q: salir\033[0m\n")
	b.WriteString(fmt.Sprintf("\033[36m%s\033[0m\n", m.StatusLine))
	return b.String()
}

// RunInteractive starts the raw-mode terminal loop and invokes handler on user actions.
func RunInteractive(ctx context.Context, m *Model, handler func(Action) error) error {
	// Save & configure terminal raw mode via stty
	stateCmd := exec.Command("stty", "-g")
	stateCmd.Stdin = os.Stdin
	origState, err := stateCmd.Output()
	if err != nil {
		return fmt.Errorf("interactive TUI requires a TTY terminal: %w", err)
	}

	rawCmd := exec.Command("stty", "-icanon", "-echo", "min", "1")
	rawCmd.Stdin = os.Stdin
	if err := rawCmd.Run(); err != nil {
		return err
	}

	restore := func() {
		fmt.Print("\033[?1049l\033[?25h")
		rst := exec.Command("stty", strings.TrimSpace(string(origState)))
		rst.Stdin = os.Stdin
		_ = rst.Run()
	}
	defer restore()

	fmt.Print("\033[?1049h\033[?25l")
	buf := make([]byte, 8)

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fmt.Print(m.Render())

		n, err := os.Stdin.Read(buf)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		key := decodeKey(buf[:n])
		act := m.HandleKey(key)
		switch act.Type {
		case ActionQuit:
			return nil
		case ActionNone:
			continue
		default:
			// Temporarily leave alt screen for command output when installing/running
			if act.Type == ActionInstallGitHub || act.Type == ActionRunTask {
				restore()
				err := handler(act)
				fmt.Print("\nPress Enter to return to NRM TUI...")
				_, _ = os.Stdin.Read(make([]byte, 1))
				_ = exec.Command("stty", "-icanon", "-echo", "min", "1").Run()
				fmt.Print("\033[?1049h\033[?25l")
				if err != nil {
					m.StatusLine = "Error: " + err.Error()
				} else {
					m.StatusLine = "Completed: " + act.Value
				}
			} else {
				if err := handler(act); err != nil {
					m.StatusLine = "Error: " + err.Error()
				}
			}
		}
	}
}

func decodeKey(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if len(b) == 1 {
		switch b[0] {
		case 3:
			return "ctrl+c"
		case 9:
			return "tab"
		case 10, 13:
			return "enter"
		case 27:
			return "esc"
		case 127, 8:
			return "backspace"
		default:
			return string(b)
		}
	}
	if len(b) >= 3 && b[0] == 27 && b[1] == '[' {
		switch b[2] {
		case 'A':
			return "up"
		case 'B':
			return "down"
		case 'C':
			return "right"
		case 'D':
			return "left"
		}
	}
	return ""
}
