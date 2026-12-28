package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"fto/internal/config"
	"fto/internal/transfer"
	"fto/internal/transport"
)

type sendStep int

const (
	sendStepPick sendStep = iota
	sendStepHosting
	sendStepTransfer
	sendStepDone
)

type sendHostedMsg struct {
	host *transport.PendingHost
	err  error
}

type sendProgressMsg transfer.Progress

type sendClipboardMsg struct {
	notice string
}

type sendScreen struct {
	cfg          config.Config
	step         sendStep
	filepicker   filepicker.Model
	answerInput  textinput.Model
	progressBar  progress.Model
	selectedPath string

	ctx        context.Context
	cancel     context.CancelFunc
	host       *transport.PendingHost
	progressCh chan transfer.Progress

	lastProgress transfer.Progress
	statusNote   string
	err          error
	width        int
	height       int
}

func newSendScreen(cfg config.Config, w, h int) *sendScreen {
	fp := filepicker.New()
	fp.CurrentDirectory, _ = os.Getwd()
	fp.AllowedTypes = []string{}
	fp.ShowHidden = false
	fp.ShowPermissions = false
	fp.FileAllowed = true
	fp.DirAllowed = true
	fp.Height = max(5, h-10)
	fp.Styles = filepicker.Styles{
		Cursor:         lipgloss.NewStyle().Foreground(lipgloss.Color(ColorAccent)),
		Symlink:        lipgloss.NewStyle().Foreground(lipgloss.Color(ColorSuccess)),
		Directory:      lipgloss.NewStyle().Foreground(lipgloss.Color(ColorWarning)),
		File:           lipgloss.NewStyle(),
		Permission:     lipgloss.NewStyle().Foreground(lipgloss.Color(ColorMuted)),
		Selected:       lipgloss.NewStyle().Foreground(lipgloss.Color(ColorAccent)).Bold(true),
		FileSize:       lipgloss.NewStyle().Foreground(lipgloss.Color(ColorMuted)).Width(9).Align(lipgloss.Right),
		EmptyDirectory: lipgloss.NewStyle().Foreground(lipgloss.Color(ColorMuted)).SetString("Empty directory."),
	}

	ansInput := textinput.New()
	ansInput.Placeholder = "Paste fta:... answer"
	ansInput.CharLimit = 8192
	ansInput.Width = max(20, w-10)

	pb := progress.New(progress.WithSolidFill(ColorAccent))
	pb.Width = max(20, w-12)

	return &sendScreen{
		cfg:         cfg,
		step:        sendStepPick,
		filepicker:  fp,
		answerInput: ansInput,
		progressBar: pb,
		width:       w,
		height:      h,
	}
}

func (s *sendScreen) Init() tea.Cmd {
	return s.filepicker.Init()
}

func (s *sendScreen) Cleanup() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.host != nil {
		_ = s.host.Close()
		s.host = nil
	}
}

func (s *sendScreen) startHosting(path string) tea.Cmd {
	s.selectedPath = path
	s.step = sendStepHosting
	s.statusNote = "Gathering endpoints..."
	s.ctx, s.cancel = context.WithCancel(context.Background())
	ctx := s.ctx
	cfg := s.cfg

	return func() tea.Msg {
		conn := transport.NewPeerConnector(cfg, nil)
		host, err := conn.HostSession(ctx)
		return sendHostedMsg{host: host, err: err}
	}
}

func (s *sendScreen) waitAndSend(host *transport.PendingHost) tea.Cmd {
	s.progressCh = make(chan transfer.Progress, 16)
	ch := s.progressCh
	ctx := s.ctx
	cfg := s.cfg
	path := s.selectedPath

	go func() {
		defer close(ch)
		rep := transfer.NewChannelReporter(ch)
		sess, token, err := host.Wait(ctx)
		if err != nil {
			rep.Report(transfer.Progress{State: transfer.StateError, Error: err})
			return
		}
		defer sess.Close()
		_, _ = transfer.NewSender(cfg, rep).Send(ctx, sess, token, []string{path})
	}()

	return listenSendProgress(ch)
}

func listenSendProgress(ch chan transfer.Progress) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-ch
		if !ok {
			return nil
		}
		return sendProgressMsg(p)
	}
}

func (s *sendScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width = msg.Width
		s.height = msg.Height
		s.filepicker.Height = max(5, msg.Height-10)
		s.progressBar.Width = max(20, msg.Width-12)
		s.answerInput.Width = max(20, msg.Width-10)
		return s, nil

	case sendClipboardMsg:
		s.statusNote = msg.notice
		return s, nil

	case sendHostedMsg:
		if msg.err != nil {
			s.err = msg.err
			s.step = sendStepDone
			return s, nil
		}
		s.host = msg.host
		s.statusNote = ""
		s.answerInput.Focus()
		return s, tea.Batch(textinput.Blink, s.waitAndSend(msg.host))

	case sendProgressMsg:
		p := transfer.Progress(msg)
		s.lastProgress = p
		if p.State == transfer.StateTransferring || p.State == transfer.StateHandshaking || p.State == transfer.StateWaitingApproval || p.State == transfer.StateVerifying {
			s.step = sendStepTransfer
		}
		if p.State.IsTerminal() {
			s.step = sendStepDone
			if p.Error != nil {
				s.err = p.Error
			}
			return s, nil
		}
		return s, listenSendProgress(s.progressCh)

	case tea.KeyMsg:
		switch s.step {
		case sendStepPick:
			if msg.String() == "q" || msg.Type == tea.KeyEsc {
				return s, func() tea.Msg { return ReturnToMenuMsg{} }
			}
			if msg.String() == "s" {

				return s, s.startHosting(s.filepicker.CurrentDirectory)
			}

		case sendStepHosting:
			if msg.Type == tea.KeyEsc {
				return s, func() tea.Msg { return ReturnToMenuMsg{} }
			}
			if s.host != nil && s.answerInput.Value() == "" && msg.String() == "c" {
				ticket := s.host.EncodedOffer
				return s, func() tea.Msg {
					if err := clipboard.WriteAll(ticket); err != nil {
						return sendClipboardMsg{notice: "Clipboard unavailable"}
					}
					return sendClipboardMsg{notice: "Offer copied"}
				}
			}
			if s.host != nil && msg.String() == "ctrl+v" {
				if text, err := clipboard.ReadAll(); err == nil {
					s.answerInput.SetValue(strings.TrimSpace(text))
				}
				return s, nil
			}
			if s.host != nil && msg.Type == tea.KeyEnter {
				val := strings.TrimSpace(s.answerInput.Value())
				if val != "" {
					if err := s.host.SubmitAnswer(val); err != nil {
						s.statusNote = "Invalid answer: " + err.Error()
					} else {
						s.statusNote = "Punching NAT..."
						s.answerInput.SetValue("")
					}
				}
				return s, nil
			}
			var cmd tea.Cmd
			s.answerInput, cmd = s.answerInput.Update(msg)
			return s, cmd

		case sendStepTransfer:
			if msg.String() == "q" || msg.Type == tea.KeyEsc {
				return s, func() tea.Msg { return ReturnToMenuMsg{} }
			}

		case sendStepDone:
			if msg.Type == tea.KeyEnter || msg.String() == "q" || msg.Type == tea.KeyEsc {
				return s, func() tea.Msg { return ReturnToMenuMsg{} }
			}
		}
	}

	if s.step == sendStepPick {
		var cmd tea.Cmd
		s.filepicker, cmd = s.filepicker.Update(msg)
		if ok, path := s.filepicker.DidSelectFile(msg); ok {
			return s, s.startHosting(path)
		}
		return s, cmd
	}
	return s, nil
}

func (s *sendScreen) View() string {
	var b strings.Builder
	var help string

	switch s.step {
	case sendStepPick:
		b.WriteString(styleAccent.Render("Pick a file") + "\n")
		b.WriteString(styleMuted.Render(s.filepicker.CurrentDirectory) + "\n\n")
		b.WriteString(s.filepicker.View())
		help = "↑/↓: move • enter: send • s: folder • q: back"

	case sendStepHosting:
		b.WriteString("Sending: " + styleAccent.Render(filepath.Base(s.selectedPath)) + "\n\n")
		if s.host == nil {
			b.WriteString(styleMuted.Render(s.statusNote))
			help = "esc: cancel"
		} else {
			codeLabel := "LAN Code: "
			if s.host.SignalActive {
				codeLabel = "Code: "
			}
			b.WriteString(codeLabel + styleAccent.Render(s.host.Code))
			if s.host.HasUPnP {
				b.WriteString("  " + styleSuccess.Render("UPnP mapped"))
			}
			b.WriteString("\n" + styleMuted.Render(s.host.CandidateSummary) + "\n")
			if s.cfg.SignalURL == "" {
				b.WriteString(styleMuted.Render("Signal: off (LAN / ticket only)") + "\n\n")
			} else if s.host.SignalWarning != "" {
				b.WriteString(styleWarning.Render("Signal unreachable | LAN / ticket fallback") + "\n\n")
			} else {
				b.WriteString(styleMuted.Render("Signal: "+s.cfg.SignalURL+" (--signal / --no-signal)") + "\n\n")
			}
			b.WriteString("Offer:\n")
			b.WriteString(styleBox.Render(WrapText(s.host.EncodedOffer, max(30, s.width-10))) + "\n\n")
			b.WriteString("Answer:\n")
			b.WriteString(s.answerInput.View() + "\n")
			if s.statusNote != "" {
				b.WriteString("\n" + styleWarning.Render(s.statusNote))
			}
			help = "c: copy • ctrl+v: paste • enter: submit • esc: back"
		}

	case sendStepTransfer:
		p := s.lastProgress
		b.WriteString("Sending: " + styleAccent.Render(filepath.Base(s.selectedPath)) + "  " + PathBadge(p.PathType) + "\n\n")
		switch p.State {
		case transfer.StateHandshaking:
			b.WriteString("Handshaking...")
		case transfer.StateWaitingApproval:
			b.WriteString("Waiting for approval...")
		case transfer.StateVerifying:
			b.WriteString(s.progressBar.ViewAs(1.0) + "\n\n")
			b.WriteString("Verifying SHA-256...")
		default:
			b.WriteString(s.progressBar.ViewAs(p.Percent()) + "\n\n")
			b.WriteString(fmt.Sprintf("%s / %s  •  %s  •  ETA %s",
				FormatBytes(p.BytesTransferred),
				FormatBytes(p.TotalBytes),
				FormatSpeed(p.SpeedBytesPerSec),
				FormatETA(p.ETA),
			))
			if p.ResumedFrom > 0 {
				b.WriteString("\n" + styleMuted.Render("Resumed from "+FormatBytes(p.ResumedFrom)))
			}
		}
		help = "q: cancel"

	case sendStepDone:
		if s.err != nil {
			b.WriteString(styleError.Render("Failed: "+s.err.Error()) + "\n")
		} else {
			b.WriteString(styleSuccess.Render("Transfer complete") + "\n\n")
			b.WriteString("Path:   " + PathBadge(s.lastProgress.PathType) + "\n")
			b.WriteString("File:   " + filepath.Base(s.selectedPath) + "\n")
			b.WriteString("Size:   " + FormatBytes(s.lastProgress.TotalBytes) + "\n")
			b.WriteString("SHA256: " + styleMuted.Render(s.lastProgress.SHA256) + "\n")
		}
		help = "enter: menu"
	}

	return AppFrame("send", styleContainer.Render(b.String()), help, s.width, s.height)
}
