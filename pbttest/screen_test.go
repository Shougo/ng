package pbttest

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Shougo/ng/internal/screen"
	"go.ymotongpoo.com/pbt"
)

// grid is the model of the screen: a plain grid of cell texts and the
// cursor. Its operations are written differently from internal/screen
// (scroll reads from a copy instead of moving rows in place) so that the
// two do not share mistakes.
type grid struct {
	w, h     int
	cells    [][]string
	row, col int
}

func (g grid) clone() grid {
	g.cells = slices.Clone(g.cells)
	for r := range g.cells {
		g.cells[r] = slices.Clone(g.cells[r])
	}
	return g
}

func (g grid) resize(w, h int) grid {
	w, h = max(w, 1), max(h, 1)
	cells := make([][]string, h)
	for r := range cells {
		cells[r] = make([]string, w)
		for c := range cells[r] {
			cells[r][c] = " "
			if r < g.h && c < g.w {
				cells[r][c] = g.cells[r][c]
			}
		}
	}
	return grid{w: w, h: h, cells: cells, row: min(g.row, h-1), col: min(g.col, w-1)}
}

func (g grid) line(row, col int, text string, repeat int) grid {
	g = g.clone()
	for c := col; c < min(col+repeat, g.w); c++ {
		g.cells[row][c] = text
	}
	return g
}

// scroll moves the region by rows: row r takes what row r+rows held, if
// that row is inside the region. Rows that nothing moves into keep their
// cells; Neovim redraws them with grid_line.
func (g grid) scroll(top, bot, left, right, rows int) grid {
	old := g
	g = g.clone()
	for r := top; r < bot; r++ {
		if src := r + rows; src >= top && src < bot {
			copy(g.cells[r][left:right], old.cells[src][left:right])
		}
	}
	return g
}

// clear blanks every cell. The cursor stays where it is.
func (g grid) clear() grid {
	g = g.clone()
	for r := range g.cells {
		for c := range g.cells[r] {
			g.cells[r][c] = " "
		}
	}
	return g
}

func (g grid) gotoCell(row, col int) grid {
	g.row, g.col = row, col
	return g
}

// snapshot is what a command returns: the state of the screen after it.
type snapshot struct {
	w, h     int
	rows     [][]string
	row, col int
}

func snap(s *screen.Screen) snapshot {
	sn := snapshot{w: s.Width, h: s.Height, row: s.CursorRow, col: s.CursorCol}
	for r := range s.Height {
		var texts []string
		for _, c := range s.Row(r) {
			texts = append(texts, c.Text)
		}
		sn.rows = append(sn.rows, texts)
	}
	return sn
}

// check compares the screen with the model and checks the invariants:
// every row is as long as the grid is wide, the grid has Height rows, and
// the cursor is inside the grid.
func check(sn snapshot, g grid) error {
	if sn.h != len(sn.rows) {
		return fmt.Errorf("height %d, but %d rows", sn.h, len(sn.rows))
	}
	for r, row := range sn.rows {
		if len(row) != sn.w {
			return fmt.Errorf("row %d has %d cells, width is %d", r, len(row), sn.w)
		}
	}
	if sn.row < 0 || sn.row >= sn.h || sn.col < 0 || sn.col >= sn.w {
		return fmt.Errorf("cursor (%d, %d) outside %dx%d", sn.row, sn.col, sn.w, sn.h)
	}
	if sn.w != g.w || sn.h != g.h {
		return fmt.Errorf("size %dx%d, model %dx%d", sn.w, sn.h, g.w, g.h)
	}
	if sn.row != g.row || sn.col != g.col {
		return fmt.Errorf("cursor (%d, %d), model (%d, %d)", sn.row, sn.col, g.row, g.col)
	}
	for r := range g.h {
		for c := range g.w {
			if sn.rows[r][c] != g.cells[r][c] {
				return fmt.Errorf("cell (%d, %d) = %q, model %q", r, c, sn.rows[r][c], g.cells[r][c])
			}
		}
	}
	return nil
}

// redraw sends ev to s and returns the snapshot after it, or an error if
// the event failed or a row whose cells changed is missing from TakeDirty:
// such a row would not be drawn again and the window would show stale
// text. A change of size must redraw every row.
func redraw(s *screen.Screen, ev []any) any {
	s.TakeDirty()
	before := snap(s)
	if _, err := s.HandleRedraw([]any{ev}); err != nil {
		return err
	}
	after := snap(s)
	dirty := map[int]bool{}
	for _, r := range s.TakeDirty() {
		dirty[r] = true
	}
	for r := range after.h {
		resized := after.w != before.w || after.h != before.h
		if (resized || !slices.Equal(before.rows[r], after.rows[r])) && !dirty[r] {
			return fmt.Errorf("row %d changed but is not dirty (dirty %v)", r, dirty)
		}
	}
	return after
}

func event(name string, args ...any) []any {
	ints := make([]any, len(args))
	for i, a := range args {
		if n, ok := a.(int); ok {
			a = int64(n)
		}
		ints[i] = a
	}
	return []any{name, ints}
}

const maxWidth, maxHeight = 12, 8

// TestRedrawMatchesModel feeds random sequences of grid_resize, grid_line,
// grid_scroll, grid_clear and grid_cursor_goto to a Screen and checks it
// against the model after every event. The events stay within what
// Neovim sends: positions inside the grid, scroll regions that are not
// empty and move fewer rows than they hold.
func TestRedrawMatchesModel(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		var g grid
		var s *screen.Screen
		// cmd makes the command that sends the event name with args and
		// moves the model with g2. It applies while the model is at least
		// w columns wide and h rows high.
		cmd := func(name string, w, h int, g2 func(grid) grid, args ...any) pbt.Command {
			ev := event(name, append([]any{1}, args...)...)
			return pbt.Command{
				Name: name, Args: args,
				Pre: func() bool { return g.w >= w && g.h >= h },
				Run: func(pbt.Env) any {
					return redraw(s, ev)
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
			w, h := g.w, g.h
			return pbt.Frequency(
				pbt.W(1, pbt.Custom("resize", func(t *pbt.T) pbt.Command {
					nw := pbt.IntRange(1, maxWidth).Draw(t, "width")
					nh := pbt.IntRange(1, maxHeight).Draw(t, "height")
					return cmd("grid_resize", 0, 0, func(g grid) grid { return g.resize(nw, nh) }, nw, nh)
				})),
				pbt.W(4, pbt.Custom("line", func(t *pbt.T) pbt.Command {
					row := pbt.IntRange(0, h-1).Draw(t, "row")
					col := pbt.IntRange(0, w-1).Draw(t, "col")
					text := pbt.SampledFrom([]string{"a", "b", "c"}).Draw(t, "text")
					repeat := pbt.IntRange(1, w).Draw(t, "repeat")
					return cmd("grid_line", col+1, row+1, func(g grid) grid { return g.line(row, col, text, repeat) },
						row, col, []any{[]any{text, int64(0), int64(repeat)}}, false)
				})),
				pbt.W(3, pbt.Custom("scroll", func(t *pbt.T) pbt.Command {
					top := pbt.IntRange(0, h-1).Draw(t, "top")
					bot := pbt.IntRange(top+1, h).Draw(t, "bot")
					left := pbt.IntRange(0, w-1).Draw(t, "left")
					right := pbt.IntRange(left+1, w).Draw(t, "right")
					n := bot - top - 1
					rows := pbt.IntRange(-n, n).Draw(t, "rows")
					return cmd("grid_scroll", right, bot, func(g grid) grid { return g.scroll(top, bot, left, right, rows) },
						top, bot, left, right, rows, 0)
				})),
				pbt.W(1, pbt.Just(cmd("grid_clear", 0, 0, grid.clear))),
				pbt.W(1, pbt.Custom("goto", func(t *pbt.T) pbt.Command {
					row := pbt.IntRange(0, h-1).Draw(t, "row")
					col := pbt.IntRange(0, w-1).Draw(t, "col")
					return cmd("grid_cursor_goto", col+1, row+1, func(g grid) grid { return g.gotoCell(row, col) }, row, col)
				})),
			)
		}
		// Positions are drawn for the size the model has when the command
		// is generated. Shrinking can delete an earlier resize, so Pre
		// rejects commands that no longer fit.
		init := func() { g = grid{}.resize(maxWidth/2, maxHeight/2) }
		prog := pbt.Commands(init, commands).Draw(t, "events")
		s = screen.New(maxWidth/2, maxHeight/2)
		prog.RunSequential(t)
	})
}

// TestRedrawOutOfSpecDoesNotPanic sends events with positions Neovim
// would not send: negative, past the edge, regions turned inside out. The
// screen must not panic and must keep its invariants; what it shows is
// not checked.
func TestRedrawOutOfSpecDoesNotPanic(t *testing.T) {
	n := pbt.IntRange(-3, maxWidth+3)
	pos := pbt.Custom("event", func(t *pbt.T) []any {
		switch pbt.IntRange(0, 3).Draw(t, "kind") {
		case 0:
			return event("grid_resize", 1, n.Draw(t, "width"), n.Draw(t, "height"))
		case 1:
			return event("grid_line", 1, n.Draw(t, "row"), n.Draw(t, "col"),
				[]any{[]any{"a", int64(0), int64(n.Draw(t, "repeat"))}}, false)
		case 2:
			return event("grid_scroll", 1, n.Draw(t, "top"), n.Draw(t, "bot"),
				n.Draw(t, "left"), n.Draw(t, "right"), n.Draw(t, "rows"), 0)
		default:
			return event("grid_cursor_goto", 1, n.Draw(t, "row"), n.Draw(t, "col"))
		}
	})
	pbt.Check(t, pbt.ForAll(pbt.SliceOf(pos), func(t *pbt.T, events [][]any) {
		s := screen.New(maxWidth/2, maxHeight/2)
		for i, ev := range events {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("event %d %v: panic: %v", i, ev, r)
					}
				}()
				if _, err := s.HandleRedraw([]any{ev}); err != nil {
					t.Fatalf("event %d %v: %v", i, ev, err)
				}
			}()
			sn := snap(s)
			g := grid{w: sn.w, h: sn.h, cells: sn.rows, row: sn.row, col: sn.col}
			if err := check(sn, g); err != nil {
				t.Fatalf("event %d %v: %v", i, ev, err)
			}
		}
	}))
}
