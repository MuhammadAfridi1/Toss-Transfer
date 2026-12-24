package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	btProtoRFCOMM = 3
	nsBTH         = 16
)

var (
	btAPI      = windows.NewLazySystemDLL("bluetoothapis.dll")
	pFindRadio = btAPI.NewProc("BluetoothFindFirstRadio")
	pEndRadio  = btAPI.NewProc("BluetoothFindRadioClose")
	pFindDev   = btAPI.NewProc("BluetoothFindFirstDevice")
	pNextDev   = btAPI.NewProc("BluetoothFindNextDevice")
	pEndDev    = btAPI.NewProc("BluetoothFindDeviceClose")
	ws2        = windows.NewLazySystemDLL("ws2_32.dll")
	pAccept    = ws2.NewProc("accept")
	pSetSvc    = ws2.NewProc("WSASetServiceW")

	oppUUID = windows.GUID{Data1: 0x1105, Data3: 0x1000, Data4: [8]byte{0x80, 0, 0, 0x80, 0x5F, 0x9B, 0x34, 0xFB}}

	wsaOnce = sync.OnceValue(func() error {
		var d windows.WSAData
		return windows.WSAStartup(0x202, &d)
	})
)

type btSearch struct {
	size                                              uint32
	authenticated, remembered, unknown, conn, inquiry int32
	timeout                                           uint8
	radio                                             windows.Handle
}

type btInfo struct {
	size                                 uint32
	addr                                 uint64
	class                                uint32
	connected, remembered, authenticated int32
	seen, used                           windows.Systemtime
	name                                 [248]uint16
}

func btPaired() ([]btDevice, error) {
	if pFindRadio.Find() != nil {
		return nil, errors.New("Bluetooth is not available on this computer")
	}
	params := struct{ size uint32 }{4}
	var radio windows.Handle
	h, _, _ := pFindRadio.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&radio)))
	if h == 0 {
		return nil, errors.New("Bluetooth is off or not installed")
	}
	pEndRadio.Call(h)
	windows.CloseHandle(radio)

	q := btSearch{authenticated: 1, remembered: 1}
	q.size = uint32(unsafe.Sizeof(q))
	var d btInfo
	d.size = uint32(unsafe.Sizeof(d))
	f, _, _ := pFindDev.Call(uintptr(unsafe.Pointer(&q)), uintptr(unsafe.Pointer(&d)))
	if f == 0 {
		return nil, nil
	}
	defer pEndDev.Call(f)
	var out []btDevice
	for {
		if kind, ok := btKind(d.class); ok && d.authenticated != 0 {
			out = append(out, btDevice{btFormat(d.addr), windows.UTF16ToString(d.name[:]), kind})
		}
		if r, _, _ := pNextDev.Call(f, uintptr(unsafe.Pointer(&d))); r == 0 {
			return out, nil
		}
	}
}

func btFormat(a uint64) string {
	var p []string
	for i := 5; i >= 0; i-- {
		p = append(p, fmt.Sprintf("%02X", byte(a>>(8*i))))
	}
	return strings.Join(p, ":")
}

// btSock adapts a blocking Winsock handle to io.ReadWriteCloser.
type btSock struct {
	h    windows.Handle
	once sync.Once
}

func (s *btSock) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var n, flags uint32
	buf := windows.WSABuf{Len: uint32(len(p)), Buf: &p[0]}
	if err := windows.WSARecv(s.h, &buf, 1, &n, &flags, nil, nil); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

func (s *btSock) Write(p []byte) (int, error) {
	sent := 0
	for sent < len(p) {
		var n uint32
		buf := windows.WSABuf{Len: uint32(len(p) - sent), Buf: &p[sent]}
		if err := windows.WSASend(s.h, &buf, 1, &n, 0, nil, nil); err != nil {
			return sent, err
		}
		sent += int(n)
	}
	return sent, nil
}

func (s *btSock) Close() error {
	s.once.Do(func() { windows.Closesocket(s.h) })
	return nil
}

func btSocket() (*btSock, error) {
	if err := wsaOnce(); err != nil {
		return nil, err
	}
	h, err := windows.Socket(windows.AF_BTH, windows.SOCK_STREAM, btProtoRFCOMM)
	if err != nil {
		return nil, errors.New("Bluetooth is off or not installed")
	}
	return &btSock{h: h}, nil
}

func btDial(ctx context.Context, addr string) (io.ReadWriteCloser, error) {
	n, err := strconv.ParseUint(strings.ReplaceAll(addr, ":", ""), 16, 64)
	if err != nil {
		return nil, err
	}
	s, err := btSocket()
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	// Windows looks up the channel of the Object Push service by itself.
	if err := windows.Connect(s.h, &windows.SockaddrBth{BtAddr: n, ServiceClassId: oppUUID}); err != nil {
		s.Close()
		return nil, errors.New("could not connect over Bluetooth. Turn on Bluetooth on the other device and open Toss Transfer there")
	}
	return s, nil
}

func btListen(handle func(io.ReadWriteCloser, string)) (func(), error) {
	s, err := btSocket()
	if err != nil {
		return nil, err
	}
	fail := func(error) (func(), error) {
		s.Close()
		return nil, errors.New("Bluetooth receiving could not be started")
	}
	port := uint32(30)
	for ; ; port-- {
		if err = windows.Bind(s.h, &windows.SockaddrBth{Port: port}); err == nil {
			break
		} else if port == 5 {
			return fail(err)
		}
	}
	if err = windows.Listen(s.h, 4); err != nil {
		return fail(err)
	}
	if err = btAdvertise(port, 0); err != nil {
		return fail(err)
	}
	go func() {
		for {
			var sa windows.RawSockaddrBth
			n := int32(unsafe.Sizeof(sa))
			h, _, _ := pAccept.Call(uintptr(s.h), uintptr(unsafe.Pointer(&sa)), uintptr(unsafe.Pointer(&n)))
			if windows.Handle(h) == windows.InvalidHandle {
				return
			}
			var addr uint64
			for i, b := range sa.BtAddr {
				addr |= uint64(b) << (8 * i)
			}
			go handle(&btSock{h: windows.Handle(h)}, btFormat(addr))
		}
	}()
	return func() { btAdvertise(port, 2); s.Close() }, nil
}

// btAdvertise registers (op 0) or removes (op 2) the Object Push service record.
func btAdvertise(port uint32, op uintptr) error {
	sa := &windows.RawSockaddrBth{
		AddressFamily: [2]byte{windows.AF_BTH, 0},
		Port:          [4]byte{byte(port)},
	}
	name, _ := windows.UTF16PtrFromString("Toss Transfer")
	addr := &windows.CSAddrInfo{SocketType: windows.SOCK_STREAM, Protocol: btProtoRFCOMM}
	addr.LocalAddr.Sockaddr = (*syscall.RawSockaddrAny)(unsafe.Pointer(sa))
	addr.LocalAddr.SockaddrLength = int32(unsafe.Sizeof(*sa))
	q := &windows.WSAQUERYSET{ServiceInstanceName: name, ServiceClassId: &oppUUID, NameSpace: nsBTH, NumberOfCsAddrs: 1, SaBuffer: addr}
	q.Size = uint32(unsafe.Sizeof(*q))
	if r, _, err := pSetSvc.Call(uintptr(unsafe.Pointer(q)), op, 0); r != 0 {
		return err
	}
	return nil
}
