package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"path"
	"sync"
	"time"
	"unicode/utf16"
)

// OBEX Object Push: the standard protocol behind "send via Bluetooth" on
// Windows, Linux and Android, so the other side does not even need Toss.
const (
	opConnect    = 0x80
	opDisconnect = 0x81
	opPut        = 0x02
	opPutFinal   = 0x82
	opSetPath    = 0x85
	opAbort      = 0xFF

	rspContinue  = 0x90
	rspOK        = 0xA0
	rspForbidden = 0xC3
	rspError     = 0xD0
	rspNotImpl   = 0xD1

	hdrName    = 0x01
	hdrBody    = 0x48
	hdrEndBody = 0x49
	hdrConnID  = 0xCB
	hdrLength  = 0xC3

	obexMax = 0x7FF0
)

type obexConn struct {
	c   io.ReadWriteCloser
	br  *bufio.Reader
	max int
}

func newObex(c io.ReadWriteCloser) *obexConn {
	return &obexConn{c: c, br: bufio.NewReaderSize(c, 64<<10), max: 255}
}

func (o *obexConn) write(op byte, parts ...[]byte) error {
	p := []byte{op, 0, 0}
	for _, b := range parts {
		p = append(p, b...)
	}
	binary.BigEndian.PutUint16(p[1:], uint16(len(p)))
	_, err := o.c.Write(p)
	return err
}

func (o *obexConn) read() (byte, []byte, error) {
	var h [3]byte
	if _, err := io.ReadFull(o.br, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint16(h[1:]))
	if n < 3 {
		return 0, nil, errors.New("invalid Bluetooth packet")
	}
	b := make([]byte, n-3)
	_, err := io.ReadFull(o.br, b)
	return h[0], b, err
}

func (o *obexConn) setMax(connect []byte) error {
	if len(connect) < 4 {
		return errors.New("invalid Bluetooth handshake")
	}
	o.max = min(max(int(binary.BigEndian.Uint16(connect[2:])), 255), obexMax)
	return nil
}

var connectBody = []byte{0x10, 0, obexMax >> 8, obexMax & 0xFF}

func hdrBytes(id byte, v []byte) []byte {
	return append([]byte{id, byte((len(v) + 3) >> 8), byte(len(v) + 3)}, v...)
}

func hdrU32(id byte, v uint32) []byte { return binary.BigEndian.AppendUint32([]byte{id}, v) }

// eachHeader walks OBEX headers; the top two bits of an id give its encoding.
func eachHeader(b []byte, fn func(id byte, v []byte)) error {
	bad := errors.New("invalid Bluetooth header")
	for len(b) > 0 {
		start, end := 1, 0
		switch b[0] >> 6 {
		case 0, 1:
			if len(b) < 3 {
				return bad
			}
			start, end = 3, int(binary.BigEndian.Uint16(b[1:]))
		case 2:
			end = 2
		case 3:
			end = 5
		}
		if end < start || end > len(b) {
			return bad
		}
		fn(b[0], b[start:end])
		b = b[end:]
	}
	return nil
}

func encodeName(s string) (b []byte) {
	for _, u := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.BigEndian.AppendUint16(b, u)
	}
	return b
}

func decodeName(b []byte) string {
	var u []uint16
	for ; len(b) >= 2; b = b[2:] {
		c := binary.BigEndian.Uint16(b)
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// ---- sending ----

type btSender struct {
	addr   string
	mu     sync.Mutex // OBEX carries one file at a time
	o      *obexConn
	connID []byte
}

func (s *btSender) open(t *Transfer) error {
	c, err := btDial(t.ctx, s.addr)
	if err != nil {
		return err
	}
	return s.handshake(t, c)
}

func (s *btSender) handshake(t *Transfer, c io.ReadWriteCloser) error {
	// Closing the link is the only way to interrupt blocked Bluetooth I/O.
	context.AfterFunc(t.ctx, func() {
		time.Sleep(500 * time.Millisecond) // allow a polite goodbye first
		c.Close()
	})
	s.o = newObex(c)
	if err := s.o.write(opConnect, connectBody); err != nil {
		return err
	}
	rsp, b, err := s.o.read()
	if err != nil {
		return errors.New("the device did not answer over Bluetooth")
	}
	if rsp != rspOK {
		return errDeclined
	}
	if err := s.o.setMax(b); err != nil {
		return err
	}
	return eachHeader(b[4:], func(id byte, v []byte) {
		if id == hdrConnID {
			s.connID = append([]byte{hdrConnID}, v...)
		}
	})
}

func (s *btSender) send(t *Transfer, _ int, f File, r *meter) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := append([]byte{}, s.connID...)
	head = append(head, hdrBytes(hdrName, encodeName(shorten(path.Base(safeRel(f.Name)), 100)))...)
	if f.Size <= math.MaxUint32 {
		head = append(head, hdrU32(hdrLength, uint32(f.Size))...)
	}
	// Headers travel alone so the receiver can ask its user before data flows.
	if err := s.step(opPut, head, rspContinue); err != nil {
		return err
	}
	buf := make([]byte, s.o.max-6)
	for left := f.Size; left > 0; {
		n := int(min(left, int64(len(buf))))
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			s.o.write(opAbort)
			return err
		}
		if err := s.step(opPut, hdrBytes(hdrBody, buf[:n]), rspContinue); err != nil {
			return err
		}
		left -= int64(n)
	}
	return s.step(opPutFinal, hdrBytes(hdrEndBody, nil), rspOK)
}

func (s *btSender) step(op byte, body []byte, want byte) error {
	if err := s.o.write(op, body); err != nil {
		return errors.New("the Bluetooth connection was lost")
	}
	rsp, _, err := s.o.read()
	switch {
	case err != nil:
		return errors.New("the Bluetooth connection was lost")
	case rsp == want:
		return nil
	case rsp == rspForbidden, rsp == 0xC1, rsp == 0xC6:
		return errDeclined
	}
	return errors.New("the other device stopped the transfer")
}

func (s *btSender) close(_ *Transfer, ok bool) {
	if ok && s.o != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.o.write(opDisconnect, s.connID) == nil {
			s.o.read()
		}
	}
}

// ---- receiving ----

// putReader exposes the body of one PUT operation as a stream.
type putReader struct {
	o     *obexConn
	name  string
	size  int64
	buf   []byte
	final bool
}

var errAborted = errors.New("the sender canceled the transfer")

func (p *putReader) feed(op byte, b []byte) error {
	switch op {
	case opPut:
	case opPutFinal:
		p.final = true
	case opAbort:
		return errAborted
	default:
		return errors.New("unexpected Bluetooth packet")
	}
	return eachHeader(b, func(id byte, v []byte) {
		switch id {
		case hdrName:
			p.name = decodeName(v)
		case hdrLength:
			p.size = int64(binary.BigEndian.Uint32(v))
		case hdrBody, hdrEndBody:
			p.buf = append(p.buf, v...)
		}
	})
}

func (p *putReader) next() error {
	if err := p.o.write(rspContinue); err != nil {
		return err
	}
	op, b, err := p.o.read()
	if err != nil {
		return errors.New("the Bluetooth connection was lost")
	}
	return p.feed(op, b)
}

func (p *putReader) Read(b []byte) (int, error) {
	for len(p.buf) == 0 {
		if p.final {
			return 0, io.EOF
		}
		if err := p.next(); err != nil {
			return 0, err
		}
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	return n, nil
}

// btSession serves one incoming Bluetooth connection. All files pushed during
// it form a single transfer that the user approves once.
func (a *App) btSession(c io.ReadWriteCloser, addr string) {
	defer c.Close()
	o := newObex(c)
	var t *Transfer
	defer func() {
		if t != nil {
			a.finish(t, stDone, nil) // no effect if it already failed
		}
	}()
	for {
		op, b, err := o.read()
		if err != nil {
			return
		}
		switch op {
		case opConnect:
			if o.setMax(b) != nil {
				return
			}
			err = o.write(rspOK, connectBody)
		case opDisconnect:
			o.write(rspOK)
			return
		case opPut, opPutFinal:
			p := &putReader{o: o, size: -1}
			err = p.feed(op, b)
			for err == nil && p.name == "" && len(p.buf) == 0 && !p.final {
				err = p.next()
			}
			if err != nil {
				return
			}
			f := File{Name: path.Base(safeRel(p.name)), Size: max(p.size, 0)}
			if t == nil {
				peer := addr
				if d, ok := a.device("bt:" + addr); ok {
					peer = d.Name
				}
				a.mu.Lock()
				auto := a.cfg.AutoAccept
				a.mu.Unlock()
				status := stAsking
				if auto {
					status = stActive
				}
				t = a.newTransfer(dirIn, viaBT, "bt:"+addr, peer, status, []File{f})
				context.AfterFunc(t.ctx, func() {
					time.Sleep(500 * time.Millisecond)
					c.Close()
				})
				// Phones give up after about a minute, so answer before that.
				if !auto && a.ask(context.Background(), t, 45*time.Second) != nil {
					o.write(rspForbidden)
					return
				}
			} else {
				a.mu.Lock()
				t.files = append(t.files, f)
				t.total += f.Size
				a.mu.Unlock()
			}
			if err = a.receive(t, f.Name, p.size, p); err != nil {
				a.fail(t, err)
				if errors.Is(err, errAborted) {
					o.write(rspOK)
				} else {
					o.write(rspError)
				}
				return
			}
			err = o.write(rspOK)
		case opSetPath, opAbort:
			err = o.write(rspOK)
		default:
			err = o.write(rspNotImpl)
		}
		if err != nil {
			return
		}
	}
}

type btDevice struct{ addr, name, os string }

// bluetooth keeps the paired-device list fresh and the receiver registered.
func (a *App) bluetooth() {
	stop := func() {}
	receiving := false
	for {
		devs, err := btPaired()
		st := btStatus{Available: err == nil}
		if err != nil {
			st.Note = err.Error()
			stop()
			receiving, stop = false, func() {}
		} else {
			if !receiving {
				if s, err := btListen(a.btSession); err == nil {
					receiving, stop = true, s
				} else {
					st.Note = err.Error()
				}
			}
			st.Receiving = receiving
		}
		a.mu.Lock()
		a.bt = st
		for id, d := range a.devices {
			if d.Kind == viaBT {
				delete(a.devices, id)
			}
		}
		for _, d := range devs {
			id := "bt:" + d.addr
			a.devices[id] = &Device{ID: id, Kind: viaBT, Name: cleanLabel(d.name), OS: d.os, Addr: d.addr, Online: true}
		}
		a.mu.Unlock()
		select {
		case <-a.quit:
			stop()
			return
		case <-time.After(8 * time.Second):
		}
	}
}

// btKind describes a device from its Bluetooth class; ok is false for things
// that cannot take files, such as headsets and mice.
func btKind(class uint32) (kind string, ok bool) {
	switch class >> 8 & 0x1F {
	case 1:
		return "Computer", true
	case 2:
		return "Phone", true
	}
	return "", false
}
