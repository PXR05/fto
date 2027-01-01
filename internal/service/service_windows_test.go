//go:build windows

package service

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"fto/internal/config"
)

func decodeUTF16LE(b []byte) (string, error) {
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xFE {
		return "", fmt.Errorf("missing UTF-16LE BOM")
	}
	raw := b[2:]
	if len(raw)%2 != 0 {
		return "", fmt.Errorf("odd UTF-16LE byte length %d", len(raw))
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return string(utf16.Decode(u)), nil
}

func TestBuildTaskXML(t *testing.T) {
	exePath := `C:\Program Files\FTO & Tools\fto.exe`
	const testSID = "S-1-5-21-1000-2000-3000-1001"
	data, err := buildTaskXML(exePath, testSID)
	if err != nil {
		t.Fatalf("buildTaskXML failed: %v", err)
	}
	text, err := decodeUTF16LE(data)
	if err != nil {
		t.Fatalf("decodeUTF16LE failed: %v", err)
	}
	if !strings.HasPrefix(text, `<?xml version="1.0" encoding="UTF-16"?>`) {
		t.Fatalf("expected UTF-16 XML header, got: %.80s", text)
	}
	utf8XML := strings.Replace(text, `encoding="UTF-16"`, `encoding="UTF-8"`, 1)

	var parsed taskDefinition
	if err := xml.Unmarshal([]byte(utf8XML), &parsed); err != nil {
		t.Fatalf("generated XML failed to parse: %v\n%s", err, text)
	}

	if parsed.Version != "1.2" {
		t.Fatalf("expected version 1.2, got %q", parsed.Version)
	}
	if !strings.HasSuffix(strings.ToLower(parsed.Actions.Exec.Command), "conhost.exe") {
		t.Fatalf("expected Command to end with conhost.exe, got %q", parsed.Actions.Exec.Command)
	}
	wantArgs := fmt.Sprintf(`--headless "%s" daemon start`, exePath)
	if parsed.Actions.Exec.Arguments != wantArgs {
		t.Fatalf("expected Arguments %q, got %q", wantArgs, parsed.Actions.Exec.Arguments)
	}
	if parsed.Settings.DisallowStartIfOnBatteries {
		t.Fatalf("expected DisallowStartIfOnBatteries to be false")
	}
	if parsed.Settings.StopIfGoingOnBatteries {
		t.Fatalf("expected StopIfGoingOnBatteries to be false")
	}
	if parsed.Settings.ExecutionTimeLimit != "PT0S" {
		t.Fatalf("expected ExecutionTimeLimit PT0S, got %q", parsed.Settings.ExecutionTimeLimit)
	}
	if !parsed.Triggers.LogonTrigger.Enabled {
		t.Fatalf("expected LogonTrigger.Enabled to be true")
	}
	if parsed.Triggers.LogonTrigger.UserID != testSID {
		t.Fatalf("expected LogonTrigger.UserId %q, got %q", testSID, parsed.Triggers.LogonTrigger.UserID)
	}
	if parsed.Principals.Principal.UserID != testSID {
		t.Fatalf("expected Principal.UserId %q, got %q", testSID, parsed.Principals.Principal.UserID)
	}
	if !strings.Contains(text, "&amp;") {
		t.Fatalf("expected XML escaping for '&' in path, got:\n%s", text)
	}
}

func TestSchtasksCreateWithGeneratedXML(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}
	userSID, err := currentUserSID()
	if err != nil {
		t.Fatalf("currentUserSID failed: %v", err)
	}
	data, err := buildTaskXML(exePath, userSID)
	if err != nil {
		t.Fatalf("buildTaskXML failed: %v", err)
	}

	tmp, err := os.CreateTemp(t.TempDir(), "fto-task-*.xml")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		t.Fatalf("write temp file: %v", err)
	}
	if err := tmp.Close(); err != nil {
		t.Fatalf("close temp file: %v", err)
	}

	tn := fmt.Sprintf("fto-daemon-test-%d", os.Getpid())
	t.Cleanup(func() {
		_ = schtasksCommand("/Delete", "/F", "/TN", tn).Run()
	})

	cmd := schtasksCommand("/Create", "/F", "/TN", tn, "/XML", tmp.Name())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("schtasks /Create /XML failed: %v\noutput: %s\nxml:\n%s", err, string(out), string(data))
	}
}

func TestRunRegValueFormat(t *testing.T) {
	exePath := `C:\Program Files\FTO\fto.exe`
	got := runRegValue(exePath)
	wantSuffix := `--headless "C:\Program Files\FTO\fto.exe" daemon start`
	if !strings.HasSuffix(got, wantSuffix) {
		t.Fatalf("runRegValue() = %q, want suffix %q", got, wantSuffix)
	}
	if !strings.HasPrefix(got, `"`) || !strings.Contains(strings.ToLower(got), `conhost.exe"`) {
		t.Fatalf("expected quoted conhost.exe prefix in runRegValue(), got %q", got)
	}
}

func TestUIRunRegValueAndName(t *testing.T) {
	orig := config.BuildChannel
	defer func() { config.BuildChannel = orig }()

	config.BuildChannel = "release"
	if got := uiRunName(); got != "fto-ui" {
		t.Fatalf("release uiRunName() = %q, want %q", got, "fto-ui")
	}
	config.BuildChannel = "dev"
	if got := uiRunName(); got != "fto-ui-dev" {
		t.Fatalf("dev uiRunName() = %q, want %q", got, "fto-ui-dev")
	}

	exePath := `C:\Program Files\FTO\fto-ui.exe`
	want := `"C:\Program Files\FTO\fto-ui.exe" --tray`
	if got := uiRunRegValue(exePath); got != want {
		t.Fatalf("uiRunRegValue() = %q, want %q", got, want)
	}
}
