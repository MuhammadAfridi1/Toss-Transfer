package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func downloadsDir() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil {
		return p
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads")
}

func browsers() (out []string) {
	for _, rel := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`} {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			p := filepath.Join(os.Getenv(env), rel)
			if _, err := os.Stat(p); err == nil && filepath.IsAbs(p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func windowProfile(cfgDir, _ string) string { return filepath.Join(cfgDir, "window") }

func openPath(p string) error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", p).Start()
}

func openBluetoothSettings() error { return openPath("ms-settings:bluetooth") }

func pickFolder(start string) (string, error) {
	const script = `Add-Type -AssemblyName System.Windows.Forms
[Console]::OutputEncoding=[Text.Encoding]::UTF8
$o=New-Object Windows.Forms.Form -Property @{TopMost=$true;ShowInTaskbar=$false}
$d=New-Object Windows.Forms.FolderBrowserDialog
$d.Description='Save received files in';$d.SelectedPath=$env:TOSS_DIR
if($d.ShowDialog($o) -eq 'OK'){[Console]::Write($d.SelectedPath)}`
	c := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", script)
	c.Env = append(os.Environ(), "TOSS_DIR="+start)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := c.Output()
	return strings.TrimPrefix(strings.TrimSpace(string(b)), "\ufeff"), err
}

// allowFirewall asks for administrator approval, then replaces any inbound
// rule for this program (a dismissed Windows prompt leaves a blocking one).
func allowFirewall(int) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	const ns = `netsh advfirewall firewall`
	args := fmt.Sprintf(`/c "%s delete rule name=all dir=in program="%s" & %s add rule name="Toss Transfer" dir=in action=allow profile=any program="%s""`, ns, exe, ns, exe)
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
	arg, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	if windows.ShellExecute(0, verb, file, arg, nil, windows.SW_HIDE) != nil {
		return fmt.Errorf("permission was not given")
	}
	return nil
}

func fatal(msg string) {
	t, _ := windows.UTF16PtrFromString(msg)
	c, _ := windows.UTF16PtrFromString("Toss Transfer")
	windows.MessageBox(0, t, c, windows.MB_ICONERROR)
	os.Exit(1)
}
