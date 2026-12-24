package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed web/index.html
var indexHTML []byte

//go:embed web/icon.png
var iconPNG []byte

var quietLog = log.New(io.Discard, "", 0)

// serveUI exposes the control API on the loopback interface only. Every API
// call needs the random per-launch key, which keeps out websites and other users.
func (a *App) serveUI() (string, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-a.quit:
			io.WriteString(w, pingClosing)
		default:
			io.WriteString(w, pingRunning)
		}
	})
	api.HandleFunc("GET /api/events", a.uiEvents)
	api.HandleFunc("POST /api/send", a.uiSend)
	api.HandleFunc("PUT /api/send/{id}/{idx}", a.uiSendFile)
	api.HandleFunc("POST /api/transfer/{id}/{action}", a.uiAction)
	api.HandleFunc("POST /api/clear", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.transfers = slices.DeleteFunc(a.transfers, func(t *Transfer) bool { return finished(t.status) })
	})
	api.HandleFunc("POST /api/add", a.uiAdd)
	api.HandleFunc("POST /api/settings", a.uiSettings)
	api.HandleFunc("POST /api/untrust/{id}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.cfg.Trusted, r.PathValue("id"))
		reply(w, a.saveLocked())
	})
	api.HandleFunc("POST /api/open/{what}", a.uiOpen)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconPNG)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Toss-Key")
		if key == "" {
			key = r.URL.Query().Get("k") // EventSource cannot send headers
		}
		if subtle.ConstantTimeCompare([]byte(key), []byte(a.uiKey)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		api.ServeHTTP(w, r)
	})
	go (&http.Server{Handler: mux, ReadHeaderTimeout: 15 * time.Second, ErrorLog: quietLog}).Serve(l)
	return fmt.Sprintf("http://%s/?k=%s", l.Addr(), a.uiKey), nil
}

func reply(w http.ResponseWriter, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type transferView struct {
	ID     string `json:"id"`
	Dir    string `json:"dir"`
	Via    string `json:"via"`
	Peer   string `json:"peer"`
	Status string `json:"status"`
	Err    string `json:"err"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Total  int64  `json:"total"`
	Done   int64  `json:"done"`
}

func (a *App) snapshot() []byte {
	ips := lanIPs()
	a.mu.Lock()
	defer a.mu.Unlock()
	devs := make([]Device, 0, len(a.devices))
	for _, d := range a.devices {
		v := *d
		_, v.Trusted = a.cfg.Trusted[d.ID]
		devs = append(devs, v)
	}
	slices.SortFunc(devs, func(x, y Device) int {
		if c := strings.Compare(y.Kind, x.Kind); c != 0 { // Wi-Fi before Bluetooth
			return c
		}
		if c := strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	ts := make([]transferView, 0, len(a.transfers))
	for _, t := range slices.Backward(a.transfers) {
		v := transferView{ID: t.ID, Dir: t.Dir, Via: t.Via, Peer: t.Peer, Status: t.status, Err: t.err,
			Count: len(t.files), Total: t.total, Done: t.done.Load()}
		if len(t.files) > 0 {
			v.Name = t.files[0].Name
		}
		ts = append(ts, v)
	}
	port := ""
	if a.peerPort != basePort {
		port = ":" + strconv.Itoa(a.peerPort)
	}
	for i := range ips {
		ips[i] += port
	}
	b, _ := json.Marshal(map[string]any{
		"name": a.cfg.Name, "os": osName(), "version": version, "ips": ips, "dir": a.cfg.Dir,
		"autoAccept": a.cfg.AutoAccept, "trusted": a.cfg.Trusted, "bt": a.bt, "devices": devs, "transfers": ts})
	return b
}

func (a *App) uiEvents(w http.ResponseWriter, r *http.Request) {
	a.uiConns.Add(1)
	defer func() {
		a.uiGone.Store(time.Now().UnixNano())
		a.uiConns.Add(-1)
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	var last []byte
	for {
		if s := a.snapshot(); !bytes.Equal(s, last) {
			last = s
			if _, err := fmt.Fprintf(w, "data: %s\n\n", s); err != nil || rc.Flush() != nil {
				return
			}
		}
		select {
		case <-tick.C:
		case <-r.Context().Done():
			return
		case <-a.quit:
			return
		}
	}
}

func (a *App) uiSend(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Device string `json:"device"`
		Files  []File `json:"files"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxOffer)).Decode(&q); err != nil {
		reply(w, errors.New("invalid request"))
		return
	}
	d, ok := a.device(q.Device)
	if !ok {
		reply(w, errors.New("that device is no longer available"))
		return
	}
	if err := checkFiles(q.Files); err != nil {
		reply(w, err)
		return
	}
	t := a.newTransfer(dirOut, d.Kind, d.ID, d.Name, stWaiting, q.Files)
	var s sender
	if d.Kind == viaBT {
		s = &btSender{addr: d.Addr}
	} else {
		s = a.newWifiSender(d)
	}
	a.mu.Lock()
	t.sender = s
	a.mu.Unlock()
	go func() {
		if err := s.open(t); err != nil {
			a.fail(t, err)
		} else if !a.setStatus(t, stActive) {
			s.close(t, false) // canceled while the other side was accepting
		}
	}()
	writeJSON(w, map[string]string{"id": t.ID})
}

// uiSendFile pipes a file from the app window straight to the other device.
func (a *App) uiSendFile(w http.ResponseWriter, r *http.Request) {
	t := a.find(r.PathValue("id"))
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if t == nil || err != nil || t.Dir != dirOut {
		http.Error(w, "unknown transfer", http.StatusNotFound)
		return
	}
	f, err := a.claim(t, idx)
	if err != nil {
		reply(w, err)
		return
	}
	if r.ContentLength != f.Size {
		err = errors.New("a file changed after it was selected")
	} else {
		rc := http.NewResponseController(w)
		defer context.AfterFunc(t.ctx, func() { rc.SetReadDeadline(time.Now()) })()
		err = t.sender.send(t, idx, f, &meter{r: r.Body, t: t})
	}
	if err != nil {
		a.fail(t, err)
		reply(w, err)
		return
	}
	if a.fileDone(t, idx) {
		a.finish(t, stDone, nil)
	}
	reply(w, nil)
}

func (a *App) uiAction(w http.ResponseWriter, r *http.Request) {
	t := a.find(r.PathValue("id"))
	if t == nil {
		reply(w, errors.New("unknown transfer"))
		return
	}
	switch act := r.PathValue("action"); act {
	case "accept", "trust", "decline":
		if act == "trust" && t.Via == viaWifi && t.Dir == dirIn {
			a.mu.Lock()
			a.cfg.Trusted[t.PeerID] = t.Peer
			err := a.saveLocked()
			a.mu.Unlock()
			if err != nil {
				reply(w, err)
				return
			}
		}
		select {
		case t.decision <- act != "decline":
		default:
		}
	case "cancel":
		a.finish(t, stCanceled, nil)
	case "fail": // the window could not read a file
		a.finish(t, stFailed, errors.New("a file could not be read"))
	default:
		http.NotFound(w, r)
		return
	}
	reply(w, nil)
}

func (a *App) uiAdd(w http.ResponseWriter, r *http.Request) {
	var q struct{ Addr string }
	json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&q)
	addr := strings.TrimSpace(q.Addr)
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, strconv.Itoa(basePort))
	}
	if host, _, _ := net.SplitHostPort(addr); net.ParseIP(host).To4() == nil {
		reply(w, errors.New("enter an address like 192.168.1.20"))
		return
	}
	_, err := a.probe(addr, "")
	reply(w, err)
}

func (a *App) uiSettings(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Name, Dir  string
		AutoAccept bool
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&q); err != nil {
		reply(w, err)
		return
	}
	q.Name, q.Dir = cleanLabel(q.Name), strings.TrimSpace(q.Dir)
	if q.Name == "" {
		reply(w, errors.New("enter a name for this computer"))
		return
	}
	if !filepath.IsAbs(q.Dir) {
		reply(w, errors.New("enter the full path of a folder"))
		return
	}
	if err := os.MkdirAll(q.Dir, 0o755); err != nil {
		reply(w, errors.New("that folder cannot be used"))
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Name, a.cfg.Dir, a.cfg.AutoAccept = q.Name, filepath.Clean(q.Dir), q.AutoAccept
	reply(w, a.saveLocked())
}

func (a *App) uiOpen(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	dir := a.cfg.Dir
	a.mu.Unlock()
	switch r.PathValue("what") {
	case "folder":
		if err := os.MkdirAll(dir, 0o755); err != nil {
			reply(w, err)
			return
		}
		reply(w, openPath(dir))
	case "browse":
		p, err := pickFolder(dir)
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]string{"dir": p})
	case "github":
		reply(w, openPath("https://github.com/MuhammadAfridi1"))
	case "bluetooth":
		reply(w, openBluetoothSettings())
	case "firewall":
		reply(w, allowFirewall(a.peerPort))
	default:
		http.NotFound(w, r)
	}
}
