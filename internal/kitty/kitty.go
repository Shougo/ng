// Package kitty understands the part of the kitty graphics protocol that
// Neovim writes to a terminal, so that ng can show images the way a
// terminal does.
//
// Neovim's vim.ui.img (0.13) does not send images as UI events: it writes
// kitty graphics escape sequences with nvim_ui_send(), which reaches UIs
// that set the "stdout_tty" option as "ui_send" events. ng sets it and
// feeds those bytes to a Terminal. Besides the graphics commands
// (APC "G"), the Terminal follows the cursor movements Neovim wraps them in
// (DECSC, DECRC, CUP), and skips every other sequence: with stdout_tty, ng
// also receives queries and notifications meant for real terminals.
//
// Supported: transmission of PNG (f=100) and raw RGB/RGBA (f=24, f=32)
// data, directly (t=d) and in chunks (m=1), or in a POSIX shared memory
// object (t=s, with S and O; the object is removed once read); a=t, a=T, a=p, a=d (d=a/A,
// i/I), a=q. Placements are kept in cell coordinates and move with the
// text when the grid scrolls, as in kitty. Virtual placements (U=1) are
// shown where the grid holds Unicode placeholder cells (see
// placeholder.go). The cell size query CSI 16t is answered once the cell
// size is known (SetCellSize).
package kitty

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Placement is an image placed on the grid.
type Placement struct {
	Image      uint32 // image id
	ID         uint32 // placement id (0 if the client gave none)
	Row, Col   int    // top-left cell, 0-based
	Cols, Rows int    // size in cells, 0 = from the image size
	Z          int    // stacking order; negative is meant to be below text
	// The part of the image to show, in its pixels: the top-left corner
	// and the size, 0 = to the edge of the image (see Source).
	X, Y, W, H int
	// Virtual is a placement made with U=1: it has no position (Row and
	// Col are unused) and is shown at the Unicode placeholder cells that
	// name its image.
	Virtual bool
	order   uint64 // creation order, to break ties in Z
}

// Source returns the part of an image with bounds b that the placement
// shows: its source rectangle (the x, y, w and h keys), cut to the image.
// It is empty if the rectangle lies outside the image.
func (p Placement) Source(b image.Rectangle) image.Rectangle {
	// Cut before adding, as the client may send any number.
	x, y := min(max(p.X, 0), b.Dx()), min(max(p.Y, 0), b.Dy())
	w, h := b.Dx()-x, b.Dy()-y
	if p.W > 0 {
		w = min(w, p.W)
	}
	if p.H > 0 {
		h = min(h, p.H)
	}
	return image.Rect(0, 0, w, h).Add(b.Min).Add(image.Pt(x, y))
}

type key struct{ image, placement uint32 }

// Terminal holds the images and placements created by the bytes fed to it.
// It is not safe for concurrent use.
type Terminal struct {
	images     map[uint32]image.Image
	placements map[key]*Placement
	order      uint64

	row, col           int // virtual cursor, 0-based
	savedRow, savedCol int

	pending []byte // an incomplete escape sequence from the last Feed

	// the image being transmitted in chunks
	loading     bool
	loadControl map[string]string
	loadData    []byte
	loadQuiet   int

	cellW, cellH int // in pixels; 0 until SetCellSize

	responses []string
	changed   bool
}

// New returns an empty Terminal.
func New() *Terminal {
	return &Terminal{images: map[uint32]image.Image{}, placements: map[key]*Placement{}}
}

// Feed processes bytes written to the terminal. Escape sequences may be
// split across calls.
func (t *Terminal) Feed(data []byte) {
	buf := data
	if len(t.pending) > 0 {
		buf = append(t.pending, data...)
		t.pending = nil
	}
	for i := 0; i < len(buf); {
		if buf[i] != 0x1b {
			i++ // text written to the terminal: not ng's business
			continue
		}
		n, complete := t.escape(buf[i:])
		if !complete {
			t.pending = slices.Clone(buf[i:])
			return
		}
		i += n
	}
}

// escape handles the sequence at the start of b (b[0] == ESC) and returns
// its length, or complete == false if b ends before the sequence does.
func (t *Terminal) escape(b []byte) (n int, complete bool) {
	if len(b) < 2 {
		return 0, false
	}
	switch b[1] {
	case '7': // DECSC
		t.savedRow, t.savedCol = t.row, t.col
		return 2, true
	case '8': // DECRC
		t.row, t.col = t.savedRow, t.savedCol
		return 2, true
	case '[': // CSI: parameters, intermediates, a final byte 0x40-0x7e
		for i := 2; i < len(b); i++ {
			if b[i] >= 0x40 && b[i] <= 0x7e {
				t.csi(b[2:i], b[i])
				return i + 1, true
			}
		}
		return 0, false
	case '_', ']', 'P', '^', 'X': // APC, OSC, DCS, PM, SOS: up to ST (or BEL for OSC)
		end, n, complete := stringEnd(b)
		if complete && b[1] == '_' && end > 2 && b[2] == 'G' {
			t.graphics(b[3:end])
		}
		return n, complete
	default: // two-byte sequences and anything unknown
		return 2, true
	}
}

// stringEnd finds the end of the control string that b starts with: the
// body ends at b[end], and the sequence with its terminator (ST, or BEL
// for OSC) is n bytes long. complete is false if b ends first.
func stringEnd(b []byte) (end, n int, complete bool) {
	for i := 2; i < len(b); i++ {
		if b[i] == 0x07 && b[1] == ']' {
			return i, i + 1, true
		}
		if b[i] != 0x1b {
			continue
		}
		if i+1 >= len(b) {
			return 0, 0, false
		}
		if b[i+1] == '\\' {
			return i, i + 2, true
		}
	}
	return 0, 0, false
}

// SetCellSize sets the size of a cell in pixels, the answer to CSI 16t.
func (t *Terminal) SetCellSize(w, h int) { t.cellW, t.cellH = w, h }

// CellSize returns the size given to SetCellSize.
func (t *Terminal) CellSize() (w, h int) { return t.cellW, t.cellH }

func (t *Terminal) csi(params []byte, final byte) {
	if final == 't' && string(params) == "16" {
		// The cell size in pixels: vim.ui.img asks it to turn an image's
		// size into cells. Without an answer it waits for 600ms and uses
		// 10x20.
		if t.cellW > 0 && t.cellH > 0 {
			t.responses = append(t.responses, fmt.Sprintf("\x1b[6;%d;%dt", t.cellH, t.cellW))
		}
		return
	}
	if final != 'H' && final != 'f' {
		return // ?25l / ?25h and every other control: nothing to do
	}
	row, col := 1, 1
	parts := strings.Split(string(params), ";")
	if v, err := strconv.Atoi(parts[0]); err == nil && v > 0 {
		row = v
	}
	if len(parts) > 1 {
		if v, err := strconv.Atoi(parts[1]); err == nil && v > 0 {
			col = v
		}
	}
	t.row, t.col = row-1, col-1
}

// graphics handles the body of an APC G command: "k=v,k=v;payload".
func (t *Terminal) graphics(body []byte) {
	ctrl, payload, _ := bytes.Cut(body, []byte{';'})
	c := map[string]string{}
	for kv := range strings.SplitSeq(string(ctrl), ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			c[k] = v
		}
	}

	// A client interrupted in the middle of a transmission (Ctrl-C) never
	// sends the rest. As in kitty, deleting gives the transmission up, and
	// placing is not part of it.
	if c["a"] == "d" {
		t.loading, t.loadControl, t.loadData = false, nil, nil
	}

	// A continuation chunk carries only m (and perhaps q): it belongs to
	// the transmission in progress.
	if t.loading && c["a"] != "p" {
		t.loadData = append(t.loadData, payload...)
		if c["m"] != "1" {
			t.loading = false
			t.finishLoad(t.loadControl, t.loadData, t.loadQuiet)
			t.loadControl, t.loadData = nil, nil
		}
		return
	}

	action := c["a"]
	if action == "" {
		action = "t"
	}
	quiet := num(c, "q")
	switch action {
	case "t", "T":
		// Only direct data comes in chunks: a shared memory object is
		// complete in one command, even with m=1 (mpv's kitty output sets
		// it on every frame, and kitty ignores it).
		if c["m"] == "1" && direct(c) {
			t.loading, t.loadControl, t.loadQuiet = true, c, quiet
			t.loadData = slices.Clone(payload)
			return
		}
		t.finishLoad(c, payload, quiet)
	case "p":
		t.place(c)
	case "d":
		t.delete(c)
	case "q":
		// Neovim asks whether images are supported (vim.ui.img._supported).
		// Direct data, if any, is not loaded: answering OK is enough. A
		// shared memory object is read, which also removes it, as a client
		// asks this way whether the terminal can read its objects.
		if !direct(c) {
			if _, err := decode(c, payload); err != nil {
				if quiet < 2 {
					t.respond(c, errorStatus(err))
				}
				return
			}
		}
		if quiet < 1 {
			t.respond(c, "OK")
		}
	}
}

func (t *Terminal) finishLoad(c map[string]string, payload []byte, quiet int) {
	img, err := decode(c, payload)
	id := uint32(num(c, "i"))
	if err != nil {
		if quiet < 2 {
			t.respond(c, errorStatus(err))
		}
		return
	}
	if id == 0 {
		return // kitty assigns numbers (I=); Neovim always gives an id
	}
	t.images[id] = img
	t.applyQuota(id)
	t.changed = true
	if quiet < 1 {
		t.respond(c, "OK")
	}
	if c["a"] == "T" {
		t.place(c)
	}
}

// direct reports whether the data of a transmission is in its payload
// (t=d).
func direct(c map[string]string) bool { return c["t"] == "" || c["t"] == "d" }

// errorStatus is the reply to a transmission that failed with err.
func errorStatus(err error) string {
	if errors.Is(err, errRead) {
		return "EBADF:Failed to read image file" // kitty's words
	}
	return "EINVAL:" + err.Error()
}

func decode(c map[string]string, payload []byte) (image.Image, error) {
	raw, err := load(c, payload)
	if err != nil {
		return nil, err
	}
	if o := c["o"]; o != "" {
		return nil, fmt.Errorf("compression %q not supported", o)
	}
	switch f := num(c, "f"); f {
	case 0, 32, 24:
		if f == 0 {
			f = 32
		}
		w, h := num(c, "s"), num(c, "v")
		bpp := f / 8
		if tooLarge(w, h) {
			return nil, errTooLarge
		}
		if w <= 0 || h <= 0 || len(raw) < w*h*bpp {
			return nil, fmt.Errorf("raw image %dx%d needs %d bytes, got %d", w, h, w*h*bpp, len(raw))
		}
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := 0; i < w*h; i++ {
			copy(img.Pix[i*4:i*4+3], raw[i*bpp:i*bpp+3])
			if bpp == 4 {
				img.Pix[i*4+3] = raw[i*4+3]
			} else {
				img.Pix[i*4+3] = 0xff
			}
		}
		return img, nil
	case 100:
		// Decode allocates the whole image from the size in the header,
		// before it reads any pixels.
		conf, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		if tooLarge(conf.Width, conf.Height) {
			return nil, errTooLarge
		}
		return png.Decode(bytes.NewReader(raw))
	default:
		return nil, fmt.Errorf("format %d not supported", f)
	}
}

// maxPixels bounds the size of an image: kitty's limit on the data of one
// image, in RGBA.
const maxPixels = maxShmRead / 4

var errTooLarge = fmt.Errorf("image larger than %d pixels", maxPixels)

// tooLarge reports whether a w x h image has more than maxPixels, for any
// w and h: their product may overflow.
func tooLarge(w, h int) bool {
	return w > maxPixels || h > maxPixels || w > 0 && h > 0 && w > maxPixels/h
}

// load returns the image data of a transmission: the payload itself
// (t=d) or what the shared memory object it names holds (t=s).
func load(c map[string]string, payload []byte) ([]byte, error) {
	if direct(c) {
		return decodeBase64(payload)
	}
	if m := c["t"]; m != "s" {
		return nil, fmt.Errorf("transmission medium %q not supported", m)
	}
	name, err := shmName(payload)
	if err != nil {
		return nil, err
	}
	return readShm(name, num(c, "S"), num(c, "O"), readLimit(c))
}

// readLimit is how much of a file or shared memory object is worth
// reading: the size of raw data, or kitty's limit for anything else
// (PNG).
func readLimit(c map[string]string) int {
	bpp := 0
	switch num(c, "f") {
	case 0, 32:
		bpp = 4
	case 24:
		bpp = 3
	}
	w, h := num(c, "s"), num(c, "v")
	if bpp == 0 || c["o"] != "" || w <= 0 || h <= 0 || w > maxShmRead || h > maxShmRead {
		return maxShmRead
	}
	return min(w*h*bpp, maxShmRead)
}

func decodeBase64(payload []byte) ([]byte, error) {
	raw := make([]byte, base64.StdEncoding.DecodedLen(len(payload)))
	n, err := base64.StdEncoding.Decode(raw, bytes.TrimRight(payload, "\r\n"))
	if err != nil {
		// Some writers drop the padding: without it, the data may be a
		// byte longer than StdEncoding.DecodedLen has room for.
		p := bytes.TrimRight(payload, "=\r\n")
		raw = make([]byte, base64.RawStdEncoding.DecodedLen(len(p)))
		n, err = base64.RawStdEncoding.Decode(raw, p)
		if err != nil {
			return nil, err
		}
	}
	return raw[:n], nil
}

// place puts image i at the cursor, replacing the placement with the same
// (i, p): an update moves it without flicker.
func (t *Terminal) place(c map[string]string) {
	id := uint32(num(c, "i"))
	if _, ok := t.images[id]; !ok {
		if num(c, "q") < 2 {
			t.respond(c, "ENOENT:image not found")
		}
		return
	}
	k := key{id, uint32(num(c, "p"))}
	p := t.placements[k]
	if p == nil {
		t.order++
		p = &Placement{Image: id, ID: k.placement, order: t.order}
		t.placements[k] = p
	}
	p.Row, p.Col = t.row, t.col
	p.Cols, p.Rows, p.Z = num(c, "c"), num(c, "r"), num(c, "z")
	p.X, p.Y, p.W, p.H = num(c, "x"), num(c, "y"), num(c, "w"), num(c, "h")
	p.Virtual = c["U"] == "1"
	t.changed = true
}

func (t *Terminal) delete(c map[string]string) {
	d := c["d"]
	if d == "" {
		d = "a"
	}
	free := d == strings.ToUpper(d)
	// With an uppercase d, the images deleted placements belong to are
	// freed too, unless they have others.
	matched := map[uint32]bool{}
	switch strings.ToLower(d) {
	case "a": // all placements on screen: virtual ones are not on it
		for k, p := range t.placements {
			if !p.Virtual {
				delete(t.placements, k)
				matched[k.image] = true
			}
		}
	case "i": // placements of image i (only placement p, if given)
		id, pid := uint32(num(c, "i")), uint32(num(c, "p"))
		for k := range t.placements {
			if k.image == id && (pid == 0 || k.placement == pid) {
				delete(t.placements, k)
				matched[id] = true
			}
		}
		if pid == 0 {
			matched[id] = true // also an image never placed
		}
	default:
		return // other selectors (by cell, z, ...) are not used by Neovim
	}
	if free {
		t.freeUnused(matched)
	}
	t.changed = true
}

// freeUnused frees those of the images ids that have no placement. Other
// images without one stay: they may have been transmitted to be placed
// later.
func (t *Terminal) freeUnused(ids map[uint32]bool) {
	used := t.placed()
	for id := range ids {
		if !used[id] {
			delete(t.images, id)
		}
	}
}

// storageQuota is how many bytes of images, as RGBA, are kept before
// those not placed anywhere are freed (kitty's limit).
var storageQuota = 320 << 20

// applyQuota frees the images without a placement, except the new image
// added, when all images together exceed storageQuota. vim.ui.img.del()
// needs it: it deletes with d=i, which keeps the image, and never uses
// that id again. Images on the screen are never freed.
func (t *Terminal) applyQuota(added uint32) {
	total := 0
	for _, img := range t.images {
		b := img.Bounds()
		total += 4 * b.Dx() * b.Dy()
	}
	if total <= storageQuota {
		return
	}
	used := t.placed()
	for id := range t.images {
		if id != added && !used[id] {
			delete(t.images, id)
		}
	}
}

// placed returns the ids of the images that have placements.
func (t *Terminal) placed() map[uint32]bool {
	ids := map[uint32]bool{}
	for k := range t.placements {
		ids[k.image] = true
	}
	return ids
}

func (t *Terminal) respond(c map[string]string, status string) {
	var b strings.Builder
	b.WriteString("\x1b_G")
	if i := c["i"]; i != "" {
		b.WriteString("i=" + i)
		if p := c["p"]; p != "" {
			b.WriteString(",p=" + p)
		}
	}
	b.WriteString(";" + status + "\x1b\\")
	t.responses = append(t.responses, b.String())
}

// TakeResponses returns the replies a terminal would write back (for
// nvim_ui_term_event "termresponse") and forgets them.
func (t *Terminal) TakeResponses() []string {
	r := t.responses
	t.responses = nil
	return r
}

// TakeChanged reports whether images or placements changed since the last
// call.
func (t *Terminal) TakeChanged() bool {
	c := t.changed
	t.changed = false
	return c
}

// Image returns the image with the given id.
func (t *Terminal) Image(id uint32) image.Image { return t.images[id] }

// Placements returns the placements that have a position on the grid
// (not the virtual ones) in drawing order: by Z, then by age.
func (t *Terminal) Placements() []Placement {
	ps := make([]Placement, 0, len(t.placements))
	for _, p := range t.placements {
		if !p.Virtual {
			ps = append(ps, *p)
		}
	}
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Z != ps[j].Z {
			return ps[i].Z < ps[j].Z
		}
		return ps[i].order < ps[j].order
	})
	return ps
}

// Scroll moves the placements whose top-left cell lies in the region
// [top, bot) x [left, right) up by rows (down if negative), as the text in
// it moves. Placements that leave the region are deleted, like the text.
func (t *Terminal) Scroll(top, bot, left, right, rows int) {
	if rows == 0 {
		return
	}
	for k, p := range t.placements {
		if p.Virtual || p.Row < top || p.Row >= bot || p.Col < left || p.Col >= right {
			continue
		}
		p.Row -= rows
		if p.Row < top || p.Row >= bot {
			delete(t.placements, k)
		}
		t.changed = true
	}
}

// Clear deletes every placement on the screen (the images and the
// virtual placements stay), as when the whole screen is cleared.
func (t *Terminal) Clear() {
	for k, p := range t.placements {
		if !p.Virtual {
			delete(t.placements, k)
			t.changed = true
		}
	}
}

// Virtual returns the virtual placement p of image id. With p == 0 it
// returns any virtual placement of the image (the protocol leaves the
// choice to the terminal): the oldest.
func (t *Terminal) Virtual(id, p uint32) (Placement, bool) {
	if p != 0 {
		v := t.placements[key{id, p}]
		if v == nil || !v.Virtual {
			return Placement{}, false
		}
		return *v, true
	}
	var found *Placement
	for k, v := range t.placements {
		if k.image == id && v.Virtual && (found == nil || v.order < found.order) {
			found = v
		}
	}
	if found == nil {
		return Placement{}, false
	}
	return *found, true
}

// HasVirtual reports whether there is any virtual placement: if not, the
// grid need not be searched for placeholder cells.
func (t *Terminal) HasVirtual() bool {
	for _, p := range t.placements {
		if p.Virtual {
			return true
		}
	}
	return false
}

func num(c map[string]string, k string) int {
	v, _ := strconv.Atoi(c[k])
	return v
}
