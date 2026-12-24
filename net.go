package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	basePort   = 27800 // UDP discovery and TCP transfers
	maxFiles   = 200_000
	maxOffer   = 64 << 20
	answerTime = 2 * time.Minute
)

var virtualNIC = []string{"vethernet", "vmware", "vmnet", "virtualbox", "vboxnet", "docker", "br-", "veth", "virbr", "tailscale", "zerotier", "tun", "tap", "rmnet", "ccmni", "wsl", "bluetooth", "loopback"}

type ifaceAddr struct {
	ip        net.IP
	broadcast net.IP
	virtual   bool
}

// androidAddrs holds "name address/prefix" entries supplied by the Android app,
// because Android does not let programs list network interfaces themselves.
var androidAddrs atomic.Value

// followApp reads one line of addresses at a time and ends with the app.
func (a *App) followApp(r io.Reader) {
	for sc := bufio.NewScanner(r); sc.Scan(); {
		androidAddrs.Store(sc.Text())
	}
	a.stop()
}

func parseAddrs(line string) (out []ifaceAddr) {
	for _, e := range strings.Split(line, ",") {
		name, cidr, _ := strings.Cut(e, " ")
		if ip, n, err := net.ParseCIDR(cidr); err == nil {
			out = appendAddr(out, name, &net.IPNet{IP: ip, Mask: n.Mask})
		}
	}
	return out
}

func appendAddr(out []ifaceAddr, nic string, n *net.IPNet) []ifaceAddr {
	ip := n.IP.To4()
	if ip == nil || ip.IsLinkLocalUnicast() || ip.IsLoopback() {
		return out
	}
	bc := make(net.IP, 4)
	for k := range bc {
		bc[k] = ip[k] | ^n.Mask[len(n.Mask)-4+k]
	}
	lower := strings.ToLower(nic)
	return append(out, ifaceAddr{ip, bc, slices.ContainsFunc(virtualNIC, func(v string) bool { return strings.Contains(lower, v) })})
}

func localAddrs() (out []ifaceAddr) {
	if onAndroid {
		s, _ := androidAddrs.Load().(string)
		return parseAddrs(s)
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok {
				out = appendAddr(out, i.Name, n)
			}
		}
	}
	return out
}

// lanIPs lists the addresses other devices could reach, most likely one first.
func lanIPs() []string {
	real, virt := []string{}, []string{} // never nil: the UI expects a list
	for _, x := range localAddrs() {
		if x.virtual {
			virt = append(virt, x.ip.String())
		} else {
			real = append(real, x.ip.String())
		}
	}
	if len(real) == 0 {
		real = virt
	}
	// Connecting a UDP socket sends nothing; it only reveals the default route.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		def := c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
		if i := slices.Index(real, def); i > 0 {
			real = slices.Insert(slices.Delete(real, i, i+1), 0, def)
		}
	}
	return real
}

// ---- discovery ----

type beacon struct {
	App   string `json:"app"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	OS    string `json:"os"`
	Port  int    `json:"port"`
	Reply bool   `json:"reply,omitempty"`
	Bye   bool   `json:"bye,omitempty"`
}

func (a *App) beacon() beacon {
	return beacon{App: "toss1", ID: a.id, Name: a.name(), OS: osName(), Port: a.peerPort}
}

func (a *App) discover() {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: basePort})
	if err != nil {
		// Another program owns the port: still announce, so others can find us.
		if conn, err = net.ListenUDP("udp4", nil); err != nil {
			return
		}
	}
	shout := func(b beacon) {
		msg, _ := json.Marshal(b)
		conn.WriteToUDP(msg, &net.UDPAddr{IP: net.IPv4bcast, Port: basePort})
		for _, x := range localAddrs() {
			conn.WriteToUDP(msg, &net.UDPAddr{IP: x.broadcast, Port: basePort})
		}
	}
	go func() {
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		for {
			shout(a.beacon())
			go a.probeManual()
			select {
			case <-tick.C:
			case <-a.quit:
				b := a.beacon()
				b.Bye = true
				shout(b)
				return
			}
		}
	}()
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond) // Windows reports ICMP errors here
			continue
		}
		var b beacon
		if json.Unmarshal(buf[:n], &b) != nil || b.App != "toss1" {
			continue
		}
		if b.Bye {
			a.mu.Lock()
			if d := a.devices[b.ID]; d != nil && d.Addr == from.IP.String() {
				delete(a.devices, b.ID)
			}
			a.mu.Unlock()
			continue
		}
		if a.sawPeer(b, from.IP.String(), false) && !b.Reply {
			r := a.beacon()
			r.Reply = true
			msg, _ := json.Marshal(r)
			conn.WriteToUDP(msg, from)
		}
	}
}

func validID(id string) bool {
	return len(id) == 64 && strings.Trim(id, "0123456789abcdef") == ""
}

func (a *App) sawPeer(b beacon, ip string, manual bool) bool {
	if !validID(b.ID) || b.ID == a.id || b.Port < 1 || b.Port > 65535 {
		return false
	}
	name := cleanLabel(b.Name)
	if name == "" {
		name = ip
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	d := a.devices[b.ID]
	if d == nil {
		if len(a.devices) > 500 {
			return false
		}
		d = &Device{ID: b.ID, Kind: viaWifi}
		a.devices[b.ID] = d
	}
	// Prefer a stable address when a peer is reachable through several networks.
	if d.Addr == "" || !d.Online || d.Addr == ip || time.Since(d.seen) > 7*time.Second {
		d.Addr, d.port, d.seen = ip, b.Port, time.Now()
	}
	d.Name, d.OS, d.Online = name, cleanLabel(b.OS), true
	d.manual = d.manual || manual
	return true
}

func (a *App) probeManual() {
	a.mu.Lock()
	var list []Device
	for _, d := range a.devices {
		if d.manual {
			list = append(list, *d)
		}
	}
	a.mu.Unlock()
	for _, d := range list {
		go a.probe(net.JoinHostPort(d.Addr, strconv.Itoa(d.port)), d.ID)
	}
}

// probe contacts a peer directly, for networks that block broadcasts.
func (a *App) probe(hostport, wantID string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var gotID string
	c := a.peerClient(wantID, &gotID)
	defer c.CloseIdleConnections()
	me, _ := json.Marshal(a.beacon())
	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+hostport+"/peer/hello", bytes.NewReader(me))
	if err != nil {
		return "", errors.New("that address is not valid")
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", errors.New("no Toss Transfer app answered at that address")
	}
	defer resp.Body.Close()
	var b beacon
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&b) != nil || b.App != "toss1" || b.ID != gotID {
		return "", errors.New("no Toss Transfer app answered at that address")
	}
	if b.ID == a.id {
		return "", errors.New("that is this computer")
	}
	host, port, _ := net.SplitHostPort(hostport)
	b.Port, _ = strconv.Atoi(port)
	if !a.sawPeer(b, host, true) {
		return "", errors.New("that device could not be added")
	}
	return b.ID, nil
}

// ---- receiving from another computer ----

// peerClient talks only to the device whose certificate hash is wantID. With
// an empty wantID any device is accepted and its identity stored in got.
func (a *App) peerClient(wantID string, got *string) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 6 * time.Second, KeepAlive: 15 * time.Second}).DialContext,
			TLSHandshakeTimeout: 8 * time.Second,
			MaxIdleConnsPerHost: 8,
			WriteBufferSize:     256 << 10,
			TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
			TLSClientConfig: &tls.Config{
				MinVersion:   tls.VersionTLS13,
				Certificates: []tls.Certificate{a.cert},
				// There is no authority on a LAN; the pinned hash below replaces it.
				InsecureSkipVerify: true,
				VerifyConnection: func(cs tls.ConnectionState) error {
					id := certID(cs.PeerCertificates[0].Raw)
					if got != nil {
						*got = id
					}
					if wantID != "" && id != wantID {
						return errors.New("the device's identity does not match")
					}
					return nil
				},
			},
		},
	}
}

func listen(port int) (net.Listener, int, error) {
	l, err := net.Listen("tcp4", fmt.Sprintf(":%d", port))
	if err != nil {
		if l, err = net.Listen("tcp4", ":0"); err != nil {
			return nil, 0, err
		}
	}
	return l, l.Addr().(*net.TCPAddr).Port, nil
}

func (a *App) servePeers() error {
	l, port, err := listen(basePort)
	if err != nil {
		return err
	}
	a.peerPort = port
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/hello", a.peerHello)
	mux.HandleFunc("POST /peer/offer", a.peerOffer)
	mux.HandleFunc("PUT /peer/file/{id}/{idx}", func(w http.ResponseWriter, r *http.Request) {
		a.putFile(w, r, viaWifi, peerOf(r))
	})
	mux.HandleFunc("POST /peer/cancel/{id}", func(w http.ResponseWriter, r *http.Request) {
		if t := a.find(r.PathValue("id")); t != nil && t.PeerID == peerOf(r) && t.Dir == dirIn {
			a.finish(t, stCanceled, nil)
		}
	})
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          quietLog,
		TLSNextProto:      map[string]func(*http.Server, *tls.Conn, http.Handler){},
		TLSConfig: &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{a.cert},
			ClientAuth:   tls.RequireAnyClientCert,
		},
	}
	go srv.ServeTLS(l, "", "")
	return nil
}

func peerOf(r *http.Request) string { return certID(r.TLS.PeerCertificates[0].Raw) }

func remoteIP(r *http.Request) string {
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

func (a *App) peerHello(w http.ResponseWriter, r *http.Request) {
	var b beacon
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b) == nil && b.ID == peerOf(r) {
		a.sawPeer(b, remoteIP(r), false)
	}
	writeJSON(w, a.beacon())
}

type offer struct {
	Name  string `json:"name"`
	Files []File `json:"files"`
}

func readOffer(w http.ResponseWriter, r *http.Request) (o offer, err error) {
	// Read to EOF: only then does the server notice a sender hanging up.
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxOffer))
	if err != nil {
		return o, err
	}
	if err = json.Unmarshal(b, &o); err != nil {
		return o, err
	}
	return o, checkFiles(o.Files)
}

func checkFiles(files []File) error {
	if len(files) == 0 || len(files) > maxFiles {
		return fmt.Errorf("choose between 1 and %d files", maxFiles)
	}
	var sum int64
	for _, f := range files {
		if sum += f.Size; f.Size < 0 || sum < 0 || f.Name == "" {
			return errors.New("invalid file list")
		}
	}
	return nil
}

func (a *App) peerOffer(w http.ResponseWriter, r *http.Request) {
	id := peerOf(r)
	o, err := readOffer(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	name := cleanLabel(o.Name)
	if name == "" {
		name = remoteIP(r)
	}
	a.mu.Lock()
	_, trusted := a.cfg.Trusted[id]
	accept := trusted || a.cfg.AutoAccept
	asking := 0
	for _, t := range a.transfers {
		if t.status == stAsking {
			asking++
		}
	}
	a.mu.Unlock()
	if !accept && asking >= 5 {
		http.Error(w, "too many open requests", http.StatusTooManyRequests)
		return
	}
	status := stAsking
	if accept {
		status = stActive
	}
	t := a.newTransfer(dirIn, viaWifi, id, name, status, o.Files)
	if !accept && a.ask(r.Context(), t, answerTime) != nil {
		http.Error(w, "declined", http.StatusForbidden)
		return
	}
	writeJSON(w, map[string]string{"id": t.ID})
}

// putFile receives one file of an accepted transfer from another computer.
func (a *App) putFile(w http.ResponseWriter, r *http.Request, via, peer string) {
	t := a.find(r.PathValue("id"))
	if t == nil || t.Dir != dirIn || t.Via != via || t.PeerID != peer {
		http.Error(w, "canceled", http.StatusGone)
		return
	}
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil {
		idx = -1
	}
	f, err := a.claim(t, idx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusGone)
		return
	}
	// Unblock a pending read the moment the transfer is canceled.
	rc := http.NewResponseController(w)
	defer context.AfterFunc(t.ctx, func() { rc.SetReadDeadline(time.Now()) })()
	if err := a.receive(t, f.Name, f.Size, r.Body); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = errors.New("the connection was lost")
		}
		a.fail(t, err)
		http.Error(w, "the receiver stopped the transfer", http.StatusGone)
		return
	}
	if a.fileDone(t, idx) {
		a.finish(t, stDone, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- sending to another computer ----

type wifiSender struct {
	a      *App
	base   string
	client *http.Client
	remote string
}

func (a *App) newWifiSender(d Device) *wifiSender {
	return &wifiSender{a: a, base: "https://" + net.JoinHostPort(d.Addr, strconv.Itoa(d.port)), client: a.peerClient(d.ID, nil)}
}

func (s *wifiSender) open(t *Transfer) error {
	body, _ := json.Marshal(offer{Name: s.a.name(), Files: t.files})
	req, _ := http.NewRequestWithContext(t.ctx, "POST", s.base+"/peer/offer", bytes.NewReader(body))
	resp, err := s.client.Do(req)
	if err != nil {
		return friendlyNetErr(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return errDeclined
	default:
		return errors.New("the other device refused the request")
	}
	var v struct{ ID string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v); err != nil || v.ID == "" {
		return errors.New("unexpected answer from the other device")
	}
	s.a.mu.Lock()
	s.remote = url.PathEscape(v.ID)
	s.a.mu.Unlock()
	return nil
}

func (s *wifiSender) send(t *Transfer, idx int, f File, r *meter) error {
	var body io.Reader = io.NopCloser(r)
	if f.Size == 0 {
		body = http.NoBody
	}
	req, err := http.NewRequestWithContext(t.ctx, "PUT", fmt.Sprintf("%s/peer/file/%s/%d", s.base, s.remote, idx), body)
	if err != nil {
		return err
	}
	req.ContentLength = f.Size
	resp, err := s.client.Do(req)
	if err != nil {
		return friendlyNetErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return errors.New("the other device stopped the transfer")
	}
	return nil
}

func (s *wifiSender) close(t *Transfer, ok bool) {
	s.a.mu.Lock()
	remote := s.remote
	s.a.mu.Unlock()
	if !ok && remote != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, "POST", s.base+"/peer/cancel/"+remote, nil); err == nil {
			if resp, err := s.client.Do(req); err == nil {
				resp.Body.Close()
			}
		}
	}
	s.client.CloseIdleConnections()
}

func friendlyNetErr(err error) error {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return errors.New("could not reach the device. Its firewall may be blocking Toss Transfer")
	}
	return errors.New("the connection to the other device was lost")
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}
