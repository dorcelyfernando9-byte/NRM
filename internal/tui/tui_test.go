package tui

import (
	"strings"
	"testing"

	"nrm/internal/github"
	"nrm/internal/sysinfo"
)

func TestTUIModelNavigationFilterAndActions(t *testing.T) {
	repos := []github.Repo{
		{FullName: "ziglang/zig", Stars: 35000, Language: "Zig", Description: "Zig programming language"},
		{FullName: "odin-lang/Odin", Stars: 8000, Language: "Odin", Description: "Data-oriented language"},
	}
	runtimes := []RuntimeItem{
		{Tool: "go", Version: "1.27.3", Status: "active (local)"},
	}
	tasks := []TaskItem{
		{Name: "test", Desc: "Run tests", Cmd: "go test ./..."},
	}

	m := NewModel(sysinfo.Info{OS: "linux", Arch: "amd64", Libc: "glibc"}, repos, runtimes, tasks)

	// GitHub tab: filter via '/'
	m.HandleKey("/")
	for _, ch := range "odin" {
		m.HandleKey(string(ch))
	}
	// Enter on GitHub tab → ActionSearchGitHub
	act := m.HandleKey("enter")
	if act.Type != ActionSearchGitHub || act.Value != "odin" {
		t.Fatalf("expected ActionSearchGitHub(odin), got %+v", act)
	}
	if len(m.FilteredRepo) != 1 || m.FilteredRepo[0].FullName != "odin-lang/Odin" {
		t.Fatalf("filter failed: %+v", m.FilteredRepo)
	}

	// Select filtered repo (search mode off now)
	act = m.HandleKey("enter")
	if act.Type != ActionInstallGitHub || act.Value != "odin-lang/Odin" {
		t.Fatalf("expected ActionInstallGitHub, got %+v", act)
	}

	// Clear filter with Esc, switch to Runtimes tab
	m.HandleKey("esc") // clears query
	m.HandleKey("tab")
	if m.ActiveTab != TabRuntimes {
		t.Fatalf("expected TabRuntimes, got %d", m.ActiveTab)
	}
	frame := m.Render()
	if !strings.Contains(frame, "1.27.3") {
		t.Fatalf("expected runtime in rendered frame")
	}

	// Live filter on Runtimes tab
	m.HandleKey("/")
	for _, ch := range "go" {
		m.HandleKey(string(ch))
	}
	if len(m.FilteredRuntime) != 1 || m.FilteredRuntime[0].Tool != "go" {
		t.Fatalf("runtime filter failed: %+v", m.FilteredRuntime)
	}
	// Esc clears filter
	m.HandleKey("esc")
	if m.ListFilter != "" {
		t.Fatalf("expected filter cleared, got %q", m.ListFilter)
	}

	// Switch to Tasks tab and select task
	m.HandleKey("tab")
	act = m.HandleKey("enter")
	if act.Type != ActionRunTask || act.Value != "test" {
		t.Fatalf("expected ActionRunTask(test), got %+v", act)
	}
}
