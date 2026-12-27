package ui

import (
	"context"
	"fmt"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"fto/internal/config"
	"fto/internal/protocol"
	"fto/internal/transfer"
	"fto/internal/transport"
)

type recvStep int

const (
	recvStepInput recvStep = iota
	recvStepConnecting
	recvStepApprove
	recvStepTransfer
	recvStepDone
)

type recvAnswerMsg string

type recvApprovalReqMsg struct {
	manifest     protocol.Manifest
	remoteAddr   string
	pathType     transport.PathType
	resumeOffset int64
}

type recvProgressMsg transfer.Progress

type recvClipboardMsg struct {
	notice string
}

type recvScreen struct {
	cfg         config.Config
	step        recvStep
	input       textinput.Model
	progressBar progress.Model

	ctx        context.Context
	cancel     context.CancelFunc
	progressCh chan transfer.Progress
	answerCh   chan string
	approveCh  chan bool

	answerTicket string
	approvalReq  *recvApprovalReqMsg
	lastProgress transfer.Progress
	statusNote   string
	err          error
	width        int
	height       int
}

func newReceiveScreen(cfg config.Config, w, h int) *recvScreen {
	in := textinput.New()
	in.Focus()
	if cfg.SignalURL != "" {
		in.Placeholder = "Code (e.g. ABCD-2345) or fto:... offer"
	} else {
		in.Placeholder = "LAN code or fto:... offer"
	}
	in.CharLimit = 8192
	in.Width = max(24, w-10)

	pb := progress.New(progress.WithSolidFill(ColorAccent))
	pb.Width = max(20, w-12)

	return &recvScreen{
		cfg:         cfg,
		step:        recvStepInput,
		input:       in,
		progressBar: pb,
		width:       w,
		height:      h,
	}
}

func (r *recvScreen) Init() tea.Cmd {
	return textinput.Blink
}

func (r *recvScreen) Cleanup() {
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (r *recvScreen) startReceive(codeOrOffer string) tea.Cmd {
	r.step = recvStepConnecting
	r.statusNote = "Connecting..."
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.progressCh = make(chan transfer.Progress, 16)
	r.answerCh = make(chan string, 1)
	r.approveCh = make(chan bool, 1)

	ctx := r.ctx
	cfg := r.cfg
	pch := r.progressCh
	ach := r.answerCh
	apch := r.approveCh

	go func() {
		defer close(pch)
		defer close(ach)

		rep := transfer.NewChannelReporter(pch)
		conn := transport.NewPeerConnector(cfg, nil)
		sess, token, err := conn.JoinSession(ctx, codeOrOffer, func(encodedAnswer string) {
			select {
			case ach <- encodedAnswer:
			default:
			}
		})
		if err != nil {
			rep.Report(transfer.Progress{State: transfer.StateError, Error: err})
			return
		}
		defer sess.Close()

		approve := func(actx context.Context, m protocol.Manifest, remoteAddr string, pt transport.PathType, resumeOffset int64) (string, bool, error) {

			rep.Report(transfer.Progress{
				State:       transfer.StateWaitingApproval,
				TotalBytes:  m.TotalSize,
				ResumedFrom: resumeOffset,
				Manifest:    &m,
				PathType:    pt,
			})
			select {
			case <-actx.Done():
				return "", false, actx.Err()
			case ok := <-apch:
				return cfg.OutputDir, ok, nil
			}
		}
		_, _ = transfer.NewReceiver(cfg, approve, rep).Receive(ctx, sess, token)
	}()

	return tea.Batch(listenRecvProgress(pch), listenRecvAnswer(ach))
}

func listenRecvProgress(ch chan transfer.Progress) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-ch
		if !ok {
			return nil
		}
		return recvProgressMsg(p)
	}
}

func listenRecvAnswer(ch chan string) tea.Cmd {
	return func() tea.Msg {
		ans, ok := <-ch
		if !ok {
			return nil
		}
		return recvAnswerMsg(ans)
	}
}

func (r *recvScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		r.width = msg.Width
		r.height = msg.Height
		r.input.Width = max(24, msg.Width-10)
		r.progressBar.Width = max(20, msg.Width-12)
		return r, nil

	case recvClipboardMsg:
		r.statusNote = msg.notice
		return r, nil

	case recvAnswerMsg:
		r.answerTicket = string(msg)
		r.statusNote = "Send this answer to the sender."
		return r, nil

	case recvProgressMsg:
		p := transfer.Progress(msg)
		r.lastProgress = p
		switch p.State {
		case transfer.StateWaitingApproval:
			if p.Manifest != nil {
				r.approvalReq = &recvApprovalReqMsg{
					manifest:     *p.Manifest,
					pathType:     p.PathType,
					resumeOffset: p.ResumedFrom,
				}
				r.step = recvStepApprove
			}
		case transfer.StateTransferring, transfer.StateVerifying:
			r.step = recvStepTransfer
		}
		if p.State.IsTerminal() {
			r.step = recvStepDone
			if p.Error != nil {
				r.err = p.Error
			}
			return r, nil
		}
		return r, listenRecvProgress(r.progressCh)

	case tea.KeyMsg:
		switch r.step {
		case recvStepInput:
			if msg.Type == tea.KeyEsc {
				return r, func() tea.Msg { return ReturnToMenuMsg{} }
			}
			if msg.String() == "ctrl+v" {
				if text, err := clipboard.ReadAll(); err == nil {
					r.input.SetValue(strings.TrimSpace(text))
				}
				return r, nil
			}
			if msg.Type == tea.KeyEnter {
				val := strings.TrimSpace(r.input.Value())
				if val != "" {
					return r, r.startReceive(val)
				}
				return r, nil
			}
			var cmd tea.Cmd
			r.input, cmd = r.input.Update(msg)
			return r, cmd

		case recvStepConnecting:
			if msg.Type == tea.KeyEsc || msg.String() == "q" {
				return r, func() tea.Msg { return ReturnToMenuMsg{} }
			}
			if r.answerTicket != "" && msg.String() == "c" {
				ticket := r.answerTicket
				return r, func() tea.Msg {
					if err := clipboard.WriteAll(ticket); err != nil {
						return recvClipboardMsg{notice: "Clipboard unavailable"}
					}
					return recvClipboardMsg{notice: "Answer copied"}
				}
			}

		case recvStepApprove:
			switch msg.String() {
			case "y", "Y", "enter":
				r.step = recvStepTransfer
				select {
				case r.approveCh <- true:
				default:
				}
				return r, nil
			case "n", "N", "esc", "q":
				select {
				case r.approveCh <- false:
				default:
				}
				return r, nil
			}

		case recvStepTransfer:
			if msg.Type == tea.KeyEsc || msg.String() == "q" {
				return r, func() tea.Msg { return ReturnToMenuMsg{} }
			}

		case recvStepDone:
			if msg.Type == tea.KeyEnter || msg.String() == "q" || msg.Type == tea.KeyEsc {
				return r, func() tea.Msg { return ReturnToMenuMsg{} }
			}
		}
	}
	return r, nil
}

func (r *recvScreen) View() string {
	var b strings.Builder
	var help string

	switch r.step {
	case recvStepInput:
		b.WriteString(styleAccent.Render("Enter code or offer") + "\n\n")
		b.WriteString(r.input.View() + "\n\n")
		if r.cfg.SignalURL == "" {
			b.WriteString(styleMuted.Render("Signal: off (LAN / ticket only)"))
		} else {
			b.WriteString(styleMuted.Render("Signal: " + r.cfg.SignalURL + " (--signal / --no-signal)"))
		}
		help = "ctrl+v: paste • enter: connect • esc: back"

	case recvStepConnecting:
		if r.answerTicket == "" {
			b.WriteString(styleMuted.Render(r.statusNote))
			help = "esc: cancel"
		} else {
			b.WriteString(styleWarning.Render("Answer ticket") + "\n\n")
			b.WriteString(styleBox.Render(WrapText(r.answerTicket, max(30, r.width-10))) + "\n\n")
			b.WriteString(styleMuted.Render(r.statusNote))
			help = "c: copy • esc: cancel"
		}

	case recvStepApprove:
		if r.approvalReq != nil {
			m := r.approvalReq.manifest
			kind := "File"
			if m.IsArchive {
				kind = fmt.Sprintf("Archive (%d files)", m.EntryCount)
			}
			b.WriteString(styleAccent.Render("Incoming") + "  " + PathBadge(r.approvalReq.pathType) + "\n\n")
			b.WriteString(fmt.Sprintf("Name: %s\n", styleAccent.Render(m.Name)))
			b.WriteString(fmt.Sprintf("Type: %s\n", kind))
			b.WriteString(fmt.Sprintf("Size: %s\n", FormatBytes(m.TotalSize)))
			b.WriteString(fmt.Sprintf("Save: %s\n", r.cfg.OutputDir))
			if r.approvalReq.resumeOffset > 0 {
				b.WriteString(styleSuccess.Render(fmt.Sprintf("Resume from %s\n", FormatBytes(r.approvalReq.resumeOffset))))
			}
			b.WriteString("\nAccept? [Y/n]")
		}
		help = "y: accept • n: reject"

	case recvStepTransfer:
		p := r.lastProgress
		name := ""
		if p.Manifest != nil {
			name = p.Manifest.Name
		}
		b.WriteString("Receiving: " + styleAccent.Render(name) + "  " + PathBadge(p.PathType) + "\n\n")
		if p.State == transfer.StateVerifying {
			b.WriteString(r.progressBar.ViewAs(1.0) + "\n\n")
			b.WriteString("Verifying SHA-256...")
		} else {
			b.WriteString(r.progressBar.ViewAs(p.Percent()) + "\n\n")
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

	case recvStepDone:
		if r.err != nil {
			b.WriteString(styleError.Render("Failed: "+r.err.Error()) + "\n")
		} else {
			b.WriteString(styleSuccess.Render("File received") + "\n\n")
			b.WriteString("Path:   " + PathBadge(r.lastProgress.PathType) + "\n")
			b.WriteString("Saved:  " + styleAccent.Render(r.lastProgress.SavedPath) + "\n")
			b.WriteString("Size:   " + FormatBytes(r.lastProgress.TotalBytes) + "\n")
			b.WriteString("SHA256: " + styleMuted.Render(r.lastProgress.SHA256) + "\n")
		}
		help = "enter: menu"
	}

	return AppFrame("receive", styleContainer.Render(b.String()), help, r.width, r.height)
}
