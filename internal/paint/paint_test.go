package paint

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/Shougo/ng/internal/font"
	"github.com/Shougo/ng/internal/kitty"
	"github.com/Shougo/ng/internal/screen"
)

func loadFont(t *testing.T) *font.Set {
	t.Helper()
	f, err := font.NewSet("Courier 10 Pitch,monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	t.Cleanup(f.Close)
	return f
}

func redraw(t *testing.T, s *screen.Screen, events ...[]any) {
	t.Helper()
	params := make([]any, len(events))
	for i, e := range events {
		params[i] = e
	}
	if _, err := s.HandleRedraw(params); err != nil {
		t.Fatal(err)
	}
}

func gridLine(row int64, cells ...string) []any {
	cs := []any{}
	for _, c := range cells {
		cs = append(cs, []any{c})
	}
	return []any{"grid_line", []any{int64(1), row, int64(0), cs, false}}
}

// paintAll renders the whole screen from scratch.
func paintAll(s *screen.Screen, f *font.Set) *ImagePainter {
	p := NewImagePainter(s.Width*f.CellW, s.Height*f.CellH)
	for r := 0; r < s.Height; r++ {
		Row(p, s, f, r)
	}
	return p
}

func dump(t *testing.T, name string, p *ImagePainter) {
	dir := os.Getenv("NG_PAINT_DUMP")
	if dir == "" {
		return
	}
	f, err := os.Create(dir + "/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, p.Img)
}

// Repainting only the dirty rows after an SKK conversion must give exactly
// the same pixels as painting the final state from scratch. This is the
// bug that makes neovim-qt drop halves of characters.
func TestIncrementalRepaintMatchesFullPaint(t *testing.T) {
	f := loadFont(t)
	s := screen.New(16, 3)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xd0d0d0), int64(0x101010), int64(-1), int64(0), int64(0)}},
		gridLine(0, "▽", "か", "", "ん", "", "じ", "", "で", "", "す"),
		gridLine(1, "a", "b", "c"),
	)
	s.TakeDirty()
	p := paintAll(s, f)
	dump(t, "before", p)

	redraw(t, s, gridLine(0, "漢", "", "字", "", "で", "", "す", " ", " ", " "))
	for _, r := range s.TakeDirty() {
		Row(p, s, f, r)
	}
	want := paintAll(s, f)
	dump(t, "after-incremental", p)
	dump(t, "after-full", want)
	if !bytes.Equal(p.Img.Pix, want.Img.Pix) {
		t.Error("incremental repaint differs from a full repaint (fragments left behind)")
	}
}

func TestScrollRepaintMatchesFullPaint(t *testing.T) {
	f := loadFont(t)
	s := screen.New(8, 4)
	for r := range int64(4) {
		redraw(t, s, gridLine(r, "日", "", "本", "", string(rune('a'+r))))
	}
	s.TakeDirty()
	p := paintAll(s, f)
	redraw(t, s,
		[]any{"grid_scroll", []any{int64(1), int64(0), int64(4), int64(0), int64(8), int64(1), int64(0)}},
		gridLine(3, "x", "y", "z", " ", " ", " ", " ", " "))
	for _, r := range s.TakeDirty() {
		Row(p, s, f, r)
	}
	if !bytes.Equal(p.Img.Pix, paintAll(s, f).Img.Pix) {
		t.Error("scroll repaint differs from a full repaint")
	}
}

// With attr_id 0 the block cursor swaps the colors of the cell under it,
// so the character stays readable (the GVim Cursor highlight issue).
func TestCursorSwapsColors(t *testing.T) {
	f := loadFont(t)
	s := screen.New(4, 1)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(-1), int64(0), int64(0)}},
		gridLine(0, "M"),
		[]any{"grid_cursor_goto", []any{int64(1), int64(0), int64(0)}},
	)
	p := paintAll(s, f)
	Cursor(p, s, f, true)
	dump(t, "cursor", p)
	// The cell background is now white and the glyph black: the center
	// pixel of the glyph's stem area must not be white everywhere.
	white, dark := 0, 0
	for y := 0; y < f.CellH; y++ {
		for x := 0; x < f.CellW; x++ {
			c := p.Img.RGBAAt(x, y)
			if c.R == 0xff {
				white++
			} else if c.R < 0x80 {
				dark++
			}
		}
	}
	if white == 0 || dark == 0 {
		t.Errorf("cursor cell not inverted: white=%d dark=%d", white, dark)
	}
}

func TestCursorOnRightHalfOfWideChar(t *testing.T) {
	f := loadFont(t)
	s := screen.New(4, 1)
	redraw(t, s, gridLine(0, "漢", ""),
		[]any{"grid_cursor_goto", []any{int64(1), int64(0), int64(1)}})
	p := NewImagePainter(s.Width*f.CellW, f.CellH)
	rec := &recorder{}
	Cursor(rec, s, f, true)
	if len(rec.rects) == 0 || rec.rects[0][0] != 0 || rec.rects[0][2] != 2*f.CellW {
		t.Errorf("cursor rect %v, want x=0 w=%d", rec.rects, 2*f.CellW)
	}
	_ = p
}

func loadFontB() (*font.Set, error) {
	return font.NewSet("Courier 10 Pitch,monospace:h11", "", 96, 0)
}

type recorder struct {
	rects  [][4]int
	colors []screen.Color
	glyphs int
}

func (r *recorder) FillRect(x, y, w, h int, c screen.Color) {
	r.rects = append(r.rects, [4]int{x, y, w, h})
	r.colors = append(r.colors, c)
}
func (r *recorder) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) { r.glyphs++ }

func TestDecorationsStayInRow(t *testing.T) {
	f := loadFont(t)
	s := screen.New(6, 3)
	redraw(t, s,
		[]any{"hl_attr_define",
			[]any{int64(1), map[string]any{"undercurl": true, "special": int64(0xff0000)}, map[string]any{}, []any{}},
			[]any{int64(2), map[string]any{"underdouble": true}, map[string]any{}, []any{}},
			[]any{int64(3), map[string]any{"strikethrough": true, "underdotted": true}, map[string]any{}, []any{}}},
		[]any{"grid_line",
			[]any{int64(1), int64(1), int64(0), []any{[]any{"a", int64(1), int64(2)}, []any{"b", int64(2), int64(2)}, []any{"c", int64(3), int64(2)}}, false}},
	)
	rec := &recorder{}
	Row(rec, s, f, 1)
	for _, r := range rec.rects {
		if r[1] < f.CellH || r[1]+r[3] > 2*f.CellH {
			t.Errorf("rect %v leaves row 1 (%d..%d)", r, f.CellH, 2*f.CellH)
		}
	}
}

// Decorations end with the grid: what is drawn right of it stays there,
// as repainting a row does not clear the padding.
func TestDecorationsStayInGrid(t *testing.T) {
	for size := 8; size <= 40; size++ {
		f, err := font.NewSet(fmt.Sprintf("DejaVu Sans Mono,monospace:h%d", size), "", 96, 0)
		if err != nil {
			t.Skip(err)
		}
		for _, name := range []string{"underline", "undercurl", "underdouble", "underdotted", "underdashed", "overline", "strikethrough"} {
			s := screen.New(1, 1)
			redraw(t, s,
				[]any{"hl_attr_define", []any{int64(1), map[string]any{name: true}, map[string]any{}, []any{}}},
				[]any{"grid_line", []any{int64(1), int64(0), int64(0), []any{[]any{"a", int64(1)}}, false}})
			rec := &recorder{}
			Row(rec, s, f, 0)
			for _, r := range rec.rects {
				if r[0]+r[2] > f.CellW {
					t.Errorf("%s at %dpt: rect %v leaves the cell (%d wide)", name, size, r, f.CellW)
				}
			}
		}
		f.Close()
	}
}

// Overline is a line at the top of the cell in the text color, also with
// a 'special' color set.
func TestOverline(t *testing.T) {
	f := loadFont(t)
	s := screen.New(2, 2)
	redraw(t, s,
		[]any{"hl_attr_define",
			[]any{int64(1), map[string]any{"overline": true, "foreground": int64(0x00ff00), "special": int64(0xff0000)}, map[string]any{}, []any{}}},
		[]any{"grid_line", []any{int64(1), int64(1), int64(0), []any{[]any{"a", int64(1)}}, false}},
	)
	if !s.Attr(1).Overline {
		t.Fatal("overline not parsed")
	}
	rec := &recorder{}
	Row(rec, s, f, 1)
	found := false
	for i, r := range rec.rects {
		if r[0] == 0 && r[1] == f.CellH && r[2] == f.CellW && r[3] < f.CellH {
			found = true
			if rec.colors[i] != 0x00ff00 {
				t.Errorf("overline color %06x, want the text color", rec.colors[i])
			}
		}
	}
	if !found {
		t.Errorf("no overline at the top of the cell: %v", rec.rects)
	}
}

// Concealed text draws its background only, also under a block cursor.
func TestConceal(t *testing.T) {
	f := loadFont(t)
	s := screen.New(3, 1)
	redraw(t, s,
		[]any{"hl_attr_define",
			[]any{int64(1), map[string]any{"conceal": true, "underline": true, "background": int64(0x0000ff)}, map[string]any{}, []any{}}},
		[]any{"grid_line", []any{int64(1), int64(0), int64(0), []any{[]any{"a", int64(1)}, []any{"b", int64(0)}}, false}},
	)
	if !s.Attr(1).Conceal {
		t.Fatal("conceal not parsed")
	}
	rec := &recorder{}
	Row(rec, s, f, 0)
	if rec.glyphs != 1 {
		t.Errorf("%d glyphs drawn, want only the unconcealed one", rec.glyphs)
	}
	for i, r := range rec.rects {
		if r[0] == 0 && rec.colors[i] != 0x0000ff {
			t.Errorf("concealed cell got %v in %06x, want its background only", r, rec.colors[i])
		}
	}
	rec = &recorder{}
	Cursor(rec, s, f, true)
	if rec.glyphs != 0 {
		t.Error("the cursor shows the concealed text")
	}
}

// A Nerd Font icon followed by a blank cell overflows into it, as in a
// terminal; followed by text it is shrunk into its own cell.
func TestWideSymbolOverflow(t *testing.T) {
	f, err := font.NewSet("UDEV Gothic NF:h12", "", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	if !f.Glyph("", 0, 1).Wide {
		t.Skip("font has no wide Nerd Font icons")
	}
	s := screen.New(4, 2)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(0xff0000), int64(0), int64(0)}},
		gridLine(0, "", " ", "x", " "),
		gridLine(1, "", "x", " ", " "))
	p := paintAll(s, f)
	dump(t, "wide_symbol", p)
	ink := func(row, col int) int {
		n := 0
		for y := row * f.CellH; y < (row+1)*f.CellH; y++ {
			for x := col * f.CellW; x < (col+1)*f.CellW; x++ {
				if r, _, _, _ := p.Img.At(x, y).RGBA(); r > 0x8000 {
					n++
				}
			}
		}
		return n
	}
	if ink(0, 1) == 0 {
		t.Error("icon before a blank cell does not overflow into it")
	}
	// Row 1: the icon must stay in its cell; cell 1 holds only the "x".
	s2 := screen.New(4, 1)
	redraw(t, s2,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(0xff0000), int64(0), int64(0)}},
		gridLine(0, " ", "x", " ", " "))
	p2 := paintAll(s2, f)
	xOnly := 0
	for y := 0; y < f.CellH; y++ {
		for x := f.CellW; x < 2*f.CellW; x++ {
			if r, _, _, _ := p2.Img.At(x, y).RGBA(); r > 0x8000 {
				xOnly++
			}
		}
	}
	if got := ink(1, 1); got != xOnly {
		t.Errorf("icon before text spills into the text's cell (%d lit pixels, %d from the x alone)", got, xOnly)
	}
}

// An image placed with vim.ui.img's sequences fills its cells over the
// text and is clipped to the grid.
func TestImages(t *testing.T) {
	f := loadFont(t)
	s := screen.New(10, 4)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(0xff0000), int64(0), int64(0)}},
		gridLine(0, "a", "b", "c"))
	// A 2x2 image: red, green / blue, white.
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.NRGBA{255, 0, 0, 255})
	img.Set(1, 0, color.NRGBA{0, 255, 0, 255})
	img.Set(0, 1, color.NRGBA{0, 0, 255, 255})
	img.Set(1, 1, color.NRGBA{255, 255, 255, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	enc := base64.StdEncoding.EncodeToString(b.Bytes())
	s.Graphics.Feed([]byte("\x1b_Gf=100,a=t,t=d,i=1,q=2,m=0;" + enc + "\x1b\\"))
	// At row 1, column 2 (1-indexed), 4 columns by 2 rows; a second
	// placement runs past the right edge.
	s.Graphics.Feed([]byte("\x1b7\x1b[1;2H\x1b_Ga=p,i=1,p=2,c=4,r=2,C=1,q=2\x1b\\\x1b8"))
	s.Graphics.Feed([]byte("\x1b7\x1b[3;9H\x1b_Ga=p,i=1,p=3,c=4,r=2,C=1,q=2\x1b\\\x1b8"))

	p := paintAll(s, f)
	Images(p, s, f)
	dump(t, "images", p)

	cw, ch := f.CellW, f.CellH
	at := func(x, y int) color.RGBA { return p.Img.RGBAAt(x, y) }
	// Quadrants of the first placement (x from column 1, y from row 0).
	if c := at(cw+1, 1); c != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("top-left = %v, want red", c)
	}
	if c := at(cw+4*cw-2, 1); c != (color.RGBA{0, 255, 0, 255}) {
		t.Errorf("top-right = %v, want green", c)
	}
	if c := at(cw+1, 2*ch-2); c != (color.RGBA{0, 0, 255, 255}) {
		t.Errorf("bottom-left = %v, want blue", c)
	}
	// Right of the placement: untouched background.
	if c := at(5*cw+1, ch+1); c != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("right of the image = %v, want the background", c)
	}
	// The clipped placement starts at column 8 and shows its left half.
	if c := at(8*cw+1, 2*ch+1); c != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("clipped image = %v, want red", c)
	}
}

// With a source rectangle, that part of the image fills the cells, and its
// aspect ratio gives the size that is left out.
func TestImageSourceRect(t *testing.T) {
	f := loadFont(t)
	cw, ch := f.CellW, f.CellH
	s := screen.New(10, 4)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(0xff0000), int64(0), int64(0)}})
	// Three bands of 2 cells x 1 cell: red, green, blue.
	bands := []color.NRGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
	img := image.NewNRGBA(image.Rect(0, 0, 2*cw, 3*ch))
	for y := range 3 * ch {
		for x := range 2 * cw {
			img.Set(x, y, bands[y/ch])
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	enc := base64.StdEncoding.EncodeToString(b.Bytes())
	s.Graphics.Feed([]byte("\x1b_Gf=100,a=t,t=d,i=1,q=2,m=0;" + enc + "\x1b\\"))
	put := func(col int, keys string) {
		s.Graphics.Feed([]byte(fmt.Sprintf("\x1b[1;%dH\x1b_Ga=p,i=1,p=%d,C=1,q=2,%s\x1b\\", col+1, col+1, keys)))
	}
	put(0, fmt.Sprintf("c=2,r=2,y=%d", ch))           // the lower two bands
	put(3, fmt.Sprintf("c=2,y=%d,h=%d", ch, ch))      // the middle one: 1 row high
	put(6, fmt.Sprintf("y=%d,w=%d,h=%d", ch, cw, ch)) // at its own size: 1 cell
	put(8, fmt.Sprintf("c=2,r=2,y=%d", 3*ch))         // outside the image: nothing

	p := paintAll(s, f)
	Images(p, s, f)
	dump(t, "image-source-rect", p)
	green, blue, bg := color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 0, 0, 255}
	for _, c := range []struct {
		name string
		x, y int
		want color.RGBA
	}{
		{"cropped: first row", 1, 1, green},
		{"cropped: end of the first row", 1, ch - 1, green},
		{"cropped: second row", 1, ch, blue},
		{"cropped: below", 1, 2*ch + 1, bg},
		{"columns only", 5*cw - 1, ch - 1, green},
		{"columns only: below", 3*cw + 1, ch, bg},
		{"own size", 7*cw - 1, ch - 1, green},
		{"own size: right", 7 * cw, 1, bg},
		{"own size: below", 6*cw + 1, ch, bg},
		{"outside the image", 8*cw + 1, 1, bg},
	} {
		if got := p.Img.RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("%s (%d, %d) = %v, want %v", c.name, c.x, c.y, got, c.want)
		}
	}
}

// ph is a placeholder cell: U+10EEEE and the diacritics for marks.
func ph(marks ...int) string {
	d := []rune{0x0305, 0x030D, 0x030E, 0x0310}
	s := string(kitty.PlaceholderRune)
	for _, m := range marks {
		s += string(d[m])
	}
	return s
}

// placeholderLine is a grid_line event: a blank, then the cells with
// highlight 1 (the image id in the foreground color).
func placeholderLine(row int64, cells ...string) []any {
	cs := []any{[]any{" ", int64(0)}}
	for i, c := range cells {
		if i == 0 {
			cs = append(cs, []any{c, int64(1)})
		} else {
			cs = append(cs, []any{c})
		}
	}
	return []any{"grid_line", []any{int64(1), row, int64(0), cs, false}}
}

// Unicode placeholders show the image of a virtual placement, tile by
// tile, at their cells; their text is not drawn.
func TestPlaceholders(t *testing.T) {
	f := loadFont(t)
	cw, ch := f.CellW, f.CellH
	s := screen.New(7, 3)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(0xff0000), int64(0), int64(0)}},
		[]any{"hl_attr_define", []any{int64(1), map[string]any{"foreground": int64(42)}, map[string]any{}, []any{}}},
		// Row 0: the first cell gives row and column, the rest follow it.
		placeholderLine(0, ph(0, 0), ph(), ph(), ph()),
		// Row 1: only the row in the first cell.
		placeholderLine(1, ph(1), ph(), ph(), ph()))
	// An image exactly the size of 4x2 cells, in quadrants: red, green /
	// blue, white.
	w, h := 4*cw, 2*ch
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{255, 0, 0, 255}
			switch {
			case x >= w/2 && y < h/2:
				c = color.NRGBA{0, 255, 0, 255}
			case x < w/2 && y >= h/2:
				c = color.NRGBA{0, 0, 255, 255}
			case x >= w/2:
				c = color.NRGBA{255, 255, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	enc := base64.StdEncoding.EncodeToString(b.Bytes())
	s.Graphics.Feed([]byte("\x1b_Gf=100,a=T,t=d,i=42,U=1,c=4,r=2,q=2,m=0;" + enc + "\x1b\\"))
	if len(s.Graphics.Placements()) != 0 {
		t.Fatal("a virtual placement was placed on the grid")
	}

	rec := &recorder{}
	Row(rec, s, f, 0)
	if rec.glyphs != 0 {
		t.Errorf("%d glyphs drawn for placeholders, want 0", rec.glyphs)
	}

	p := paintAll(s, f)
	Images(p, s, f)
	dump(t, "placeholders", p)
	at := func(x, y int) color.RGBA { return p.Img.RGBAAt(x, y) }
	for _, c := range []struct {
		name string
		x, y int
		want color.RGBA
	}{
		{"top-left", cw + 1, 1, color.RGBA{255, 0, 0, 255}},
		{"top-right", 5*cw - 2, 1, color.RGBA{0, 255, 0, 255}},
		{"bottom-left", cw + 1, 2*ch - 2, color.RGBA{0, 0, 255, 255}},
		{"bottom-right", 5*cw - 2, 2*ch - 2, color.RGBA{255, 255, 255, 255}},
		{"left of the cells", cw - 2, 1, color.RGBA{0, 0, 0, 255}},
		{"right of the cells", 5*cw + 1, 1, color.RGBA{0, 0, 0, 255}},
		{"below the cells", cw + 1, 2*ch + 1, color.RGBA{0, 0, 0, 255}},
	} {
		if got := at(c.x, c.y); got != c.want {
			t.Errorf("%s (%d, %d) = %v, want %v", c.name, c.x, c.y, got, c.want)
		}
	}

	// Deleting the image removes the tiles; the placeholders stay text.
	s.Graphics.Feed([]byte("\x1b_Ga=d,d=I,i=42,q=2\x1b\\"))
	p = paintAll(s, f)
	Images(p, s, f)
	if got := at(cw+1, 1); got != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("after delete = %v, want the background", got)
	}
}

// The image is fitted into the cells of the virtual placement keeping its
// aspect ratio, and centered.
func TestPlaceholderFit(t *testing.T) {
	f := loadFont(t)
	cw, ch := f.CellW, f.CellH
	if 6*cw <= ch {
		t.Skip("cells too narrow for this test")
	}
	s := screen.New(8, 1)
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xffffff), int64(0x000000), int64(0xff0000), int64(0), int64(0)}},
		[]any{"hl_attr_define", []any{int64(1), map[string]any{"foreground": int64(7)}, map[string]any{}, []any{}}},
		placeholderLine(0, ph(0, 0), ph(), ph(), ph(), ph(), ph()))
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.NRGBA{255, 255, 255, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	enc := base64.StdEncoding.EncodeToString(b.Bytes())
	// A square image in a box of 6x1 cells, wider than tall.
	s.Graphics.Feed([]byte("\x1b_Gf=100,a=T,t=d,i=7,U=1,c=6,r=1,q=2,m=0;" + enc + "\x1b\\"))
	p := paintAll(s, f)
	Images(p, s, f)
	dump(t, "placeholder-fit", p)
	at := func(x, y int) color.RGBA { return p.Img.RGBAAt(x, y) }
	if got := at(cw+3*cw, ch/2); got != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("center = %v, want the image", got)
	}
	if got := at(cw+1, ch/2); got != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("left end of the box = %v, want the background", got)
	}
	if got := at(7*cw-2, ch/2); got != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("right end of the box = %v, want the background", got)
	}
}
