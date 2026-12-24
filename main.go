// Toss sends files between computers over Wi-Fi/LAN and Bluetooth.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := flag.String("config", filepath.Join(base, "Toss"), "settings folder")
	headless := flag.Bool("headless", false, "do not open a window; print its address")
	flag.Parse()

	inst := filepath.Join(*dir, "instance")
	for range 60 {
		u, err := os.ReadFile(inst)
		state := ""
		if err == nil {
			state = ping(string(u))
		}
		if state == "" {
			break
		}
		// Android ends an old engine by itself, so there it is always replaced.
		if state == pingRunning && !onAndroid {
			if *headless {
				fmt.Println(string(u))
			} else {
				openWindow(*dir, string(u)) // already running: just show it
			}
			return
		}
		time.Sleep(200 * time.Millisecond) // let the previous one finish closing
	}
	a, err := newApp(*dir)
	if err != nil {
		fatal("Settings could not be saved: " + err.Error())
	}
	if err := a.servePeers(); err != nil {
		fatal("The network could not be used: " + err.Error())
	}
	ui, err := a.serveUI()
	if err != nil {
		fatal("The app window could not be started: " + err.Error())
	}
	os.WriteFile(inst, []byte(ui), 0o600)
	defer os.Remove(inst)

	go a.discover()
	if onAndroid { // Android shares over Bluetooth itself
		go a.followApp(os.Stdin)
	} else {
		go a.bluetooth()
	}
	go a.housekeeping()

	if _, err := os.Stat(filepath.Join(*dir, "use-browser")); hasNativeWindow && !*headless && err != nil {
		go func() { // the window occupies the main thread
			a.waitForQuit()
			os.Remove(inst)
			os.Exit(0)
		}()
		if err := runNativeWindow(a, ui); err != nil {
			fatal("The app window could not be started: " + err.Error())
		}
		return
	}
	if *headless {
		fmt.Println(ui)
	} else {
		if err := openWindow(*dir, ui); err != nil {
			fatal("No web browser was found to show the app window.")
		}
		go a.quitWithWindow()
	}
	a.waitForQuit()
}

// waitForQuit blocks until the app should end and winds down open transfers.
func (a *App) waitForQuit() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
		a.stop()
	case <-a.quit:
	}
	a.shutdown()
}

const (
	pingRunning = "toss"
	pingClosing = "closing"
)

// ping asks the app at ui for its state; the result is empty if none answers.
func ping(ui string) string {
	u, err := url.Parse(ui)
	if err != nil || u.Hostname() != "127.0.0.1" {
		return ""
	}
	u.Path = "/api/ping"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16))
	if s := string(b); s == pingRunning || s == pingClosing {
		return s
	}
	return ""
}

// openWindow shows the UI in a plain app window, or in a normal browser tab
// when no Chromium-based browser is installed.
func openWindow(cfgDir, ui string) error {
	for _, b := range browsers() {
		c := exec.Command(b, "--app="+ui, "--user-data-dir="+windowProfile(cfgDir, b), "--window-size=980,720",
			"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-background-mode",
			"--autoplay-policy=no-user-gesture-required", "--class=Toss")
		if c.Start() == nil {
			go c.Wait()
			return nil
		}
	}
	return openPath(ui)
}

// quitWithWindow ends the app once its window is closed, but lets files that
// are still arriving finish first.
func (a *App) quitWithWindow() {
	a.uiGone.Store(time.Now().Add(60 * time.Second).UnixNano()) // slow first start
	for range time.Tick(time.Second) {
		if a.uiConns.Load() == 0 && time.Now().UnixNano()-a.uiGone.Load() > int64(5*time.Second) && !a.receiving() {
			a.stop()
			return
		}
	}
}
