package paint

import (
	"image"
	"image/color"

	"github.com/Shougo/ng/internal/font"
	"github.com/Shougo/ng/internal/kitty"
	"github.com/Shougo/ng/internal/screen"
)

// ImageDrawer draws a region of an image scaled into a rectangle of the
// window. id identifies the image (it may be cached by id); src is in the
// image's pixels, dst in the window's.
type ImageDrawer interface {
	DrawImage(id uint32, img image.Image, src, dst image.Rectangle)
}

// Images draws the images placed on the grid (screen.Graphics, from
// vim.ui.img): first those shown by Unicode placeholder cells (see
// Placeholders), then the placements, in stacking order, over the text:
// placements with a negative z, meant to be below the text, are also drawn
// over it for now. Images are clipped to the grid.
//
// A placement's size follows the kitty graphics protocol: with both
// columns and rows it fills those cells; with one of them the other
// follows the image's aspect ratio; with neither it is drawn at its own
// size in pixels. With a source rectangle, that part of the image takes the
// place of the whole.
func Images(d ImageDrawer, s *screen.Screen, f *font.Set) {
	Placeholders(d, s, f)
	grid := image.Rect(0, 0, s.Width*f.CellW, s.Height*f.CellH)
	for _, p := range s.Graphics.Placements() {
		img := s.Graphics.Image(p.Image)
		if img == nil {
			continue
		}
		b := p.Source(img.Bounds())
		if b.Empty() {
			continue
		}
		w, h := b.Dx(), b.Dy()
		switch {
		case p.Cols > 0 && p.Rows > 0:
			w, h = p.Cols*f.CellW, p.Rows*f.CellH
		case p.Cols > 0:
			w = p.Cols * f.CellW
			h = w * b.Dy() / b.Dx()
		case p.Rows > 0:
			h = p.Rows * f.CellH
			w = h * b.Dx() / b.Dy()
		}
		if w <= 0 || h <= 0 {
			continue
		}
		dst := image.Rect(p.Col*f.CellW, p.Row*f.CellH, p.Col*f.CellW+w, p.Row*f.CellH+h)
		vis := dst.Intersect(grid)
		if vis.Empty() {
			continue
		}
		// The part of the image that lands in the visible part of dst.
		src := image.Rect(
			b.Min.X+(vis.Min.X-dst.Min.X)*b.Dx()/w,
			b.Min.Y+(vis.Min.Y-dst.Min.Y)*b.Dy()/h,
			b.Min.X+(vis.Max.X-dst.Min.X)*b.Dx()/w,
			b.Min.Y+(vis.Max.Y-dst.Min.Y)*b.Dy()/h,
		)
		if src.Empty() {
			continue
		}
		d.DrawImage(p.Image, img, src, vis)
	}
}

// Placeholders draws the tiles of images shown by Unicode placeholder
// cells (kitty.Placeholder) at those cells. The image of a virtual
// placement is fitted into its columns x rows of cells keeping its aspect
// ratio, and centered, as kitty and Ghostty do; without columns or rows,
// they follow from the image's size in pixels. A cell shows one cell of
// that box: a placeholder that is two cells wide (with 'ambiwidth' set to
// "double", U+10EEEE being ambiguous) still shows one cell's worth.
func Placeholders(d ImageDrawer, s *screen.Screen, f *font.Set) {
	if !s.Graphics.HasVirtual() {
		return
	}
	for row := range s.Height {
		var prev *kitty.Tile
		var run tileRun
		for col := range s.Width {
			c := s.Cell(row, col)
			if c.Text == "" {
				continue // the right half of a wide placeholder
			}
			tile, ok := placeholderTile(s, c, prev)
			if !ok {
				prev = nil
				drawTiles(d, s, f, run)
				run = tileRun{}
				continue
			}
			prev = &tile
			if !run.extend(tile, row, col) {
				drawTiles(d, s, f, run)
				run = tileRun{first: tile, row: row, col: col, n: 1}
			}
		}
		drawTiles(d, s, f, run)
	}
}

func placeholderTile(s *screen.Screen, c screen.Cell, prev *kitty.Tile) (kitty.Tile, bool) {
	if !kitty.IsPlaceholder(c.Text) {
		return kitty.Tile{}, false
	}
	a := s.Attr(c.HL)
	if a.FG == screen.Default {
		return kitty.Tile{}, false // the id is the foreground color
	}
	var ul uint32
	if a.SP != screen.Default {
		ul = uint32(a.SP)
	}
	return kitty.Placeholder(c.Text, uint32(a.FG), ul, prev)
}

// tileRun is n tiles of one image row side by side, from first, at n grid
// cells from (row, col): drawn with one DrawImage.
type tileRun struct {
	first    kitty.Tile
	row, col int
	n        int
}

func (r *tileRun) extend(t kitty.Tile, row, col int) bool {
	if r.n == 0 || row != r.row || col != r.col+r.n ||
		t.Image != r.first.Image || t.Placement != r.first.Placement ||
		t.Row != r.first.Row || t.Col != r.first.Col+r.n {
		return false
	}
	r.n++
	return true
}

func drawTiles(d ImageDrawer, s *screen.Screen, f *font.Set, r tileRun) {
	if r.n == 0 {
		return
	}
	v, ok := s.Graphics.Virtual(r.first.Image, r.first.Placement)
	if !ok {
		return
	}
	img := s.Graphics.Image(v.Image)
	if img == nil || img.Bounds().Empty() {
		return
	}
	b := img.Bounds()
	cols, rows := v.Cols, v.Rows
	if cols <= 0 {
		cols = (b.Dx() + f.CellW - 1) / f.CellW
	}
	if rows <= 0 {
		rows = (b.Dy() + f.CellH - 1) / f.CellH
	}
	// The image fitted into the box of cols x rows cells, centered.
	boxW, boxH := cols*f.CellW, rows*f.CellH
	w, h := boxW, b.Dy()*boxW/b.Dx()
	if h > boxH {
		w, h = b.Dx()*boxH/b.Dy(), boxH
	}
	if w <= 0 || h <= 0 {
		return
	}
	fit := image.Rect(0, 0, w, h).Add(image.Pt((boxW-w)/2, (boxH-h)/2))
	// The cells of the run, in the box and on the grid.
	cells := image.Rect(r.first.Col*f.CellW, r.first.Row*f.CellH,
		(r.first.Col+r.n)*f.CellW, (r.first.Row+1)*f.CellH)
	vis := cells.Intersect(fit)
	if vis.Empty() {
		return
	}
	src := image.Rect(
		b.Min.X+(vis.Min.X-fit.Min.X)*b.Dx()/w,
		b.Min.Y+(vis.Min.Y-fit.Min.Y)*b.Dy()/h,
		b.Min.X+(vis.Max.X-fit.Min.X)*b.Dx()/w,
		b.Min.Y+(vis.Max.Y-fit.Min.Y)*b.Dy()/h,
	)
	if src.Empty() {
		return
	}
	dst := vis.Add(image.Pt(r.col*f.CellW-cells.Min.X, r.row*f.CellH-cells.Min.Y))
	d.DrawImage(v.Image, img, src, dst)
}

// DrawImage implements ImageDrawer with nearest-neighbour sampling and
// alpha blending.
func (p *ImagePainter) DrawImage(_ uint32, img image.Image, src, dst image.Rectangle) {
	dst = dst.Intersect(p.Img.Bounds())
	for y := dst.Min.Y; y < dst.Max.Y; y++ {
		sy := src.Min.Y + (y-dst.Min.Y)*src.Dy()/max(1, dst.Dy())
		for x := dst.Min.X; x < dst.Max.X; x++ {
			sx := src.Min.X + (x-dst.Min.X)*src.Dx()/max(1, dst.Dx())
			c := color.NRGBAModel.Convert(img.At(sx, sy)).(color.NRGBA)
			if c.A == 0 {
				continue
			}
			d := p.Img.RGBAAt(x, y)
			a := uint32(c.A)
			mix := func(s, d uint8) uint8 { return uint8((uint32(s)*a + uint32(d)*(255-a)) / 255) }
			p.Img.SetRGBA(x, y, color.RGBA{mix(c.R, d.R), mix(c.G, d.G), mix(c.B, d.B), 0xff})
		}
	}
}
