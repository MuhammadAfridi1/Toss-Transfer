package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testApp(t *testing.T) (*App, string) {
	t.Helper()
	a, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Dir = t.TempDir()
	if err := a.servePeers(); err != nil {
		t.Fatal(err)
	}
	ui, err := a.serveUI()
	if err != nil {
		t.Fatal(err)
	}
	return a, strings.Split(ui, "/?")[0]
}

func call(t *testing.T, a *App, method, u string, body io.Reader) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, u, body)
	req.Header.Set("X-Toss-Key", a.uiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}

func lastT(a *App) *Transfer {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.transfers) == 0 {
		return nil
	}
	return a.transfers[len(a.transfers)-1]
}

func link(t *testing.T, a, b *App) {
	t.Helper()
	if _, err := a.probe(fmt.Sprintf("127.0.0.1:%d", b.peerPort), ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.device(a.id); !ok {
		t.Fatal("the other side did not learn about us")
	}
}

func startSend(t *testing.T, a *App, ui, dev string, files []File) *Transfer {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"device": dev, "files": files})
	code, out := call(t, a, "POST", ui+"/api/send", bytes.NewReader(b))
	if code != 200 {
		t.Fatal(code, out)
	}
	var v struct{ ID string }
	json.Unmarshal([]byte(out), &v)
	return a.find(v.ID)
}

func TestWifiTransfer(t *testing.T) {
	a, ui := testApp(t)
	b, bui := testApp(t)
	link(t, a, b)
	data := make([]byte, 5<<20+17)
	rand.Read(data)
	files := []File{{"Trip/päth/a.bin", int64(len(data))}, {"empty.txt", 0}, {"../../evil.txt", 3}}
	bodies := [][]byte{data, nil, []byte("abc")}
	for round := range 2 { // the second round must not overwrite the first
		s := startSend(t, a, ui, b.id, files)
		if round == 0 {
			waitFor(t, "ask", func() bool { r := lastT(b); return r != nil && b.status(r) == stAsking })
			if code, m := call(t, b, "POST", bui+"/api/transfer/"+lastT(b).ID+"/trust", nil); code != 204 {
				t.Fatal(code, m)
			}
		}
		waitFor(t, "active", func() bool { return a.status(s) == stActive })
		for i, d := range bodies {
			if code, m := call(t, a, "PUT", fmt.Sprintf("%s/api/send/%s/%d", ui, s.ID, i), bytes.NewReader(d)); code != 204 {
				t.Fatal(i, code, m)
			}
		}
		if a.status(s) != stDone || b.status(lastT(b)) != stDone {
			t.Fatal("not done", a.status(s), b.status(lastT(b)))
		}
	}
	for name, want := range map[string][]byte{"Trip/päth/a.bin": data, "Trip/päth/a (2).bin": data, "empty.txt": {}, "empty (2).txt": {}, "evil.txt": []byte("abc")} {
		got, err := os.ReadFile(filepath.Join(b.cfg.Dir, name))
		if name == "evil.txt" && err != nil { // ".." is reduced to nothing, never followed
			t.Fatal(err)
		}
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(name, err, len(got))
		}
	}
}

func TestDecline(t *testing.T) {
	a, ui := testApp(t)
	b, bui := testApp(t)
	link(t, a, b)
	s := startSend(t, a, ui, b.id, []File{{"x", 1}})
	waitFor(t, "ask", func() bool { return lastT(b) != nil })
	call(t, b, "POST", bui+"/api/transfer/"+lastT(b).ID+"/decline", nil)
	waitFor(t, "declined", func() bool { return a.status(s) == stDeclined && b.status(lastT(b)) == stDeclined })
}

// Either side can cancel mid-file; both must notice and no partial file remain.
func TestCancel(t *testing.T) {
	for _, who := range []string{"sender", "receiver"} {
		t.Run(who, func(t *testing.T) {
			a, ui := testApp(t)
			b, bui := testApp(t)
			b.cfg.AutoAccept = true
			link(t, a, b)
			s := startSend(t, a, ui, b.id, []File{{"x", 10 << 20}, {"y", 1}})
			waitFor(t, "active", func() bool { return a.status(s) == stActive })
			pr, pw := io.Pipe()
			defer pw.Close()
			go func() {
				req, _ := http.NewRequest("PUT", ui+"/api/send/"+s.ID+"/0", pr)
				req.ContentLength = 10 << 20
				req.Header.Set("X-Toss-Key", a.uiKey)
				if r, err := http.DefaultClient.Do(req); err == nil {
					r.Body.Close()
				}
			}()
			go pw.Write(make([]byte, 2<<20))
			r := lastT(b)
			waitFor(t, "data", func() bool { return r.done.Load() > 0 })
			if who == "sender" {
				call(t, a, "POST", ui+"/api/transfer/"+s.ID+"/cancel", nil)
			} else {
				call(t, b, "POST", bui+"/api/transfer/"+r.ID+"/cancel", nil)
			}
			waitFor(t, "both ended", func() bool { return finished(a.status(s)) && finished(b.status(r)) })
			waitFor(t, "cleanup", func() bool { l, _ := os.ReadDir(b.cfg.Dir); return len(l) == 0 })
		})
	}
}

func TestSecurity(t *testing.T) {
	a, ui := testApp(t)
	b, _ := testApp(t)
	if r, err := http.Get(ui + "/api/events"); err != nil || r.StatusCode != 403 {
		t.Fatal("API reachable without key")
	}
	if _, err := a.probe(fmt.Sprintf("127.0.0.1:%d", b.peerPort), strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted a device with the wrong identity")
	}
}

func TestParseAddrs(t *testing.T) {
	got := parseAddrs("wlan0 192.168.43.7/20,rmnet0 10.1.2.3/30,lo 127.0.0.1/8,bad")
	if len(got) != 2 || got[0].virtual || got[0].broadcast.String() != "192.168.47.255" || !got[1].virtual {
		t.Fatal(got)
	}
	if parseAddrs("") != nil {
		t.Fatal("expected nothing")
	}
}

func TestPing(t *testing.T) {
	a, ui := testApp(t)
	u := ui + "/?k=" + a.uiKey
	if s := ping(u); s != pingRunning {
		t.Fatal(s)
	}
	a.stop()
	if s := ping(u); s != pingClosing {
		t.Fatal(s)
	}
	if s := ping(ui + "/?k=wrong"); s != "" {
		t.Fatal(s)
	}
}

func TestSafeRel(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/passwd": "etc/passwd", `..\..\Windows\x.dll`: "Windows/x.dll", "/abs": "abs", "C:/x": "C_/x",
		"con.txt": "_con.txt", "a:b?.txt": "a_b_.txt", "dot. ": "dot", "...": "file", "": "file", "a//b": "a/b", "é/ü.txt": "é/ü.txt",
	} {
		if got := safeRel(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	if got := safeRel(strings.Repeat("é", 300) + ".jpeg"); len(got) > 200 || !strings.HasSuffix(got, "é.jpeg") {
		t.Error(got)
	}
}

func TestBluetoothProtocol(t *testing.T) {
	a, _ := testApp(t)
	b, _ := testApp(t)
	b.cfg.AutoAccept = true
	c1, c2 := net.Pipe()
	ended := make(chan struct{})
	go func() { b.btSession(c2, "AA:BB:CC:DD:EE:FF"); close(ended) }()
	data := make([]byte, 300_001)
	rand.Read(data)
	files := []File{{"dir/ünï.bin", int64(len(data))}, {"empty", 0}}
	s := a.newTransfer(dirOut, viaBT, "x", "x", stActive, files)
	bs := &btSender{}
	if err := bs.handshake(s, c1); err != nil {
		t.Fatal(err)
	}
	for i, d := range [][]byte{data, nil} {
		if err := bs.send(s, i, files[i], &meter{r: bytes.NewReader(d), t: s}); err != nil {
			t.Fatal(err)
		}
	}
	go bs.close(s, true)
	waitFor(t, "session end", func() bool { return b.status(lastT(b)) == stDone })
	<-ended
	if got, _ := os.ReadFile(filepath.Join(b.cfg.Dir, "ünï.bin")); !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	if _, err := os.Stat(filepath.Join(b.cfg.Dir, "empty")); err != nil {
		t.Fatal(err)
	}
}

func FuzzHeaders(f *testing.F) {
	f.Add(hdrBytes(hdrName, encodeName("x")))
	f.Fuzz(func(t *testing.T, b []byte) { (&putReader{}).feed(opPut, b) })
}

func BenchmarkWifi(b *testing.B) {
	mk := func() *App {
		a, err := newApp(b.TempDir())
		if err != nil {
			b.Fatal(err)
		}
		a.cfg.Dir, a.cfg.AutoAccept = b.TempDir(), true
		a.servePeers()
		return a
	}
	x, y := mk(), mk()
	x.probe(fmt.Sprintf("127.0.0.1:%d", y.peerPort), "")
	d, _ := x.device(y.id)
	const n = 512 << 20
	b.SetBytes(n)
	for b.Loop() {
		s := x.newWifiSender(d)
		t := x.newTransfer(dirOut, viaWifi, d.ID, d.Name, stWaiting, []File{{"big", n}})
		if err := s.open(t); err != nil {
			b.Fatal(err)
		}
		if err := s.send(t, 0, t.files[0], &meter{r: io.LimitReader(zeros{}, n), t: t}); err != nil {
			b.Fatal(err)
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }
