package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"fto/internal/config"
	"fto/internal/daemon"
)

type peersLoadedMsg struct {
	status *daemon.StatusResponse
	peers  []daemon.PeerView
	inbox  []daemon.InboxItem
	err    error
}

type peerActionDoneMsg struct {
	note string
	err  error
}

type peersScreen struct {
	status  *daemon.StatusResponse
	peers   []daemon.PeerView
	inbox   []daemon.InboxItem
	cursor  int
	note    string
	errText string
	loading bool
	width   int
	height  int
}

func newPeersScreen(w, h int) *peersScreen {
	return &peersScreen{
		loading: true,
		width:   w,
		height:  h,
	}
}

func (p *peersScreen) Init() tea.Cmd {
	return fetchDaemonPeersCmd()
}

func (p *peersScreen) Cleanup() {}

func fetchDaemonPeersCmd() tea.Cmd {
	return func() tea.Msg {
		dir, err := config.ConfigDir()
		if err != nil {
			return peersLoadedMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cli := daemon.NewClient(dir)
		st, err := cli.Status(ctx)
		if err != nil {
			return peersLoadedMsg{err: err}
		}
		list, err := cli.Peers(ctx)
		if err != nil {
			return peersLoadedMsg{status: st, err: err}
		}
		inbox, _ := cli.Inbox(ctx)
		return peersLoadedMsg{status: st, peers: list, inbox: inbox}
	}
}

func (p *peersScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
		return p, nil

	case peersLoadedMsg:
		p.loading = false
		p.status = msg.status
		p.peers = msg.peers
		p.inbox = msg.inbox
		if msg.err != nil {
			p.errText = msg.err.Error()
		} else {
			p.errText = ""
		}
		if p.cursor >= len(p.peers) {
			p.cursor = max(0, len(p.peers)-1)
		}
		return p, nil

	case peerActionDoneMsg:
		if msg.err != nil {
			p.errText = msg.err.Error()
			p.note = ""
		} else {
			p.errText = ""
			p.note = msg.note
		}
		return p, fetchDaemonPeersCmd()

	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "q":
			return p, func() tea.Msg { return ReturnToMenuMsg{} }
		case "r":
			p.loading = true
			return p, fetchDaemonPeersCmd()
		case "up", "k":
			if p.cursor > 0 {
				p.cursor--
			}
		case "down", "j":
			if p.cursor < len(p.peers)-1 {
				p.cursor++
			}
		case "t":
			if len(p.peers) > 0 && p.cursor < len(p.peers) {
				target := p.peers[p.cursor]
				return p, func() tea.Msg {
					dir, err := config.ConfigDir()
					if err != nil {
						return peerActionDoneMsg{err: err}
					}
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					_, err = daemon.NewClient(dir).TrustPeer(ctx, daemon.TrustRequest{IDOrName: target.ID})
					if err != nil {
						return peerActionDoneMsg{err: err}
					}
					return peerActionDoneMsg{note: "Trusted " + target.Name}
				}
			}
		case "a":
			if len(p.inbox) > 0 {
				id := p.inbox[0].ID
				return p, func() tea.Msg {
					dir, err := config.ConfigDir()
					if err != nil {
						return peerActionDoneMsg{err: err}
					}
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					if err := daemon.NewClient(dir).RespondInbox(ctx, id, true, ""); err != nil {
						return peerActionDoneMsg{err: err}
					}
					return peerActionDoneMsg{note: "Accepted " + id}
				}
			}
		case "x":
			if len(p.inbox) > 0 {
				id := p.inbox[0].ID
				return p, func() tea.Msg {
					dir, err := config.ConfigDir()
					if err != nil {
						return peerActionDoneMsg{err: err}
					}
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					if err := daemon.NewClient(dir).RespondInbox(ctx, id, false, ""); err != nil {
						return peerActionDoneMsg{err: err}
					}
					return peerActionDoneMsg{note: "Rejected " + id}
				}
			}
		}
	}
	return p, nil
}

func (p *peersScreen) View() string {
	var b strings.Builder
	b.WriteString("\n")
	if p.loading {
		b.WriteString("  " + styleMuted.Render("Loading daemon status & peers..."))
	} else if p.status == nil {
		b.WriteString("  " + styleWarning.Render("Background daemon is not running."))
		b.WriteString("\n\n  Start it with:  fto daemon start")
	} else {
		fmt.Fprintf(&b, "  Daemon: %s (%s) • %d online • %d pending\n\n",
			p.status.DeviceName, p.status.ShortID, p.status.OnlinePeers, len(p.inbox))

		if len(p.inbox) > 0 {
			it := p.inbox[0]
			b.WriteString("  " + styleWarning.Render(fmt.Sprintf("Incoming from %s: %s (%s) — press a to accept, x to reject",
				it.PeerName, it.Name, FormatBytes(it.TotalSize))) + "\n\n")
		}

		if len(p.peers) == 0 {
			b.WriteString("  " + styleMuted.Render("No nearby or saved peers yet."))
		} else {
			for i, pv := range p.peers {
				prefix := "  "
				if i == p.cursor {
					prefix = styleAccent.Render("▸ ")
				}
				status := styleMuted.Render("offline")
				if pv.Online {
					status = styleSuccess.Render("online ")
				}
				trust := styleMuted.Render("nearby ")
				if pv.Trusted {
					trust = styleAccent.Render("trusted")
				}
				short := pv.ID
				if len(short) >= 8 {
					short = short[:4] + "-" + short[4:8]
				}
				fmt.Fprintf(&b, "  %s[%s] [%s] %s  %s (%s)\n", prefix, status, trust, pv.Name, short, pv.Source)
			}
		}
	}
	if p.note != "" {
		b.WriteString("\n\n  " + styleSuccess.Render(p.note))
	}
	if p.errText != "" {
		b.WriteString("\n\n  " + styleError.Render(p.errText))
	}
	help := "↑/↓: select • t: trust • a/x: accept/reject inbox • r: refresh • esc: back"
	return AppFrame("Peers & Inbox", b.String(), help, p.width, p.height)
}
