//go:build integration

package test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/Shougo/ng/internal/kitty"
	"github.com/Shougo/ng/internal/paint"
	"github.com/Shougo/ng/internal/screen"
)

// vim.ui.img (Neovim 0.13) writes kitty graphics sequences to the UIs that
// set stdout_tty. ng must answer its support query, place the image where
// it was asked to, move it with the text when the window scrolls, and
// remove it.
func TestUIImg(t *testing.T) {
	h := start(t, 40, 12, false)
	if ok, _ := h.nv.Call("nvim_exec_lua", "return vim.ui.img ~= nil", []any{}); ok != true {
		t.Skip("this Neovim has no vim.ui.img (0.13 or later)")
	}
	h.waitFor("first screen", func(s *screen.Screen) bool { return row(s, 1) == "~" })

	lines := []any{}
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	if _, err := h.nv.Call("nvim_buf_set_lines", 0, 0, -1, false, lines); err != nil {
		t.Fatal(err)
	}

	supported, err := h.nv.Call("nvim_exec_lua", "return vim.ui.img._supported({ timeout = 3000 })", []any{})
	if err != nil {
		t.Fatal(err)
	}
	if supported != true {
		t.Errorf("vim.ui.img._supported() = %v: ng did not answer the kitty query", supported)
	}

	id, err := h.nv.Call("nvim_exec_lua",
		"return vim.ui.img.set(..., { row = 3, col = 5, width = 6, height = 2, zindex = 10 })",
		[]any{testPNG(t, 12, 8)})
	if err != nil {
		t.Fatal(err)
	}
	placed := func(want kitty.Placement) func(s *screen.Screen) bool {
		return func(s *screen.Screen) bool {
			ps := s.Graphics.Placements()
			return len(ps) == 1 && ps[0].Row == want.Row && ps[0].Col == want.Col &&
				ps[0].Cols == want.Cols && ps[0].Rows == want.Rows && ps[0].Z == want.Z &&
				s.Graphics.Image(ps[0].Image) != nil
		}
	}
	h.waitFor("the image at row 3, column 5", placed(kitty.Placement{Row: 2, Col: 4, Cols: 6, Rows: 2, Z: 10}))
	h.mu.Lock()
	img := h.scr.Graphics.Image(h.scr.Graphics.Placements()[0].Image)
	h.mu.Unlock()
	if b := img.Bounds(); b.Dx() != 12 || b.Dy() != 8 {
		t.Errorf("image is %v, want 12x8", b)
	}

	// Moving it keeps the same placement.
	if _, err := h.nv.Call("nvim_exec_lua", "vim.ui.img.set(..., { row = 6 })", []any{id}); err != nil {
		t.Fatal(err)
	}
	h.waitFor("the image moved to row 6", placed(kitty.Placement{Row: 5, Col: 4, Cols: 6, Rows: 2, Z: 10}))

	// The text scrolls up by two lines; the image goes with it.
	h.input("2<C-e>")
	h.waitFor("the text scrolled", func(s *screen.Screen) bool { return row(s, 0) == "line 3" })
	h.waitFor("the image scrolled with the text", placed(kitty.Placement{Row: 3, Col: 4, Cols: 6, Rows: 2, Z: 10}))

	if _, err := h.nv.Call("nvim_exec_lua", "return vim.ui.img.del(...)", []any{id}); err != nil {
		t.Fatal(err)
	}
	h.waitFor("the image deleted", func(s *screen.Screen) bool { return len(s.Graphics.Placements()) == 0 })
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x * 20), uint8(y * 30), 100, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// vim.ui.img asks the cell size with CSI 16t (through nvim_ui_send and
// vim.tty.request); ng answers with its own cell size.
func TestCellSizeQuery(t *testing.T) {
	h := start(t, 40, 12, false)
	if ok, _ := h.nv.Call("nvim_exec_lua",
		"local ok, tty = pcall(require, 'vim.tty') return ok and tty.request ~= nil", []any{}); ok != true {
		t.Skip("this Neovim has no vim.tty (0.13 or later)")
	}
	h.waitFor("first screen", func(s *screen.Screen) bool { return row(s, 1) == "~" })
	h.mu.Lock()
	h.scr.Graphics.SetCellSize(9, 19)
	h.mu.Unlock()
	got, err := h.nv.Call("nvim_exec_lua", `
		local res
		require('vim.tty').request('\27[16t', { timeout = 3000 }, function(r)
			res = r
			return true
		end)
		vim.wait(3000, function() return res ~= nil end)
		return res`, []any{})
	if err != nil {
		t.Fatal(err)
	}
	if got != "\x1b[6;19;9t" {
		t.Errorf("response %q, want ESC[6;19;9t", got)
	}
}

// recordDrawer records the destination rectangles of DrawImage.
type recordDrawer struct{ dst []image.Rectangle }

func (r *recordDrawer) DrawImage(_ uint32, _ image.Image, _, dst image.Rectangle) {
	r.dst = append(r.dst, dst)
}

// An image shown by Unicode placeholder cells in a buffer: the cells reach
// ng as text with the image id in the foreground color, and the image
// moves with them when the window scrolls.
func TestPlaceholderImage(t *testing.T) {
	h := start(t, 40, 12, true)
	h.waitFor("first screen", func(s *screen.Screen) bool { return row(s, 1) == "~" })
	enc := base64.StdEncoding.EncodeToString(testPNG(t, 8, 4))
	ph := func(marks ...rune) string { return string(kitty.PlaceholderRune) + string(marks) }
	row0 := ph(0x0305, 0x0305) + ph() + ph() + ph()
	row1 := ph(0x030D) + ph() + ph() + ph()
	if _, err := h.nv.Call("nvim_exec_lua", `
		local enc, row0, row1 = ...
		vim.api.nvim_ui_send('\27_Gf=100,a=T,t=d,U=1,i=42,c=4,r=2,q=2;' .. enc .. '\27\\')
		vim.api.nvim_set_hl(0, 'NgImage', { fg = 42 })
		vim.api.nvim_buf_set_lines(0, 0, -1, false, { 'top', row0, row1, 'bottom' })
		local ns = vim.api.nvim_create_namespace('ng-image')
		for l, text in ipairs({ row0, row1 }) do
			vim.api.nvim_buf_set_extmark(0, ns, l, 0, { end_col = #text, hl_group = 'NgImage' })
		end`, []any{enc, row0, row1}); err != nil {
		t.Fatal(err)
	}
	tiles := func(s *screen.Screen) []image.Rectangle {
		d := &recordDrawer{}
		paint.Placeholders(d, s, h.fonts)
		return d.dst
	}
	cw, ch := h.fonts.CellW, h.fonts.CellH
	h.waitFor("the image at rows 2 and 3", func(s *screen.Screen) bool {
		d := tiles(s)
		return len(d) == 2 && d[0].Min.X == 0 && d[0].Max.X == 4*cw &&
			d[0].Min.Y >= ch && d[1].Max.Y <= 3*ch
	})
	h.input("<C-e>")
	h.waitFor("the image scrolled up a row", func(s *screen.Screen) bool {
		d := tiles(s)
		return len(d) == 2 && d[0].Min.Y >= 0 && d[1].Max.Y <= 2*ch
	})
}
