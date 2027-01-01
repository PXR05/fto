package desktopui

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"fto/internal/app"
	"fto/internal/peers"
	"fto/internal/protocol"

	"github.com/atotto/clipboard"
	"github.com/egoist/mygo"
)

func trayTierPriority(tier string) int {
	switch peers.TrustTier(strings.ToLower(strings.TrimSpace(tier))) {
	case peers.TierSelf:
		return 0
	case peers.TierTrusted:
		return 1
	default:
		return 2
	}
}

func RankTrayPeers(ps []app.PeerView, limit int) []app.PeerView {
	out := make([]app.PeerView, 0, len(ps))
	for _, p := range ps {
		if !p.Online || !p.Trusted {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		pi := trayTierPriority(out[i].TrustTier)
		pj := trayTierPriority(out[j].TrustTier)
		if pi != pj {
			return pi < pj
		}
		ni := strings.ToLower(out[i].Name)
		nj := strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (a *App) SetOnTrayChanged(fn func(app.StatusSnapshot, []app.PeerView)) {
	a.mu.Lock()
	a.onTrayChanged = fn
	a.mu.Unlock()
}

func (a *App) notifyTrayChanged() {
	a.mu.Lock()
	fn := a.onTrayChanged
	a.mu.Unlock()
	if fn != nil {
		fn(a.status.Peek(), a.peers.Peek())
	}
}

func (a *App) BindQuickDropWindow(win *mygo.Window) {
	a.mu.Lock()
	a.quickDropWin = win
	a.mu.Unlock()
}

func (a *App) SetOnQuickDropDismiss(fn func()) {
	a.mu.Lock()
	a.onQuickDropDismiss = fn
	a.mu.Unlock()
}

func (a *App) ShowQuickDrop() {
	a.mu.Lock()
	w := a.quickDropWin
	a.mu.Unlock()
	if w != nil {
		w.Show()
		w.Focus()
	}
}

func (a *App) HideQuickDrop() {
	a.mu.Lock()
	w := a.quickDropWin
	cb := a.onQuickDropDismiss
	a.mu.Unlock()
	if w != nil {
		w.Hide()
	}
	if cb != nil {
		cb()
	}
}

func (a *App) ToggleQuickDrop() {
	a.mu.Lock()
	w := a.quickDropWin
	a.mu.Unlock()
	if w == nil {
		return
	}
	if w.IsVisible() {
		a.HideQuickDrop()
		return
	}
	a.ShowQuickDrop()
}

func (a *App) dismissQuickDrop() {
	a.HideQuickDrop()
}

func (a *App) readClipboardText() (string, error) {
	a.mu.Lock()
	fn := a.readClipboard
	a.mu.Unlock()
	if fn == nil {
		fn = clipboard.ReadAll
	}
	return fn()
}

func (a *App) SendFilesToPeer(peerID string, paths []string) {
	if a.backend == nil || peerID == "" || len(paths) == 0 {
		return
	}
	clean := make([]string, 0, len(paths))
	for _, p := range paths {
		if t := strings.TrimSpace(p); t != "" {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return
	}
	go func() {
		res, err := a.backend.SendToPeer(a.ctx(), app.SendRequest{
			To:    peerID,
			Paths: clean,
		})
		if err != nil {
			a.setNotice("err", err.Error())
			return
		}
		a.setNotice("ok", fmt.Sprintf("Sent %s to %s", formatBytes(res.BytesSent), res.PeerName))
	}()
}

func (a *App) SendFilesDialogToPeer(peerID string) {
	if a.backend == nil || peerID == "" {
		return
	}
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "Send files",
			Multiple: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.SendFilesToPeer(peerID, paths)
	}()
}

func (a *App) SendClipboardToPeer(peerID string) error {
	if a.backend == nil {
		return errors.New("backend unavailable")
	}
	if strings.TrimSpace(peerID) == "" {
		return errors.New("peer is required")
	}
	raw, err := a.readClipboardText()
	if err != nil {
		return fmt.Errorf("read clipboard: %w", err)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("clipboard is empty")
	}
	if info, statErr := os.Stat(trimmed); statErr == nil && info != nil {
		res, err := a.backend.SendToPeer(a.ctx(), app.SendRequest{
			To:    peerID,
			Paths: []string{trimmed},
		})
		if err != nil {
			return err
		}
		a.setNotice("ok", fmt.Sprintf("Sent %s to %s", formatBytes(res.BytesSent), res.PeerName))
		return nil
	}
	isURL := protocol.IsSafeWebURL(trimmed)
	res, err := a.backend.SendText(a.ctx(), app.SendTextRequest{
		To:    peerID,
		Text:  trimmed,
		IsURL: isURL,
	})
	if err != nil {
		return err
	}
	label := "Sent text to "
	if isURL {
		label = "Sent link to "
	}
	a.setNotice("ok", label+res.PeerName)
	return nil
}

func (a *App) SendClipboardToPeerAsync(peerID string) {
	go func() {
		if err := a.SendClipboardToPeer(peerID); err != nil {
			a.setNotice("err", err.Error())
		}
	}()
}

func (a *App) handleQuickDropFiles(peerID string, files []string) {
	if len(files) == 0 {
		return
	}
	a.SendFilesToPeer(peerID, files)
	a.dismissQuickDrop()
}
