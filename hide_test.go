package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func hideModel(t *testing.T) model {
	t.Helper()
	cfg := &Config{Servers: []ProcConfig{{Name: "api", Cmd: "true"}, {Name: "web", Cmd: "true"}}}
	m := newModel(cfg, newManager(cfg), nil)
	m.width, m.height = 140, 30
	return m
}

func press(m model, k string) model {
	n, _ := m.Update(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
	return n.(model)
}

func TestHideOutputPane(t *testing.T) {
	m := hideModel(t)
	if !m.splitView() {
		t.Fatal("expected split view at width 140")
	}
	m = press(m, "o")
	if !m.hideLog || m.splitView() {
		t.Fatalf("o should hide the pane: hideLog=%v split=%v", m.hideLog, m.splitView())
	}
	v := m.viewProcs()
	for _, line := range strings.Split(v, "\n") {
		if w := ansi.StringWidth(line); w > m.width {
			t.Fatalf("line wider than terminal (%d > %d): %q", w, m.width, line)
		}
	}
	if n := len(strings.Split(v, "\n")); n != m.height {
		t.Fatalf("view is %d rows, want %d", n, m.height)
	}
	if !strings.Contains(v, "show output") {
		t.Fatalf("status bar should offer to show the output again:\n%s", v)
	}
	// Right re-opens it.
	n, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = n.(model)
	if m.hideLog || m.pane != paneLog {
		t.Fatalf("right should restore and focus the output: hideLog=%v pane=%v", m.hideLog, m.pane)
	}
	m = press(m, "o")
	if !m.hideLog || m.pane != paneList {
		t.Fatal("o from the log pane should hide it and move focus to the list")
	}
}

func TestHideOutputFromConfig(t *testing.T) {
	cfg := &Config{HideOutput: true, Servers: []ProcConfig{{Name: "api", Cmd: "true"}}}
	if m := newModel(cfg, newManager(cfg), nil); !m.hideLog {
		t.Fatal("hide_output should start with the pane hidden")
	}
}
