package pbttest

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Shougo/ng/internal/screen"
	"go.ymotongpoo.com/pbt"
)

const wide = "字"

// lineTexts writes texts from col on, as grid_line with one cell each. A
// double-width character of which the line overwrote only one half
// becomes blank, as in a terminal.
func (g grid) lineTexts(row, col int, texts []string) grid {
	old := g.cells[row]
	g = g.clone()
	r := g.cells[row]
	copy(r[col:], texts)
	if col > 0 && old[col] == "" {
		r[col-1] = " "
	}
	if end := col + len(texts); end < len(r) && old[end] == "" {
		r[end] = " "
	}
	return g
}

// wideLine draws the cells of a grid_line the way Neovim sends them: a
// double-width character is followed by a cell with empty text (its right
// half). The line may start on the right half of a character or end on
// its left half: Neovim sends such lines when it writes a float over the
// grid one cell at a time (the command line of ui2 with cmdheight=0).
func wideLine(t *pbt.T, g grid) (row, col int, texts []string) {
	row = pbt.IntRange(0, g.h-1).Draw(t, "row")
	col = pbt.IntRange(0, g.w-1).Draw(t, "col")
	n := pbt.IntRange(1, g.w-col).Draw(t, "cells")
	for len(texts) < n {
		if col+len(texts)+2 <= g.w && pbt.SampledFrom([]bool{false, true}).Draw(t, "wide") {
			texts = append(texts, wide, "")
		} else {
			texts = append(texts, pbt.SampledFrom([]string{"a", "b"}).Draw(t, "text"))
		}
	}
	return row, col, texts
}

// checkWide checks that every right half follows a double-width character
// and that CellWidth agrees with the cells: 2 for a double-width
// character, 0 for its right half and 1 for the rest. The paint code
// lays glyphs out by CellWidth.
func checkWide(s *screen.Screen) error {
	for r := range s.Height {
		row := s.Row(r)
		for c, cell := range row {
			want := 1
			switch {
			case cell.Text == "":
				if c == 0 || row[c-1].Text != wide {
					return fmt.Errorf("row %d: right half at column %d without its left half", r, c)
				}
				want = 0
			case c+1 < len(row) && row[c+1].Text == "":
				want = 2
			}
			if got := s.CellWidth(r, c); got != want {
				return fmt.Errorf("CellWidth(%d, %d) = %d, want %d", r, c, got, want)
			}
		}
	}
	return nil
}

// TestDoubleWidthCells mixes double-width characters into grid_line,
// with grid_resize and full-width grid_scroll in between, and checks the
// screen against the model and checkWide after every event.
func TestDoubleWidthCells(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		var g grid
		var s *screen.Screen
		cmd := func(name string, pre func() bool, g2 func(grid) grid, args ...any) pbt.Command {
			ev := event(name, append([]any{1}, args...)...)
			return pbt.Command{
				Name: name, Args: args, Pre: pre,
				Run: func(pbt.Env) any {
					res := redraw(s, ev)
					if _, ok := res.(error); ok {
						return res
					}
					if err := checkWide(s); err != nil {
						return err
					}
					return res
				},
				Post: func(_ pbt.Env, res any) error {
					if err, ok := res.(error); ok {
						return err
					}
					return check(res.(snapshot), g2(g))
				},
				Next: func(pbt.Var) { g = g2(g) },
			}
		}
		commands := func() pbt.CommandGen {
			return pbt.Frequency(
				pbt.W(1, pbt.Custom("resize", func(t *pbt.T) pbt.Command {
					w := pbt.IntRange(1, maxWidth).Draw(t, "width")
					h := pbt.IntRange(1, maxHeight).Draw(t, "height")
					return cmd("grid_resize", nil, func(g grid) grid { return g.resize(w, h) }, w, h)
				})),
				pbt.W(4, pbt.Custom("line", func(t *pbt.T) pbt.Command {
					old := g
					row, col, texts := wideLine(t, g)
					var cells []any
					for _, x := range texts {
						cells = append(cells, []any{x, int64(0)})
					}
					// The line is drawn for the grid as it is now; after
					// shrinking removes earlier commands it may no longer fit.
					pre := func() bool {
						return g.w == old.w && g.h == old.h && slices.EqualFunc(g.cells, old.cells, slices.Equal)
					}
					return cmd("grid_line", pre, func(g grid) grid { return g.lineTexts(row, col, texts) },
						row, col, cells, false)
				})),
				pbt.W(2, pbt.Custom("scroll", func(t *pbt.T) pbt.Command {
					h, w := g.h, g.w
					if h < 2 {
						return cmd("grid_scroll", nil, func(g grid) grid { return g }, 0, h, 0, w, 0, 0)
					}
					top := pbt.IntRange(0, h-2).Draw(t, "top")
					bot := pbt.IntRange(top+2, h).Draw(t, "bot")
					n := bot - top - 1
					rows := pbt.IntRange(-n, n).Draw(t, "rows")
					pre := func() bool { return g.w == w && g.h >= bot }
					return cmd("grid_scroll", pre, func(g grid) grid { return g.scroll(top, bot, 0, w, rows) },
						top, bot, 0, w, rows, 0)
				})),
			)
		}
		init := func() { g = grid{}.resize(maxWidth/2, maxHeight/2) }
		prog := pbt.Commands(init, commands).Draw(t, "events")
		s = screen.New(maxWidth/2, maxHeight/2)
		prog.RunSequential(t)
	})
}
