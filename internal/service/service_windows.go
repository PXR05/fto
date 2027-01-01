//go:build windows

package service

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"syscall"
	"unicode/utf16"

	"fto/internal/config"
)

const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
)

type taskDefinition struct {
	XMLName          xml.Name             `xml:"Task"`
	Version          string               `xml:"version,attr"`
	Xmlns            string               `xml:"xmlns,attr"`
	RegistrationInfo taskRegistrationInfo `xml:"RegistrationInfo"`
	Triggers         taskTriggers         `xml:"Triggers"`
	Principals       taskPrincipals       `xml:"Principals"`
	Settings         taskSettings         `xml:"Settings"`
	Actions          taskActions          `xml:"Actions"`
}

type taskRegistrationInfo struct {
	Description string `xml:"Description"`
}

type taskTriggers struct {
	LogonTrigger taskLogonTrigger `xml:"LogonTrigger"`
}

type taskLogonTrigger struct {
	Enabled bool   `xml:"Enabled"`
	UserID  string `xml:"UserId,omitempty"`
}

type taskPrincipals struct {
	Principal taskPrincipal `xml:"Principal"`
}

type taskPrincipal struct {
	ID        string `xml:"id,attr"`
	UserID    string `xml:"UserId,omitempty"`
	LogonType string `xml:"LogonType"`
	RunLevel  string `xml:"RunLevel"`
}

type taskSettings struct {
	MultipleInstancesPolicy    string           `xml:"MultipleInstancesPolicy"`
	DisallowStartIfOnBatteries bool             `xml:"DisallowStartIfOnBatteries"`
	StopIfGoingOnBatteries     bool             `xml:"StopIfGoingOnBatteries"`
	AllowHardTerminate         bool             `xml:"AllowHardTerminate"`
	StartWhenAvailable         bool             `xml:"StartWhenAvailable"`
	RunOnlyIfNetworkAvailable  bool             `xml:"RunOnlyIfNetworkAvailable"`
	IdleSettings               taskIdleSettings `xml:"IdleSettings"`
	AllowStartOnDemand         bool             `xml:"AllowStartOnDemand"`
	Enabled                    bool             `xml:"Enabled"`
	Hidden                     bool             `xml:"Hidden"`
	RunOnlyIfIdle              bool             `xml:"RunOnlyIfIdle"`
	WakeToRun                  bool             `xml:"WakeToRun"`
	ExecutionTimeLimit         string           `xml:"ExecutionTimeLimit"`
	Priority                   int              `xml:"Priority"`
}

type taskIdleSettings struct {
	StopOnIdleEnd bool `xml:"StopOnIdleEnd"`
	RestartOnIdle bool `xml:"RestartOnIdle"`
}

type taskActions struct {
	Context string         `xml:"Context,attr"`
	Exec    taskExecAction `xml:"Exec"`
}

type taskExecAction struct {
	Command   string `xml:"Command"`
	Arguments string `xml:"Arguments"`
}

func taskName() string {
	if config.IsDev() {
		return "fto-daemon-dev"
	}
	return "fto-daemon"
}

func ServiceName() string {
	return taskName()
}

func conhostPath() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		return filepath.Join(root, "System32", "conhost.exe")
	}
	return "conhost.exe"
}

func currentUserSID() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Uid, nil
}

func buildTaskXML(exePath, userSID string) ([]byte, error) {
	desc := "fto background peer-to-peer file transfer daemon"
	if config.IsDev() {
		desc += " (dev)"
	}
	def := taskDefinition{
		Version: "1.2",
		Xmlns:   "http://schemas.microsoft.com/windows/2004/02/mit/task",
		RegistrationInfo: taskRegistrationInfo{
			Description: desc,
		},
		Triggers: taskTriggers{
			LogonTrigger: taskLogonTrigger{
				Enabled: true,
				UserID:  userSID,
			},
		},
		Principals: taskPrincipals{
			Principal: taskPrincipal{
				ID:        "Author",
				UserID:    userSID,
				LogonType: "InteractiveToken",
				RunLevel:  "LeastPrivilege",
			},
		},
		Settings: taskSettings{
			MultipleInstancesPolicy:    "IgnoreNew",
			DisallowStartIfOnBatteries: false,
			StopIfGoingOnBatteries:     false,
			AllowHardTerminate:         true,
			StartWhenAvailable:         true,
			RunOnlyIfNetworkAvailable:  false,
			IdleSettings: taskIdleSettings{
				StopOnIdleEnd: false,
				RestartOnIdle: false,
			},
			AllowStartOnDemand: true,
			Enabled:            true,
			Hidden:             false,
			RunOnlyIfIdle:      false,
			WakeToRun:          false,
			ExecutionTimeLimit: "PT0S",
			Priority:           7,
		},
		Actions: taskActions{
			Context: "Author",
			Exec: taskExecAction{
				Command:   conhostPath(),
				Arguments: fmt.Sprintf(`--headless "%s" daemon start`, exePath),
			},
		},
	}
	body, err := xml.MarshalIndent(def, "", "  ")
	if err != nil {
		return nil, err
	}
	const utf16Header = "<?xml version=\"1.0\" encoding=\"UTF-16\"?>\r\n"
	text := utf16Header + string(body) + "\r\n"
	return encodeUTF16LE(text), nil
}

func encodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(u)*2)
	out[0], out[1] = 0xFF, 0xFE
	for i, v := range u {
		binary.LittleEndian.PutUint16(out[2+i*2:], v)
	}
	return out
}

const runRegKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func schtasksCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("schtasks", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func regCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("reg", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func runRegValue(exePath string) string {
	return fmt.Sprintf(`"%s" --headless "%s" daemon start`, conhostPath(), exePath)
}

func installRunKey(exePath string) error {
	out, err := regCommand("add", runRegKey, "/v", taskName(), "/t", "REG_SZ", "/d", runRegValue(exePath), "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("register HKCU Run entry %s: %w (%s)", taskName(), err, string(out))
	}
	return nil
}

func uninstallRunKey() error {
	if !isRunKeyInstalled() {
		return nil
	}
	out, err := regCommand("delete", runRegKey, "/v", taskName(), "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove HKCU Run entry %s: %w (%s)", taskName(), err, string(out))
	}
	return nil
}

func isTaskInstalled() bool {
	return schtasksCommand("/Query", "/TN", taskName()).Run() == nil
}

func isRunKeyInstalled() bool {
	return regCommand("query", runRegKey, "/v", taskName()).Run() == nil
}

func Install(exePath string) error {
	userSID, err := currentUserSID()
	if err != nil {
		return fmt.Errorf("resolve current user SID: %w", err)
	}
	data, err := buildTaskXML(exePath, userSID)
	if err != nil {
		return fmt.Errorf("build task xml for %s: %w", taskName(), err)
	}
	tmp, err := os.CreateTemp("", "fto-task-*.xml")
	if err != nil {
		return fmt.Errorf("create temp task xml: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp task xml: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp task xml: %w", err)
	}
	cmd := schtasksCommand("/Create", "/F", "/TN", taskName(), "/XML", tmpPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if regErr := installRunKey(exePath); regErr == nil {
			return nil
		} else {
			return fmt.Errorf("register login task %s: %w (%s); fallback failed: %v", taskName(), err, string(out), regErr)
		}
	}
	return nil
}

func Uninstall() error {
	var taskErr error
	if isTaskInstalled() {
		cmd := schtasksCommand("/Delete", "/F", "/TN", taskName())
		out, err := cmd.CombinedOutput()
		if err != nil {
			taskErr = fmt.Errorf("remove login task %s: %w (%s)", taskName(), err, string(out))
		}
	}
	regErr := uninstallRunKey()
	if taskErr != nil {
		return taskErr
	}
	return regErr
}

func IsInstalled() bool {
	return isTaskInstalled() || isRunKeyInstalled()
}

func uiRunName() string {
	if config.IsDev() {
		return "fto-ui-dev"
	}
	return "fto-ui"
}

func uiRunRegValue(exePath string) string {
	return fmt.Sprintf(`"%s" --tray`, exePath)
}

func InstallUI(exePath string) error {
	out, err := regCommand("add", runRegKey, "/v", uiRunName(), "/t", "REG_SZ", "/d", uiRunRegValue(exePath), "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("register HKCU Run entry %s: %w (%s)", uiRunName(), err, string(out))
	}
	return nil
}

func UninstallUI() error {
	if !IsUIInstalled() {
		return nil
	}
	out, err := regCommand("delete", runRegKey, "/v", uiRunName(), "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove HKCU Run entry %s: %w (%s)", uiRunName(), err, string(out))
	}
	return nil
}

func IsUIInstalled() bool {
	return regCommand("query", runRegKey, "/v", uiRunName()).Run() == nil
}

func SpawnBackground(exePath string) (int, error) {
	cmd := exec.Command(exePath, "daemon", "run")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow | createNewProcessGroup,
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
