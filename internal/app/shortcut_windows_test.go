//go:build windows

package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestStartMenuShortcutRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	dummyExe := filepath.Join(tmp, "ScrcpyApps.exe")
	if err := os.WriteFile(dummyExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	lnkPath := filepath.Join(tmp, "Start Menu", "Programs", "ScrcpyApps.lnk")
	desc := "Scrcpy 应用启动器"

	if startMenuShortcutExists(lnkPath) {
		t.Fatal("expected shortcut not to exist initially")
	}
	if err := createOrUpdateStartMenuShortcut(context.Background(), lnkPath, dummyExe, tmp, desc); err != nil {
		t.Fatalf("createOrUpdateStartMenuShortcut failed: %v", err)
	}
	if !startMenuShortcutExists(lnkPath) {
		t.Fatal("expected shortcut to exist after creation")
	}

	readScript := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $wsh = New-Object -ComObject WScript.Shell; $sc = $wsh.CreateShortcut($env:SCRCPY_TEST_LNK); Write-Output $sc.TargetPath; Write-Output $sc.WorkingDirectory; Write-Output $sc.Description`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", readScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "SCRCPY_TEST_LNK="+lnkPath)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("verify shortcut failed: %v (%s)", err, out.String())
	}

	lines := strings.FieldsFunc(out.String(), func(r rune) bool { return r == '\r' || r == '\n' })
	if len(lines) < 3 {
		t.Fatalf("unexpected shortcut verify output: %q", out.String())
	}
	if !sameWindowsPath(lines[0], dummyExe) {
		t.Fatalf("TargetPath = %q, want same file as %q", lines[0], dummyExe)
	}
	if !sameWindowsPath(lines[1], tmp) {
		t.Fatalf("WorkingDirectory = %q, want same dir as %q", lines[1], tmp)
	}
	if strings.TrimSpace(lines[2]) != desc {
		t.Fatalf("Description = %q, want %q", lines[2], desc)
	}

	if err := removeStartMenuShortcut(lnkPath); err != nil {
		t.Fatalf("removeStartMenuShortcut failed: %v", err)
	}
	if startMenuShortcutExists(lnkPath) {
		t.Fatal("expected shortcut not to exist after removal")
	}
	if err := removeStartMenuShortcut(lnkPath); err != nil {
		t.Fatalf("idempotent removeStartMenuShortcut failed: %v", err)
	}
}

func sameWindowsPath(got, want string) bool {
	g := filepath.Clean(strings.TrimSpace(got))
	w := filepath.Clean(strings.TrimSpace(want))
	if strings.EqualFold(g, w) {
		return true
	}
	fiG, errG := os.Stat(g)
	fiW, errW := os.Stat(w)
	return errG == nil && errW == nil && os.SameFile(fiG, fiW)
}
