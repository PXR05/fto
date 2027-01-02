//go:build windows

package desktopui

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"fto/internal/config"
	"fto/internal/protocol"
)

func windowsToastIdentity() (aumid, displayName string) {
	if config.IsDev() {
		return "dev.pxr0.fto.dev", "FTO (dev)"
	}
	return "dev.pxr0.fto", "FTO"
}

var registerAUMIDOnce sync.Once

func ensureWindowsAUMID() {
	registerAUMIDOnce.Do(func() {
		aumid, displayName := windowsToastIdentity()
		ps := fmt.Sprintf(
			`$p='HKCU:\Software\Classes\AppUserModelId\%s';if(-not (Test-Path $p)){New-Item -Path $p -Force|Out-Null};Set-ItemProperty -Path $p -Name 'DisplayName' -Value '%s' -Force`,
			aumid,
			displayName,
		)
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
	})
}

func xmlEscapeAttr(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func showWindowsToast(toastXML string) {
	ensureWindowsAUMID()
	aumid, _ := windowsToastIdentity()
	ps := fmt.Sprintf(
		`$ErrorActionPreference='Stop';[Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]|Out-Null;[Windows.Data.Xml.Dom.XmlDocument,Windows.Data.Xml.Dom.XmlDocument,ContentType=WindowsRuntime]|Out-Null;$x=New-Object Windows.Data.Xml.Dom.XmlDocument;$x.LoadXml('%s');$t=New-Object Windows.UI.Notifications.ToastNotification $x;[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('%s').Show($t)`,
		strings.ReplaceAll(toastXML, "'", "''"),
		aumid,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func notifyIncomingOffer(title, body, thumbB64, thumbMIME string) bool {
	var imageTag string
	var tempThumb string
	if raw, normMIME, err := protocol.ValidateThumbnail(thumbB64, thumbMIME); err == nil && len(raw) > 0 {
		ext := ".jpg"
		if normMIME == "image/webp" {
			ext = ".webp"
		}
		p := filepath.Join(os.TempDir(), fmt.Sprintf("fto-notif-thumb-%d%s", time.Now().UnixNano(), ext))
		if werr := os.WriteFile(p, raw, 0o600); werr == nil {
			tempThumb = p
			uri := "file:///" + strings.ReplaceAll(p, "\\", "/")
			imageTag = fmt.Sprintf(`<image src="%s" placement="hero"/>`, xmlEscapeAttr(uri))
		}
	}
	toastXML := fmt.Sprintf(
		`<toast><visual><binding template="ToastGeneric"><text>%s</text><text>%s</text>%s</binding></visual></toast>`,
		xmlEscapeAttr(title),
		xmlEscapeAttr(body),
		imageTag,
	)
	go func() {
		showWindowsToast(toastXML)
		if tempThumb != "" {
			time.AfterFunc(30*time.Second, func() { _ = os.Remove(tempThumb) })
		}
	}()
	return true
}

func notifyTransferComplete(title, body, savedPath string) bool {
	var toastXML string
	if savedPath != "" {
		absPath, err := filepath.Abs(savedPath)
		if err != nil {
			absPath = savedPath
		}
		parentDir := filepath.Dir(absPath)
		fileURI := "file:///" + strings.ReplaceAll(absPath, "\\", "/")
		dirURI := "file:///" + strings.ReplaceAll(parentDir, "\\", "/")
		toastXML = fmt.Sprintf(
			`<toast><visual><binding template="ToastGeneric"><text>%s</text><text>%s</text></binding></visual><actions><action content="Open" activationType="protocol" arguments="%s"/><action content="Show in Folder" activationType="protocol" arguments="%s"/></actions></toast>`,
			xmlEscapeAttr(title),
			xmlEscapeAttr(body),
			xmlEscapeAttr(fileURI),
			xmlEscapeAttr(dirURI),
		)
	} else {
		toastXML = fmt.Sprintf(
			`<toast><visual><binding template="ToastGeneric"><text>%s</text><text>%s</text></binding></visual></toast>`,
			xmlEscapeAttr(title),
			xmlEscapeAttr(body),
		)
	}
	go showWindowsToast(toastXML)
	return true
}
