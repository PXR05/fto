//go:build windows

package desktopui

import (
	"encoding/xml"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const windowsAUMID = "dev.pxr0.fto"

var registerAUMIDOnce sync.Once

func ensureWindowsAUMID() {
	registerAUMIDOnce.Do(func() {
		ps := fmt.Sprintf(
			`$p='HKCU:\Software\Classes\AppUserModelId\%s';if(-not (Test-Path $p)){New-Item -Path $p -Force|Out-Null};Set-ItemProperty -Path $p -Name 'DisplayName' -Value 'FTO' -Force`,
			windowsAUMID,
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
	ps := fmt.Sprintf(
		`$ErrorActionPreference='Stop';[Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]|Out-Null;[Windows.Data.Xml.Dom.XmlDocument,Windows.Data.Xml.Dom.XmlDocument,ContentType=WindowsRuntime]|Out-Null;$x=New-Object Windows.Data.Xml.Dom.XmlDocument;$x.LoadXml('%s');$t=New-Object Windows.UI.Notifications.ToastNotification $x;[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('%s').Show($t)`,
		strings.ReplaceAll(toastXML, "'", "''"),
		windowsAUMID,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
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
