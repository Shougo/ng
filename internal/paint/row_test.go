package paint

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/Shougo/ng/internal/font"
	"github.com/Shougo/ng/internal/kitty"
	"github.com/Shougo/ng/internal/screen"
)

// opLog writes down every drawing operation.
type opLog []string

func (l *opLog) FillRect(x, y, w, h int, c screen.Color) {
	*l = append(*l, fmt.Sprintf("fill %d,%d %dx%d %06x", x, y, w, h, c))
}

func (l *opLog) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	*l = append(*l, fmt.Sprintf("glyph %p %d,%d %06x", g, x, y, c))
}

// plainRow is Row looking up the highlight of every cell.
func plainRow(p Painter, s *screen.Screen, f *font.Set, row int) {
	y, cells := row*f.CellH, s.Row(row)
	start := 0
	for col := 1; col <= len(cells); col++ {
		_, bg, _ := s.Colors(cells[start].HL)
		if col < len(cells) {
			if _, next, _ := s.Colors(cells[col].HL); next == bg {
				continue
			}
		}
		p.FillRect(start*f.CellW, y, (col-start)*f.CellW, f.CellH, bg)
		start = col
	}
	for col, c := range cells {
		w, a := s.CellWidth(row, col), s.Attr(c.HL)
		if w == 0 || a.Conceal || kitty.IsPlaceholder(c.Text) {
			continue
		}
		fg, _, _ := s.Colors(c.HL)
		x := col * f.CellW
		if g := glyph(s, f, row, col, w, styleOf(a)); !g.Empty() {
			p.DrawGlyph(g, x+g.X, y+g.Y, fg)
		}
		decorate(p, f, a, x, y, w*f.CellW, fg)
	}
}

// Row looks up a highlight only where it changes from the cell before:
// what it draws must be what looking up every cell gives, for runs of any
// length, highlights that share a background, and wide characters.
func TestRowMatchesLookingUpEveryCell(t *testing.T) {
	f := loadFont(t)
	const cols = 24
	s := screen.New(cols, 1)
	def := func(id int64, attrs map[string]any) []any {
		return []any{"hl_attr_define", []any{id, attrs, map[string]any{}, []any{}}}
	}
	redraw(t, s,
		[]any{"default_colors_set", []any{int64(0xd0d0d0), int64(0x101010), int64(0xff0000), int64(0), int64(0)}},
		def(1, map[string]any{"foreground": int64(0x00ff00)}), // the default background
		def(2, map[string]any{"background": int64(0x303030), "bold": true, "underline": true}),
		def(3, map[string]any{"background": int64(0x303030), "italic": true, "undercurl": true, "special": int64(0x0000ff)}),
		def(4, map[string]any{"reverse": true, "strikethrough": true}),
		def(5, map[string]any{"conceal": true, "background": int64(0x400000)}),
		def(6, map[string]any{"dim": true, "overline": true}),
	)
	texts := []string{"a", "b", " ", "漢", "é", "→", string(kitty.PlaceholderRune)}
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		cells := []any{}
		hl := int64(0)
		for n := 0; n < cols; n++ {
			if rnd.IntN(3) == 0 {
				hl = rnd.Int64N(8) // 7 is not defined
			}
			text := texts[rnd.IntN(len(texts))]
			cells = append(cells, []any{text, hl})
			if text == "漢" {
				if rnd.IntN(4) == 0 {
					hl = rnd.Int64N(8) // the halves need not agree
				}
				cells = append(cells, []any{"", hl})
				n++
			}
		}
		if i%10 == 0 {
			cells[0] = []any{"", rnd.Int64N(8)} // starts on a right half
		}
		redraw(t, s, []any{"grid_line", []any{int64(1), int64(0), int64(0), cells, false}})
		var got, want opLog
		Row(&got, s, f, 0)
		plainRow(&want, s, f, 0)
		if !slices.Equal(got, want) {
			t.Fatalf("cells %v:\ngot  %q\nwant %q", cells, got, want)
		}
	}
}
