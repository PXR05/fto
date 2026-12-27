package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"fto/internal/config"
	"fto/internal/daemon"
	"fto/internal/updater"
)

type modeItem struct {
	name string
	desc string
}

func (i modeItem) Title() string       { return i.name }
func (i modeItem) Description() string { return i.desc }
func (i modeItem) FilterValue() string { return i.name }

type updateCheckMsg struct {
	info *updater.Info
}

type updateDoneMsg struct {
	info *updater.Info
	err  error
}

type daemonStatusMsg struct {
	status *daemon.StatusResponse
}

type menuScreen struct {
	list         list.Model
	version      string
	updateInfo   *updater.Info
	daemonStatus *daemon.StatusResponse
	updating     bool
	updateStatus string
	width        int
	height       int
}

func newMenuScreen(w, h int, version string) *menuScreen {
	items := []list.Item{
		modeItem{name: "Send", desc: "Send a file or folder"},
		modeItem{name: "Receive", desc: "Receive via code or ticket"},
		modeItem{name: "Peers", desc: "Nearby & saved peers, inbox"},
	}

	styles := list.NewDefaultItemStyles()
	styles.NormalTitle = lipgloss.NewStyle().Foreground(lipgloss.Color(ColorText)).Padding(0, 0, 0, 2)
	styles.NormalDesc = styles.NormalTitle.Foreground(lipgloss.Color(ColorMuted))
	styles.SelectedTitle = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(lipgloss.Color(ColorAccent)).
		Foreground(lipgloss.Color(ColorAccent)).
		Padding(0, 0, 0, 1).
		Bold(true)
	styles.SelectedDesc = styles.SelectedTitle.Bold(false)

	delegate := list.NewDefaultDelegate()
	delegate.Styles = styles

	if w <= 0 {
		w = 80
	}
	l := list.New(items, delegate, w, len(items)*3+1)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)
	l.SetShowFilter(false)
	l.SetShowHelp(false)

	return &menuScreen{
		list:    l,
		version: version,
		width:   w,
		height:  h,
	}
}

func (m *menuScreen) Init() tea.Cmd {
	ver := m.version
	var cmds []tea.Cmd
	if ver != "" {
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			info, err := updater.Check(ctx, ver)
			if err != nil || !info.HasUpdate {
				return nil
			}
			return updateCheckMsg{info: info}
		})
	}
	cmds = append(cmds, func() tea.Msg {
		dir, err := config.ConfigDir()
		if err != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		st, err := daemon.NewClient(dir).Status(ctx)
		if err != nil {
			return nil
		}
		return daemonStatusMsg{status: st}
	})
	return tea.Batch(cmds...)
}

func (m *menuScreen) Cleanup() {}

func (m *menuScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetWidth(msg.Width)
		return m, nil

	case updateCheckMsg:
		m.updateInfo = msg.info
		return m, nil

	case daemonStatusMsg:
		m.daemonStatus = msg.status
		return m, nil

	case updateDoneMsg:
		m.updating = false
		if msg.err != nil {
			m.updateStatus = styleError.Render("Update failed: " + msg.err.Error())
			return m, nil
		}
		m.updateInfo = nil
		m.updateStatus = styleSuccess.Render(fmt.Sprintf("Updated to %s, restart fto", msg.info.Latest))
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "q" {
			return m, tea.Quit
		}
		if msg.String() == "u" && m.updateInfo != nil && !m.updating {
			m.updating = true
			m.updateStatus = styleWarning.Render("Updating to " + m.updateInfo.Latest + "...")
			ver := m.version
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				info, err := updater.Apply(ctx, ver, nil)
				return updateDoneMsg{info: info, err: err}
			}
		}
		if msg.Type == tea.KeyEnter {
			if item, ok := m.list.SelectedItem().(modeItem); ok {
				return m, func() tea.Msg {
					return NavigateMsg{Mode: item.name}
				}
			}
		}
	}

	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m *menuScreen) View() string {
	body := "\n" + m.list.View()
	if m.daemonStatus != nil && m.daemonStatus.Running {
		badge := fmt.Sprintf("Daemon online • %d peers online", m.daemonStatus.OnlinePeers)
		if m.daemonStatus.InboxCount > 0 {
			badge += fmt.Sprintf(" • %d pending", m.daemonStatus.InboxCount)
		}
		body += "\n\n  " + styleSuccess.Render(badge)
	}
	if m.updateStatus != "" {
		body += "\n\n  " + m.updateStatus
	} else if m.updateInfo != nil {
		body += "\n\n  " + styleWarning.Render(fmt.Sprintf("Update available: %s, press u to update", m.updateInfo.Latest))
	}
	help := "↑/↓: move • enter: open • q: quit"
	if m.updateInfo != nil && !m.updating {
		help = "↑/↓: move • enter: open • u: update • q: quit"
	}
	return AppFrame("P2P file transfer", body, help, m.width, m.height)
}
