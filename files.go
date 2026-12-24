package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const copyBuf = 1 << 20

// meter counts bytes into a transfer and stops as soon as it is canceled.
type meter struct {
	r io.Reader
	t *Transfer
	n int64
}

func (m *meter) Read(p []byte) (int, error) {
	if m.t.ctx.Err() != nil {
		return 0, errCanceled
	}
	n, err := m.r.Read(p)
	if n > 0 {
		m.n += int64(n)
		m.t.done.Add(int64(n))
		m.t.touch()
	}
	return n, err
}

var reservedNames = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true}

func init() {
	for _, d := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³"} {
		reservedNames["COM"+d], reservedNames["LPT"+d] = true, true
	}
}

// safeRel turns any name sent by another device into a relative path that is
// valid on both Windows and Linux and can never leave the receive folder.
func safeRel(name string) string {
	var out []string
	for _, p := range strings.FieldsFunc(strings.ToValidUTF8(name, "_"), func(r rune) bool { return r == '/' || r == '\\' }) {
		p = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 || strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}
			return r
		}, p)
		p = strings.TrimRight(strings.TrimSpace(p), ". ")
		if p == "" {
			continue
		}
		stem, _, _ := strings.Cut(p, ".")
		if reservedNames[strings.ToUpper(strings.TrimSpace(stem))] {
			p = "_" + p
		}
		out = append(out, shorten(p, 200))
	}
	if len(out) == 0 {
		return "file"
	}
	if len(out) > 40 {
		out = out[len(out)-40:]
	}
	return path.Join(out...)
}

// shorten trims a file name to max bytes while keeping its extension.
func shorten(s string, max int) string {
	if len(s) <= max {
		return s
	}
	ext := path.Ext(s)
	if len(ext) > 20 {
		ext = ""
	}
	cut := max - len(ext)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ext
}

// receive streams one file into the receive folder. It writes to a temporary
// file first, so an interrupted transfer never leaves a truncated result.
// size is -1 when the sender did not announce one.
func (a *App) receive(t *Transfer, name string, size int64, r io.Reader) (err error) {
	a.mu.Lock()
	root := a.cfg.Dir
	a.mu.Unlock()
	dst := filepath.Join(root, filepath.FromSlash(safeRel(name)))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("cannot create folder: %w", err)
	}
	tmp := filepath.Join(filepath.Dir(dst), ".toss-"+randHex(6)+".part")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("cannot save file: %w", err)
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	m := &meter{r: r, t: t}
	if err = copyExact(f, m, size); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	a.placeMu.Lock()
	defer a.placeMu.Unlock()
	dst = freePath(dst)
	if err = os.Rename(tmp, dst); err == nil && onAndroid {
		fmt.Println("saved " + dst) // the app adds it to the gallery and file pickers
	}
	return err
}

func copyExact(w io.Writer, r io.Reader, size int64) error {
	if size >= 0 {
		r = io.LimitReader(r, size+1) // one extra byte exposes an oversized body
	}
	// Network reads are small; gather them into large disk writes.
	bw := bufio.NewWriterSize(w, copyBuf)
	n, err := io.CopyBuffer(struct{ io.Writer }{bw}, struct{ io.Reader }{r}, make([]byte, 64<<10))
	if err == nil {
		err = bw.Flush()
	}
	if err != nil {
		return err
	}
	if size >= 0 && n != size {
		return errors.New("the file arrived incomplete")
	}
	return nil
}

// freePath returns p, or "p (2)", "p (3)"… if that name is taken.
func freePath(p string) string {
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for i, c := 2, p; ; i++ {
		if _, err := os.Lstat(c); errors.Is(err, os.ErrNotExist) {
			return c
		} else if i > 100000 {
			return stem + " " + randHex(6) + ext
		}
		c = fmt.Sprintf("%s (%d)%s", stem, i, ext)
	}
}
