package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"fto/internal/config"
)

type Screen interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (Screen, tea.Cmd)
	View() string
	Cleanup()
}

type ReturnToMenuMsg struct{}

type NavigateMsg struct {
	Mode string
}

type AppModel struct {
	cfg     config.Config
	version string
	screen  Screen
	width   int
	height  int
}

func NewAppModel(cfg config.Config, version string) *AppModel {
	cfg = cfg.WithDefaults()
	return &AppModel{
		cfg:     cfg,
		version: version,
		screen:  newMenuScreen(80, 24, version),
		width:   80,
		height:  24,
	}
}

func (m *AppModel) Init() tea.Cmd {
	return tea.Batch(tea.SetWindowTitle("FTO"), m.screen.Init())
}

func (m *AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			if _, onMenu := m.screen.(*menuScreen); onMenu {
				m.screen.Cleanup()
				return m, tea.Quit
			}
			m.screen.Cleanup()
			m.screen = newMenuScreen(m.width, m.height, m.version)
			return m, m.screen.Init()
		}

	case ReturnToMenuMsg:
		m.screen.Cleanup()
		m.screen = newMenuScreen(m.width, m.height, m.version)
		return m, m.screen.Init()

	case NavigateMsg:
		m.screen.Cleanup()
		switch msg.Mode {
		case "Send":
			m.screen = newSendScreen(m.cfg, m.width, m.height)
		case "Receive":
			m.screen = newReceiveScreen(m.cfg, m.width, m.height)
		case "Peers":
			m.screen = newPeersScreen(m.width, m.height)
		default:
			m.screen = newMenuScreen(m.width, m.height, m.version)
		}
		return m, m.screen.Init()
	}

	next, cmd := m.screen.Update(msg)
	m.screen = next
	return m, cmd
}

func (m *AppModel) View() string {
	return m.screen.View()
}
