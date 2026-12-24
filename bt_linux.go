package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

const (
	bluez      = "org.bluez"
	oppUUID    = "00001105-0000-1000-8000-00805f9b34fb"
	oppChannel = 9
	oppPath    = dbus.ObjectPath("/app/toss/opp")
	oppRecord  = `<?xml version="1.0" encoding="UTF-8"?><record>
<attribute id="0x0001"><sequence><uuid value="0x1105"/></sequence></attribute>
<attribute id="0x0004"><sequence><sequence><uuid value="0x0100"/></sequence><sequence><uuid value="0x0003"/><uint8 value="0x09"/></sequence><sequence><uuid value="0x0008"/></sequence></sequence></attribute>
<attribute id="0x0005"><sequence><uuid value="0x1002"/></sequence></attribute>
<attribute id="0x0009"><sequence><sequence><uuid value="0x1105"/><uint16 value="0x0100"/></sequence></sequence></attribute>
<attribute id="0x0100"><text value="Toss"/></attribute>
<attribute id="0x0303"><sequence><uint8 value="0xff"/></sequence></attribute></record>`
)

var errNoBT = errors.New("Bluetooth is off or not installed")

func btPaired() ([]btDevice, error) {
	bus, err := dbus.SystemBus()
	if err != nil {
		return nil, errNoBT
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if bus.Object(bluez, "/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs) != nil {
		return nil, errNoBT
	}
	powered := false
	var out []btDevice
	for _, ifs := range objs {
		if on, _ := ifs["org.bluez.Adapter1"]["Powered"].Value().(bool); on {
			powered = true
		}
		d := ifs["org.bluez.Device1"]
		paired, _ := d["Paired"].Value().(bool)
		class, _ := d["Class"].Value().(uint32)
		addr, _ := d["Address"].Value().(string)
		name, _ := d["Alias"].Value().(string)
		if kind, ok := btKind(class); ok && paired && addr != "" {
			out = append(out, btDevice{strings.ToUpper(addr), name, kind})
		}
	}
	if !powered {
		return nil, errNoBT
	}
	return out, nil
}

func btSock(typ, proto int, sa unix.Sockaddr) (*os.File, error) {
	fd, err := unix.Socket(unix.AF_BLUETOOTH, typ|unix.SOCK_CLOEXEC, proto)
	if err != nil {
		return nil, errNoBT
	}
	tv := unix.Timeval{Sec: 20} // also bounds a blocking connect
	unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_SNDTIMEO, &tv)
	if err = unix.Connect(fd, sa); err == nil {
		err = unix.SetNonblock(fd, true) // lets Close interrupt pending I/O
	}
	if err != nil {
		unix.Close(fd)
		return nil, errors.New("could not connect over Bluetooth. Turn on Bluetooth on the other device and open Toss Transfer there")
	}
	return os.NewFile(uintptr(fd), "bluetooth"), nil
}

func btDial(ctx context.Context, addr string) (io.ReadWriteCloser, error) {
	var mac [6]byte
	if n, _ := fmt.Sscanf(addr, "%X:%X:%X:%X:%X:%X", &mac[0], &mac[1], &mac[2], &mac[3], &mac[4], &mac[5]); n != 6 {
		return nil, errors.New("invalid Bluetooth address")
	}
	ch, err := findChannel(mac)
	if err != nil {
		return nil, err
	}
	rev := [6]byte{mac[5], mac[4], mac[3], mac[2], mac[1], mac[0]}
	f, err := btSock(unix.SOCK_STREAM, unix.BTPROTO_RFCOMM, &unix.SockaddrRFCOMM{Addr: rev, Channel: ch})
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		f.Close()
		return nil, errCanceled
	}
	return f, nil
}

// findChannel asks the device's SDP server where Object Push is listening.
func findChannel(mac [6]byte) (uint8, error) {
	f, err := btSock(unix.SOCK_SEQPACKET, unix.BTPROTO_L2CAP, &unix.SockaddrL2{PSM: 1, Addr: mac})
	if err != nil {
		return 0, err
	}
	defer f.Close()
	f.SetDeadline(time.Now().Add(15 * time.Second))
	var attrs, cont []byte
	buf := make([]byte, 64<<10)
	for i := 0; i < 64; i++ {
		body := []byte{0x35, 3, 0x19, 0x11, 0x05, 0xFF, 0xFF, 0x35, 3, 0x09, 0, 4, byte(len(cont))}
		body = append(body, cont...)
		req := append([]byte{6, 0, byte(i + 1), 0, byte(len(body))}, body...)
		if _, err := f.Write(req); err != nil {
			break
		}
		n, err := f.Read(buf)
		if err != nil || n < 8 || buf[0] != 7 {
			break
		}
		cnt := int(binary.BigEndian.Uint16(buf[5:]))
		if 7+cnt >= n {
			break
		}
		attrs = append(attrs, buf[7:7+cnt]...)
		cont = bytes.Clone(buf[8+cnt : n])
		if len(cont) == 0 {
			break
		}
	}
	if ch := rfcommChannel(attrs); ch != 0 {
		return ch, nil
	}
	return 0, errors.New("the device is not accepting files. Open Toss Transfer or its Bluetooth receive screen there")
}

// rfcommChannel finds "UUID 0x0003, uint8 channel" in a protocol descriptor.
func rfcommChannel(b []byte) uint8 {
	if i := bytes.Index(b, []byte{0x19, 0x00, 0x03, 0x08}); i >= 0 && i+4 < len(b) && b[i+4] <= 30 {
		return b[i+4]
	}
	return 0
}

// oppProfile receives connections that the system Bluetooth service accepted.
type oppProfile struct {
	handle func(io.ReadWriteCloser, string)
}

func (p oppProfile) Release() *dbus.Error { return nil }

func (p oppProfile) RequestDisconnection(dbus.ObjectPath) *dbus.Error { return nil }

func (p oppProfile) NewConnection(dev dbus.ObjectPath, fd dbus.UnixFD, _ map[string]dbus.Variant) *dbus.Error {
	unix.SetNonblock(int(fd), true)
	_, addr, _ := strings.Cut(string(dev), "/dev_")
	go p.handle(os.NewFile(uintptr(fd), "bluetooth"), strings.ReplaceAll(addr, "_", ":"))
	return nil
}

func btListen(handle func(io.ReadWriteCloser, string)) (func(), error) {
	bus, err := dbus.SystemBus()
	if err != nil {
		return nil, errNoBT
	}
	if err := bus.Export(oppProfile{handle}, oppPath, "org.bluez.Profile1"); err != nil {
		return nil, err
	}
	mgr := bus.Object(bluez, "/org/bluez")
	call := mgr.Call("org.bluez.ProfileManager1.RegisterProfile", 0, oppPath, oppUUID, map[string]dbus.Variant{
		"Name":                  dbus.MakeVariant("Toss"),
		"Role":                  dbus.MakeVariant("server"),
		"Channel":               dbus.MakeVariant(uint16(oppChannel)),
		"RequireAuthentication": dbus.MakeVariant(true),
		"RequireAuthorization":  dbus.MakeVariant(false),
		"ServiceRecord":         dbus.MakeVariant(oppRecord),
	})
	if call.Err != nil {
		return nil, errors.New("another program on this computer already receives Bluetooth files")
	}
	return func() { mgr.Call("org.bluez.ProfileManager1.UnregisterProfile", 0, oppPath) }, nil
}
