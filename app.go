package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const version = "1.2.0"

// Transfer directions, routes and states as seen by the UI.
const (
	dirIn  = "in"
	dirOut = "out"

	viaWifi = "wifi"
	viaBT   = "bluetooth"

	stAsking   = "asking"  // incoming, waiting for this user
	stWaiting  = "waiting" // outgoing, waiting for the other side
	stActive   = "active"
	stDone     = "done"
	stFailed   = "failed"
	stDeclined = "declined"
	stCanceled = "canceled"
)

var (
	errCanceled = errors.New("transfer was canceled")
	errDeclined = errors.New("the other person declined")
)

// Config is persisted per user account, never next to the executable, so one
// USB stick can serve many computers without them sharing an identity.
type Config struct {
	Name       string            `json:"name"`
	Dir        string            `json:"dir"`
	AutoAccept bool              `json:"autoAccept"`
	Trusted    map[string]string `json:"trusted"`
	Cert       string            `json:"cert"`
	Key        string            `json:"key"`
}

type Device struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	OS      string `json:"os"`
	Addr    string `json:"addr"`
	Online  bool   `json:"online"`
	Trusted bool   `json:"trusted"`

	port   int
	seen   time.Time
	manual bool
}

type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type fileState uint8

const (
	filePending fileState = iota
	fileBusy
	fileOK
)

// Transfer is one batch of files. Mutable fields other than done and touched
// are guarded by App.mu.
type Transfer struct {
	ID, PeerID, Peer, Via, Dir string

	status    string
	err       string
	files     []File
	state     []fileState
	remaining int
	total     int64
	decision  chan bool
	sender    sender

	done    atomic.Int64
	touched atomic.Int64
	ctx     context.Context
	cancel  context.CancelFunc
}

// sender delivers an outgoing transfer over one kind of link.
type sender interface {
	open(t *Transfer) error // returns once the receiver has accepted
	send(t *Transfer, idx int, f File, r *meter) error
	close(t *Transfer, ok bool)
}

type App struct {
	mu        sync.Mutex
	cfg       Config
	cfgDir    string
	cert      tls.Certificate
	id        string
	devices   map[string]*Device
	transfers []*Transfer // oldest first
	placeMu   sync.Mutex  // serialises the final rename of received files

	peerPort int
	uiKey    string
	uiConns  atomic.Int32
	uiGone   atomic.Int64
	bt       btStatus
	quit     chan struct{}
	quitOnce sync.Once
}

type btStatus struct {
	Available bool   `json:"available"`
	Receiving bool   `json:"receiving"`
	Note      string `json:"note"`
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func newApp(dir string) (*App, error) {
	a := &App{cfgDir: dir, uiKey: randHex(16),
		devices: map[string]*Device{}, quit: make(chan struct{})}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(a.cfgPath()); err == nil {
		// A damaged file is replaced by defaults below.
		_ = json.Unmarshal(b, &a.cfg)
	}
	c := &a.cfg
	if c.Name = cleanLabel(c.Name); c.Name == "" {
		h := os.Getenv("TOSS_NAME") // set by the Android app
		if h == "" {
			h, _ = os.Hostname()
		}
		if c.Name = cleanLabel(h); c.Name == "" {
			c.Name = "My computer"
		}
	}
	if c.Dir == "" {
		c.Dir = filepath.Join(downloadsDir(), "Toss")
	}
	if c.Trusted == nil {
		c.Trusted = map[string]string{}
	}
	cert, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
	if err != nil {
		if c.Cert, c.Key, err = newIdentity(); err != nil {
			return nil, err
		}
		if cert, err = tls.X509KeyPair([]byte(c.Cert), []byte(c.Key)); err != nil {
			return nil, err
		}
	}
	a.cert, a.id = cert, certID(cert.Certificate[0])
	return a, a.saveLocked()
}

func (a *App) cfgPath() string { return filepath.Join(a.cfgDir, "config.json") }

func (a *App) saveLocked() error {
	b, err := json.MarshalIndent(a.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.cfgPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.cfgPath())
}

func newIdentity() (certPEM, keyPEM string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Toss"},
		NotBefore:    time.Now().AddDate(-1, 0, 0), // tolerate wrong clocks
		NotAfter:     time.Now().AddDate(30, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})), nil
}

// certID is a device's identity: the hash of the certificate it proves it owns.
func certID(der []byte) string {
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:])
}

func (a *App) name() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Name
}

func (a *App) stop() { a.quitOnce.Do(func() { close(a.quit) }) }

// ---- transfers ----

func (a *App) newTransfer(dir, via, peerID, peer, status string, files []File) *Transfer {
	t := &Transfer{ID: randHex(16), PeerID: peerID, Peer: peer, Via: via, Dir: dir, status: status,
		files: files, state: make([]fileState, len(files)), remaining: len(files),
		decision: make(chan bool, 1)}
	for _, f := range files {
		t.total += f.Size
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	t.touch()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.transfers = append(a.transfers, t)
	// Keep the history bounded; only finished entries are dropped.
	for i := 0; len(a.transfers) > 100 && i < len(a.transfers); {
		if old := a.transfers[i]; finished(old.status) {
			a.dropLocked(i)
		} else {
			i++
		}
	}
	return t
}

func (a *App) dropLocked(i int) {
	a.transfers[i].cancel()
	a.transfers = slices.Delete(a.transfers, i, i+1)
}

func finished(s string) bool {
	return s == stDone || s == stFailed || s == stDeclined || s == stCanceled
}

func (t *Transfer) touch() { t.touched.Store(time.Now().UnixNano()) }

func (a *App) find(id string) *Transfer {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.transfers {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (a *App) status(t *Transfer) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return t.status
}

// setStatus moves an unfinished transfer to a new state.
func (a *App) setStatus(t *Transfer, s string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if finished(t.status) {
		return false
	}
	t.touch()
	t.status = s
	return true
}

// finish ends a transfer exactly once and releases whatever it was using.
func (a *App) finish(t *Transfer, status string, err error) {
	a.mu.Lock()
	if finished(t.status) {
		a.mu.Unlock()
		return
	}
	t.status = status
	if err != nil {
		t.err = err.Error()
	}
	s := t.sender
	a.mu.Unlock()
	t.cancel()
	if s != nil {
		go s.close(t, status == stDone)
	}
}

// fail maps an error to the right final state.
func (a *App) fail(t *Transfer, err error) {
	switch {
	case t.ctx.Err() != nil || errors.Is(err, errCanceled):
		a.finish(t, stCanceled, nil)
	case errors.Is(err, errDeclined):
		a.finish(t, stDeclined, nil)
	default:
		a.finish(t, stFailed, err)
	}
}

// claim reserves one file of an active transfer for exactly one request.
func (a *App) claim(t *Transfer, idx int) (File, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t.status != stActive {
		return File{}, errCanceled
	}
	if idx < 0 || idx >= len(t.files) || t.state[idx] != filePending {
		return File{}, errors.New("unexpected file")
	}
	t.state[idx] = fileBusy
	return t.files[idx], nil
}

// fileDone records a delivered file and reports whether it was the last one.
func (a *App) fileDone(t *Transfer, idx int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t.state[idx] != fileBusy {
		return false
	}
	t.state[idx] = fileOK
	t.remaining--
	return t.remaining == 0
}

// ask waits until the user answers an incoming request.
func (a *App) ask(ctx context.Context, t *Transfer, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case ok := <-t.decision:
		if ok && a.setStatus(t, stActive) {
			return nil
		}
		a.finish(t, stDeclined, nil)
		return errDeclined
	case <-timer.C:
		a.finish(t, stFailed, errors.New("no one answered in time"))
		return errDeclined
	case <-ctx.Done():
		a.finish(t, stFailed, errors.New("the sender gave up"))
		return errCanceled
	case <-t.ctx.Done():
		return errDeclined
	case <-a.quit:
		return errDeclined
	}
}

// ---- devices ----

func (a *App) device(id string) (Device, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d := a.devices[id]; d != nil {
		return *d, true
	}
	return Device{}, false
}

// housekeeping expires silent devices and transfers whose sender vanished.
func (a *App) housekeeping() {
	for range time.Tick(2 * time.Second) {
		now := time.Now()
		var stalled []*Transfer
		a.mu.Lock()
		for id, d := range a.devices {
			if d.Kind != viaWifi || now.Sub(d.seen) <= 15*time.Second {
				continue
			}
			if d.manual {
				d.Online = false
			} else {
				delete(a.devices, id)
			}
		}
		for _, t := range a.transfers {
			if t.Dir == dirIn && t.status == stActive && now.UnixNano()-t.touched.Load() > int64(90*time.Second) {
				stalled = append(stalled, t)
			}
		}
		a.mu.Unlock()
		for _, t := range stalled {
			a.finish(t, stFailed, errors.New("the sender stopped responding"))
		}
	}
}

// receiving reports whether incoming data is currently arriving.
func (a *App) receiving() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.ContainsFunc(a.transfers, func(t *Transfer) bool {
		return t.Dir == dirIn && t.status == stActive
	})
}

func (a *App) shutdown() {
	a.mu.Lock()
	ts := slices.Clone(a.transfers)
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range ts {
		a.mu.Lock()
		live, s := !finished(t.status), t.sender
		if live {
			t.status = stCanceled
		}
		a.mu.Unlock()
		t.cancel()
		if live && s != nil {
			wg.Go(func() { s.close(t, false) })
		}
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	time.Sleep(300 * time.Millisecond) // let receivers delete their partial files
}

// cleanLabel makes a remote-supplied name safe and short enough to display.
func cleanLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return strings.TrimSpace(s)
}

// onAndroid is set when the Android app runs this program as its engine.
var onAndroid = os.Getenv("TOSS_ANDROID") != ""

func osName() string {
	if runtime.GOOS == "windows" {
		return "Windows"
	}
	if onAndroid {
		return "Android"
	}
	if runtime.GOOS == "darwin" {
		return "macOS"
	}
	return "Linux"
}
