package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"fto/internal/config"
)

func TestAppModelMenuAndNavigationWithoutTTY(t *testing.T) {
	app := NewAppModel(config.Default(), "")
	if cmd := app.Init(); cmd == nil {
		t.Fatal("expected Init cmd")
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	view := app.View()
	if !strings.Contains(view, "Send") || !strings.Contains(view, "Receive") {
		t.Fatalf("expected menu to contain Send and Receive, got:\n%s", view)
	}
	if strings.Contains(view, "Relay") {
		t.Fatalf("menu should not contain legacy Relay mode, got:\n%s", view)
	}

	_, _ = app.Update(NavigateMsg{Mode: "Send"})
	if _, ok := app.screen.(*sendScreen); !ok {
		t.Fatalf("expected sendScreen, got %T", app.screen)
	}
	if !strings.Contains(app.View(), "Pick a file") {
		t.Fatalf("unexpected send view: %s", app.View())
	}

	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if _, ok := app.screen.(*menuScreen); !ok {
		t.Fatalf("expected return to menuScreen after Ctrl+C, got %T", app.screen)
	}

	_, _ = app.Update(NavigateMsg{Mode: "Receive"})
	if _, ok := app.screen.(*recvScreen); !ok {
		t.Fatalf("expected recvScreen, got %T", app.screen)
	}
	if !strings.Contains(app.View(), "Enter code or offer") {
		t.Fatalf("unexpected receive view: %s", app.View())
	}
}

func TestFormatHelpers(t *testing.T) {
	if got := FormatBytes(512); got != "512 B" {
		t.Fatalf("got %q, want 512 B", got)
	}
	if got := FormatBytes(1024 * 1024); got != "1.0 MiB" {
		t.Fatalf("got %q, want 1.0 MiB", got)
	}
	if got := FormatSpeed(0); got != "0.0 B/s" {
		t.Fatalf("got %q, want 0.0 B/s", got)
	}
	if got := FormatETA(0); got != "--" {
		t.Fatalf("got %q, want --", got)
	}
	wrapped := WrapText(strings.Repeat("a", 25), 20)
	if wrapped != strings.Repeat("a", 20)+"\n"+strings.Repeat("a", 5) {
		t.Fatalf("unexpected WrapText: %q", wrapped)
	}
}
