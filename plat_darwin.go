package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func downloadsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

// browsers is empty: the Mac app has its own window, and the default browser
// is the only fallback.
func browsers() []string { return nil }

func windowProfile(cfgDir, _ string) string { return cfgDir }

func openPath(p string) error { return exec.Command("/usr/bin/open", p).Run() }

func openBluetoothSettings() error { return errNoBT }

func pickFolder(dir string) (string, error) {
	const script = `on run argv
tell current application to activate
return POSIX path of (choose folder with prompt "Save received files in" default location (POSIX file (item 1 of argv)))
end run`
	os.MkdirAll(dir, 0o755)
	b, _ := exec.Command("/usr/bin/osascript", "-e", script, dir).Output() // fails when the user cancels
	return strings.TrimSuffix(string(b), "\n"), nil
}

func allowFirewall(int) error {
	return openPath("x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork")
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "Toss:", msg)
	exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e", `display alert "Toss Transfer" message (item 1 of argv)`, "-e", "end run", msg).Run()
	os.Exit(1)
}
