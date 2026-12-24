//go:build ignore

// Packs two darwin builds into a universal app and zips it with its
// installer. Run through mac/build.sh.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"time"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func universal(amd, arm []byte) []byte {
	const align = 14 // 16 KB pages
	be := binary.BigEndian
	head := be.AppendUint32(be.AppendUint32(nil, 0xCAFEBABE), 2)
	off := 1 << align
	var body []byte
	for _, s := range []struct {
		cpu, sub uint32
		b        []byte
	}{{0x01000007, 3, amd}, {0x0100000C, 0, arm}} {
		for (off+len(body))%(1<<align) != 0 {
			body = append(body, 0)
		}
		for _, v := range []uint32{s.cpu, s.sub, uint32(off + len(body)), uint32(len(s.b)), align} {
			head = be.AppendUint32(head, v)
		}
		body = append(body, s.b...)
	}
	return append(append(head, make([]byte, off-len(head))...), body...)
}

func icns(small, large []byte) []byte {
	be := binary.BigEndian
	b := be.AppendUint32([]byte("icns"), uint32(len(small)+len(large)+24))
	b = append(be.AppendUint32(append(b, "ic08"...), uint32(len(small)+8)), small...)    // 256x256 PNG
	return append(be.AppendUint32(append(b, "ic09"...), uint32(len(large)+8)), large...) // 512x512 PNG
}

func main() {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	add := func(name string, mode os.FileMode, data []byte) {
		h := &zip.FileHeader{Name: "Toss-Transfer-mac/" + name, Method: zip.Deflate, Modified: time.Now()}
		h.SetMode(mode)
		must(must(z.CreateHeader(h)).Write(data))
	}
	read := func(p string) []byte { return must(os.ReadFile(p)) }
	add("Toss Transfer.app/Contents/Info.plist", 0o644, read("mac/Info.plist"))
	add("Toss Transfer.app/Contents/MacOS/toss", 0o755, universal(read("dist/mac-amd64"), read("dist/mac-arm64")))
	add("Toss Transfer.app/Contents/Resources/toss.icns", 0o644, icns(read("web/icon.png"), read("web/icon-512.png")))
	add("install-mac.sh", 0o755, read("mac/install-mac.sh"))
	if err := z.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile("dist/Toss Transfer/Mac/Toss-Transfer-mac.zip", out.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
