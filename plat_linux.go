package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func downloadsDir() string {
	if p := os.Getenv("TOSS_DOWNLOADS"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	if b, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil {
		if p := strings.TrimSpace(string(b)); filepath.IsAbs(p) && filepath.Clean(p) != filepath.Clean(home) {
			return p
		}
	}
	return filepath.Join(home, "Downloads")
}

func browsers() (out []string) {
	for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser", "vivaldi"} {
		if p, err := exec.LookPath(n); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// windowProfile avoids hidden folders for Snap browsers, which cannot open them.
func windowProfile(cfgDir, browser string) string {
	home, _ := os.UserHomeDir()
	if snap := filepath.Join(home, "snap", "chromium"); strings.Contains(browser, "chromium") {
		if _, err := os.Stat(snap); err == nil {
			return filepath.Join(snap, "common", "toss")
		}
	}
	return filepath.Join(cfgDir, "window")
}

func start(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func openPath(p string) error {
	if start("xdg-open", p) != nil {
		return errors.New("could not open it. Install xdg-utils")
	}
	return nil
}

func openBluetoothSettings() error {
	for _, c := range [][]string{{"gnome-control-center", "bluetooth"}, {"systemsettings", "kcm_bluetooth"}, {"blueman-manager"}, {"cinnamon-settings", "bluetooth"}} {
		if start(c[0], c[1:]...) == nil {
			return nil
		}
	}
	return errors.New("open your system's Bluetooth settings to pair a device")
}

func pickFolder(dir string) (string, error) {
	var c *exec.Cmd
	if p, err := exec.LookPath("zenity"); err == nil {
		c = exec.Command(p, "--file-selection", "--directory", "--filename="+dir+"/")
	} else if p, err := exec.LookPath("kdialog"); err == nil {
		c = exec.Command(p, "--getexistingdirectory", dir)
	} else {
		return "", errors.New("type the folder path instead")
	}
	b, _ := c.Output() // a non-zero exit just means the user closed the dialog
	return strings.TrimSuffix(string(b), "\n"), nil
}

func allowFirewall(port int) error {
	script := fmt.Sprintf(`if command -v ufw >/dev/null; then ufw allow %[1]d/tcp && ufw allow %[2]d/udp
elif command -v firewall-cmd >/dev/null; then firewall-cmd --permanent --add-port=%[1]d/tcp --add-port=%[2]d/udp && firewall-cmd --reload; fi`, port, basePort)
	if out, err := exec.Command("pkexec", "sh", "-c", script).CombinedOutput(); err != nil {
		return fmt.Errorf("the firewall was not changed %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "Toss:", msg)
	os.Exit(1)
}
