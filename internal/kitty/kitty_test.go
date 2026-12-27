package kitty

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
)

// The sequences below are what runtime/lua/vim/ui/img/_kitty.lua writes.

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x * 10), uint8(y * 10), 200, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func seq(control, payload string) string {
	s := "\x1b_G" + control
	if payload != "" {
		s += ";" + payload
	}
	return s + "\x1b\\"
}

// transmit splits like vim.ui.img: 4096 base64 bytes per chunk.
func transmit(id int, data []byte, chunk int) []string {
	enc := base64.StdEncoding.EncodeToString(data)
	var out []string
	for pos := 0; pos < len(enc); pos += chunk {
		end := min(pos+chunk, len(enc))
		m := "1"
		if end >= len(enc) {
			m = "0"
		}
		c := "m=" + m
		if pos == 0 {
			c = fmt.Sprintf("f=100,a=t,t=d,i=%d,q=2,m=%s", id, m)
		}
		out = append(out, seq(c, enc[pos:end]))
	}
	return out
}

func place(img, placement, row, col int, extra string) string {
	c := fmt.Sprintf("a=p,i=%d,p=%d,C=1,q=2", img, placement)
	if extra != "" {
		c += "," + extra
	}
	return "\x1b7\x1b[?25l" + fmt.Sprintf("\x1b[%d;%dH", row, col) + seq(c, "") + "\x1b8\x1b[?25h"
}

func feedAll(term *Terminal, parts ...string) {
	for _, p := range parts {
		term.Feed([]byte(p))
	}
}

func TestSetUpdateDelete(t *testing.T) {
	term := New()
	data := pngBytes(t, 40, 30)
	feedAll(term, transmit(31, data, 64)...) // many chunks
	if term.Image(31) == nil {
		t.Fatal("image 31 not loaded")
	}
	if b := term.Image(31).Bounds(); b.Dx() != 40 || b.Dy() != 30 {
		t.Fatalf("image size %v", b)
	}
	if len(term.Placements()) != 0 {
		t.Fatal("a=t must not display")
	}

	term.Feed([]byte(place(31, 32, 5, 10, "c=8,r=4,z=50")))
	ps := term.Placements()
	if len(ps) != 1 {
		t.Fatalf("placements %+v", ps)
	}
	want := Placement{Image: 31, ID: 32, Row: 4, Col: 9, Cols: 8, Rows: 4, Z: 50}
	if got := ps[0]; got.Image != want.Image || got.ID != want.ID || got.Row != want.Row ||
		got.Col != want.Col || got.Cols != want.Cols || got.Rows != want.Rows || got.Z != want.Z {
		t.Errorf("placement %+v, want %+v", got, want)
	}
	if !term.TakeChanged() || term.TakeChanged() {
		t.Error("TakeChanged")
	}

	// vim.ui.img.set(id, opts): the same ids, a new position.
	term.Feed([]byte(place(31, 32, 8, 12, "c=8,r=4,z=50")))
	ps = term.Placements()
	if len(ps) != 1 || ps[0].Row != 7 || ps[0].Col != 11 {
		t.Errorf("updated placement %+v", ps)
	}

	term.Feed([]byte(seq("a=d,d=i,i=31,q=2", "")))
	if len(term.Placements()) != 0 {
		t.Error("d=i left placements")
	}
	if len(term.TakeResponses()) != 0 {
		t.Error("q=2 must suppress responses")
	}
}

// The source rectangle is cut to the image, whatever the client sends.
func TestSourceRect(t *testing.T) {
	const huge = "9223372036854775807"
	b := image.Rect(10, 20, 50, 50) // 40x30, not at the origin
	for _, c := range []struct {
		keys string
		want image.Rectangle
	}{
		{"", b},
		{"x=0,y=0,w=0,h=0", b},
		{"x=8,y=6,w=4,h=3", image.Rect(18, 26, 22, 29)},
		{"y=6", image.Rect(10, 26, 50, 50)},
		{"w=4", image.Rect(10, 20, 14, 50)},
		{"x=30,w=20", image.Rect(40, 20, 50, 50)},
		{"x=1,y=1,w=" + huge + ",h=" + huge, image.Rect(11, 21, 50, 50)},
		{"x=40", image.Rectangle{}},
		{"y=" + huge, image.Rectangle{}},
	} {
		term := New()
		feedAll(term, transmit(1, pngBytes(t, 40, 30), 4096)...)
		term.Feed([]byte(place(1, 2, 1, 1, c.keys)))
		got := term.Placements()[0].Source(b)
		if got != c.want && !(got.Empty() && c.want.Empty()) {
			t.Errorf("%q: %v, want %v", c.keys, got, c.want)
		}
	}

	// An update without the keys shows the whole image again.
	term := New()
	feedAll(term, transmit(1, pngBytes(t, 40, 30), 4096)...)
	feedAll(term, place(1, 2, 1, 1, "y=6"), place(1, 2, 1, 1, ""))
	if got := term.Placements()[0].Source(b); got != b {
		t.Errorf("after an update: %v, want %v", got, b)
	}
}

func TestDeleteAll(t *testing.T) {
	term := New()
	data := pngBytes(t, 4, 4)
	feedAll(term, transmit(1, data, 4096)...)
	feedAll(term, transmit(2, data, 4096)...)
	feedAll(term, place(1, 10, 1, 1, ""), place(2, 20, 3, 3, ""))
	term.Feed([]byte(seq("a=d,d=A,q=2", "")))
	if len(term.Placements()) != 0 || term.Image(1) != nil || term.Image(2) != nil {
		t.Error("d=A must delete placements and free images")
	}
}

// vim.ui.img._supported sends a=q without q and waits for i=<id>;OK.
func TestQuery(t *testing.T) {
	term := New()
	term.Feed([]byte(seq("a=q,i=4242,s=1,v=1", "")))
	r := term.TakeResponses()
	if len(r) != 1 || r[0] != "\x1b_Gi=4242;OK\x1b\\" {
		t.Errorf("responses %q", r)
	}
}

// Sequences may be split anywhere between ui_send events, and everything
// that is not a graphics command must be skipped: DA1 queries, OSC 9;4
// progress, kitty's multiple cursor shapes.
func TestSplitAndForeignSequences(t *testing.T) {
	term := New()
	data := pngBytes(t, 8, 8)
	stream := "\x1b[c" + "\x1b]9;4;1;50\x1b\\" + "\x1b]0;title\x07" + "\x1b[>0;4 q" + "plain text" +
		strings.Join(transmit(7, data, 4096), "") + place(7, 8, 2, 3, "")
	for i := 0; i < len(stream); i += 5 {
		term.Feed([]byte(stream[i:min(i+5, len(stream))]))
	}
	ps := term.Placements()
	if len(ps) != 1 || ps[0].Row != 1 || ps[0].Col != 2 {
		t.Errorf("placements %+v", ps)
	}
}

// Placements move with the text, and leave with it.
func TestScroll(t *testing.T) {
	term := New()
	feedAll(term, transmit(1, pngBytes(t, 4, 4), 4096)...)
	feedAll(term, place(1, 10, 5, 1, ""), place(1, 11, 2, 1, ""), place(1, 12, 5, 30, ""))
	term.Scroll(1, 10, 0, 20, 2) // rows 1..9, columns 0..19, up by 2
	got := map[uint32][2]int{}
	for _, p := range term.Placements() {
		got[p.ID] = [2]int{p.Row, p.Col}
	}
	if got[10] != [2]int{2, 0} {
		t.Errorf("placement in the region: %v, want row 2", got[10])
	}
	if _, ok := got[11]; ok {
		t.Errorf("placement scrolled out of the region still exists: %v", got[11])
	}
	if got[12] != [2]int{4, 29} {
		t.Errorf("placement outside the columns moved: %v", got[12])
	}
	term.Scroll(0, 10, 0, 40, -3) // down by 3
	for _, p := range term.Placements() {
		if p.ID == 10 && p.Row != 5 {
			t.Errorf("scrolled down: row %d, want 5", p.Row)
		}
	}
}

func TestRawRGBA(t *testing.T) {
	term := New()
	raw := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 255, 0, 255, 0, 128})
	term.Feed([]byte(seq("a=T,f=32,s=2,v=1,i=5,q=2", raw)))
	img := term.Image(5)
	if img == nil || img.Bounds().Dx() != 2 {
		t.Fatalf("raw image %v", img)
	}
	if r, g, _, _ := img.At(0, 0).RGBA(); r != 0xffff || g != 0 {
		t.Errorf("pixel 0 = %v", img.At(0, 0))
	}
	if len(term.Placements()) != 1 {
		t.Error("a=T must display")
	}
}

func TestBadDataReported(t *testing.T) {
	term := New()
	term.Feed([]byte(seq("a=t,f=100,i=9", base64.StdEncoding.EncodeToString([]byte("not a png")))))
	if term.Image(9) != nil {
		t.Error("garbage loaded")
	}
	if r := term.TakeResponses(); len(r) != 1 || !strings.Contains(r[0], "EINVAL") {
		t.Errorf("responses %q", r)
	}
}

// vim.ui.img asks the cell size with CSI 16t; it is answered once known.
func TestCellSizeQuery(t *testing.T) {
	term := New()
	term.Feed([]byte("\x1b[16t"))
	if r := term.TakeResponses(); len(r) != 0 {
		t.Fatalf("answered %q before the cell size is known", r)
	}
	term.SetCellSize(10, 21)
	feedAll(term, "\x1b[1", "6t", "\x1b[18t", "\x1b[14t")
	r := term.TakeResponses()
	if len(r) != 1 || r[0] != "\x1b[6;21;10t" {
		t.Fatalf("responses %q, want only the cell size", r)
	}
}

// Virtual placements (U=1) have no position: they are not drawn as
// placements, do not scroll, and survive deleting what is on the screen.
func TestVirtualPlacement(t *testing.T) {
	term := New()
	feedAll(term, transmit(5, pngBytes(t, 4, 4), 4096)...)
	term.Feed([]byte(seq("a=p,U=1,i=5,p=3,c=6,r=2,q=2", "")))
	feedAll(term, place(5, 9, 2, 2, ""))
	if ps := term.Placements(); len(ps) != 1 || ps[0].ID != 9 {
		t.Fatalf("placements %+v, want only the direct one", ps)
	}
	v, ok := term.Virtual(5, 3)
	if !ok || !v.Virtual || v.Cols != 6 || v.Rows != 2 {
		t.Fatalf("virtual placement %+v, %v", v, ok)
	}
	if v, ok := term.Virtual(5, 0); !ok || v.ID != 3 {
		t.Fatalf("any virtual placement of 5: %+v, %v", v, ok)
	}
	if _, ok := term.Virtual(5, 9); ok {
		t.Fatal("a direct placement found as virtual")
	}
	term.Scroll(0, 10, 0, 10, 5)
	term.Clear()
	term.Feed([]byte(seq("a=d,d=A,q=2", "")))
	if _, ok := term.Virtual(5, 3); !ok || term.Image(5) == nil {
		t.Fatal("scrolling or deleting the screen's placements removed the virtual one")
	}
	if !term.HasVirtual() {
		t.Fatal("HasVirtual = false")
	}
	term.Feed([]byte(seq("a=d,d=I,i=5,q=2", "")))
	if _, ok := term.Virtual(5, 3); ok || term.Image(5) != nil || term.HasVirtual() {
		t.Fatal("d=I did not delete the virtual placement and the image")
	}
}

func TestPlaceholder(t *testing.T) {
	ph := func(marks ...rune) string { return string(PlaceholderRune) + string(marks) }
	const r0, r1, r2 = 0x0305, 0x030D, 0x030E
	for _, c := range []struct {
		name   string
		text   string
		fg, ul uint32
		prev   *Tile
		want   Tile
		ok     bool
	}{
		{"not a placeholder", "a", 42, 0, nil, Tile{}, false},
		{"row and column", ph(r1, r2), 42, 0, nil, Tile{Image: 42, Row: 1, Col: 2}, true},
		{"high byte of the id", ph(r0, r1, r2), 42, 7, nil, Tile{Image: 42 | 2<<24, Placement: 7, Row: 0, Col: 1}, true},
		{"24-bit id", ph(r0, r0), 0x123456, 0, nil, Tile{Image: 0x123456}, true},
		{"bare after a placeholder", ph(), 42, 0, &Tile{Image: 42 | 2<<24, Row: 1, Col: 4}, Tile{Image: 42 | 2<<24, Row: 1, Col: 5}, true},
		{"bare, other image on the left", ph(), 42, 0, &Tile{Image: 43, Row: 1, Col: 4}, Tile{}, false},
		{"bare, other placement on the left", ph(), 42, 1, &Tile{Image: 42, Row: 1, Col: 4}, Tile{}, false},
		{"bare, first", ph(), 42, 0, nil, Tile{}, false},
		{"row only, first", ph(r1), 42, 0, nil, Tile{Image: 42, Row: 1}, true},
		{"row only, same row", ph(r1), 42, 0, &Tile{Image: 42, Row: 1, Col: 0}, Tile{Image: 42, Row: 1, Col: 1}, true},
		{"row only, other row", ph(r2), 42, 0, &Tile{Image: 42, Row: 1, Col: 3}, Tile{Image: 42, Row: 2}, true},
		{"row and column, next column", ph(r1, r2), 42, 0, &Tile{Image: 42 | 3<<24, Row: 1, Col: 1}, Tile{Image: 42 | 3<<24, Row: 1, Col: 2}, true},
		{"row and column, not next", ph(r1, r2), 42, 0, &Tile{Image: 42 | 3<<24, Row: 1, Col: 0}, Tile{Image: 42, Row: 1, Col: 2}, true},
		{"other combining marks ignored", ph(r1, r2, 0x0300), 42, 0, nil, Tile{Image: 42, Row: 1, Col: 2}, true},
	} {
		got, ok := Placeholder(c.text, c.fg, c.ul, c.prev)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	if len(diacritics) != 297 || diacritics[0] != 0x0305 || diacritics[296] != 0x1D244 {
		t.Errorf("diacritics: %d, first %U, last %U", len(diacritics), diacritics[0], diacritics[len(diacritics)-1])
	}
}

// Base64 without its padding (kitten icat writes so): a 1x1 RGBA image in
// 6 characters needs 4 bytes, one more than the decoding of the padded
// form has room for.
func TestUnpaddedPayload(t *testing.T) {
	term := New()
	term.Feed([]byte(seq("f=32,s=1,v=1,a=t,t=d,i=3,q=2", "/wAA/w")))
	img := term.Image(3)
	if img == nil {
		t.Fatalf("not loaded: %q", term.TakeResponses())
	}
	if r, g, b, a := img.At(0, 0).RGBA(); r != 0xffff || g != 0 || b != 0 || a != 0xffff {
		t.Errorf("pixel %x %x %x %x", r, g, b, a)
	}
}

// A size that no data could fill is refused before anything of that size
// is allocated. The product of the first two overflows to 0, which made
// image.NewNRGBA panic.
func TestTooLarge(t *testing.T) {
	data := pngBytes(t, 1, 1)
	// The header chunk starts at 12; the width and the height follow.
	binary.BigEndian.PutUint32(data[16:], 1<<20)
	binary.BigEndian.PutUint32(data[20:], 1<<20)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	for _, c := range []struct{ control, payload string }{
		{"s=4294967296,v=4294967296", ""},
		{"f=24,s=2147483648,v=2147483648", ""},
		{"s=99999999999999999999,v=2", ""},
		{"f=100", base64.StdEncoding.EncodeToString(data)},
	} {
		term := New()
		term.Feed([]byte(seq("a=t,i=1,"+c.control, c.payload)))
		r := term.TakeResponses()
		if len(r) != 1 || !strings.Contains(r[0], "EINVAL:image larger") || term.Image(1) != nil {
			t.Errorf("%s: responses %q", c.control, r)
		}
	}
}

// rgba is a 1x1 raw image.
var rgba = base64.StdEncoding.EncodeToString(make([]byte, 4))

// d=I and d=A free the images whose placements they delete, not others
// that were transmitted and are not placed yet.
func TestDeleteFreesOnlyMatched(t *testing.T) {
	for _, c := range []struct {
		del  string
		left []uint32
	}{
		{"d=I,i=2", []uint32{1, 3}},
		{"d=I,i=1", []uint32{2, 3}},        // never placed
		{"d=I,i=3,p=7", []uint32{1, 2, 3}}, // has another placement
		{"d=A", []uint32{1}},
		{"d=i,i=2", []uint32{1, 2, 3}},
	} {
		term := New()
		feedAll(term, seq("a=t,i=1,s=1,v=1,q=2", rgba), seq("a=T,i=2,s=1,v=1,q=2", rgba),
			seq("a=T,i=3,p=7,s=1,v=1,q=2", rgba), seq("a=p,i=3,p=8,q=2", ""), seq("a=d,"+c.del, ""))
		var left []uint32
		for id := uint32(1); id <= 3; id++ {
			if term.Image(id) != nil {
				left = append(left, id)
			}
		}
		if !slices.Equal(left, c.left) {
			t.Errorf("%s left images %v, want %v", c.del, left, c.left)
		}
	}
}

// Commands after a transmission that was cut short are not its data.
func TestInterruptedTransmission(t *testing.T) {
	term := New()
	feedAll(term, seq("a=t,i=1,s=1,v=1,q=2", rgba),
		seq("a=t,f=100,i=2,q=2,m=1", "AAAA"), // no more chunks
		place(1, 5, 2, 3, ""))
	if p := term.Placements(); len(p) != 1 || p[0].Image != 1 {
		t.Fatalf("placements %+v, want image 1", p)
	}
	term.Feed([]byte(seq("a=d,d=i,i=1", "")))
	if p := term.Placements(); len(p) != 0 {
		t.Errorf("placements %+v after deleting", p)
	}
	feedAll(term, transmit(3, pngBytes(t, 8, 8), 16)...)
	if term.Image(3) == nil {
		t.Error("the next image was not loaded")
	}
}

// Deleted images (d=i, as vim.ui.img.del() sends) do not pile up.
func TestStorageQuota(t *testing.T) {
	defer func(q int) { storageQuota = q }(storageQuota)
	storageQuota = 4 * 3 // three 1x1 images
	term := New()
	load := func(id int) { term.Feed([]byte(seq(fmt.Sprintf("a=t,i=%d,s=1,v=1,q=2", id), rgba))) }
	load(1)
	term.Feed([]byte(place(1, 5, 1, 1, "")))
	load(2)
	feedAll(term, place(2, 6, 1, 1, ""), seq("a=d,d=i,i=2", ""))
	load(3)
	if term.Image(2) == nil {
		t.Error("image 2 freed within the quota")
	}
	load(4) // one too many
	for id, want := range map[uint32]bool{1: true, 2: false, 3: false, 4: true} {
		if got := term.Image(id) != nil; got != want {
			t.Errorf("image %d kept = %v, want %v", id, got, want)
		}
	}
}
