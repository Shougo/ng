package pbttest

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/Shougo/ng/internal/screen"
	"go.ymotongpoo.com/pbt"
)

const images = 4

// transmit returns the kitty graphics command that loads image id, a
// one-pixel PNG.
func transmit(t *pbt.T, id int) string {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatalf("png: %v", err)
	}
	return fmt.Sprintf("\x1b_Gf=100,a=t,t=d,i=%d,q=2;%s\x1b\\", id, base64.StdEncoding.EncodeToString(b.Bytes()))
}

type pos struct{ row, col int }

// imageState is what an image command returns: the grid and where each
// image is placed.
type imageState struct {
	snap   snapshot
	placed map[pos]string
}

// TestImagesMoveWithText places images with the kitty graphics protocol
// (ui_send, as vim.ui.img does) and scrolls regions of the grid. Each
// image has a marker, its id, written in the cell of its top-left
// corner. After every event the images must be exactly where the markers
// are: an image moves with the text and leaves when its cell scrolls out
// of the region. As Neovim does, the rows a scroll uncovers are redrawn
// blank right after it.
func TestImagesMoveWithText(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		var g grid
		var s *screen.Screen
		run := func(events ...[]any) any {
			for _, ev := range events {
				if err, ok := redraw(s, ev).(error); ok {
					return err
				}
			}
			placed := map[pos]string{}
			for _, p := range s.Graphics.Placements() {
				placed[pos{p.Row, p.Col}] = strconv.Itoa(int(p.Image))
			}
			return imageState{snap(s), placed}
		}
		post := func(g2 func(grid) grid) func(pbt.Env, any) error {
			return func(_ pbt.Env, res any) error {
				if err, ok := res.(error); ok {
					return err
				}
				st := res.(imageState)
				want := g2(g)
				if err := check(st.snap, want); err != nil {
					return err
				}
				markers := map[pos]string{}
				for r, row := range want.cells {
					for c, x := range row {
						if x != " " {
							markers[pos{r, c}] = x
						}
					}
				}
				if !maps.Equal(st.placed, markers) {
					return fmt.Errorf("images at %v, markers at %v", st.placed, markers)
				}
				return nil
			}
		}
		placed := func(id string) bool {
			for _, row := range g.cells {
				if slices.Contains(row, id) {
					return true
				}
			}
			return false
		}
		commands := func() pbt.CommandGen {
			return pbt.Frequency(
				pbt.W(2, pbt.Custom("place", func(t *pbt.T) pbt.Command {
					id := strconv.Itoa(pbt.IntRange(1, images).Draw(t, "image"))
					row := pbt.IntRange(0, g.h-1).Draw(t, "row")
					col := pbt.IntRange(0, g.w-1).Draw(t, "col")
					g2 := func(g grid) grid { return g.line(row, col, id, 1) }
					place := event("ui_send", fmt.Sprintf("\x1b[%d;%dH\x1b_Ga=p,i=%s,p=1,C=1,q=2\x1b\\", row+1, col+1, id))
					marker := event("grid_line", 1, row, col, []any{[]any{id, int64(0)}}, false)
					return pbt.Command{
						Name: "place", Args: []any{id, row, col},
						Pre:  func() bool { return !placed(id) && g.cells[row][col] == " " },
						Run:  func(pbt.Env) any { return run(place, marker) },
						Post: post(g2),
						Next: func(pbt.Var) { g = g2(g) },
					}
				})),
				pbt.W(3, pbt.Custom("scroll", func(t *pbt.T) pbt.Command {
					top := pbt.IntRange(0, g.h-1).Draw(t, "top")
					bot := pbt.IntRange(top+1, g.h).Draw(t, "bot")
					left := pbt.IntRange(0, g.w-1).Draw(t, "left")
					right := pbt.IntRange(left+1, g.w).Draw(t, "right")
					n := bot - top - 1
					rows := pbt.IntRange(-n, n).Draw(t, "rows")
					from, to := bot-rows, bot
					if rows < 0 {
						from, to = top, top-rows
					}
					events := [][]any{event("grid_scroll", 1, top, bot, left, right, rows, 0)}
					for r := from; r < to; r++ {
						events = append(events, event("grid_line", 1, r, left,
							[]any{[]any{" ", int64(0), int64(right - left)}}, false))
					}
					g2 := func(g grid) grid {
						g = g.scroll(top, bot, left, right, rows)
						for r := from; r < to; r++ {
							g = g.line(r, left, " ", right-left)
						}
						return g
					}
					return pbt.Command{
						Name: "grid_scroll", Args: []any{top, bot, left, right, rows},
						Run:  func(pbt.Env) any { return run(events...) },
						Post: post(g2),
						Next: func(pbt.Var) { g = g2(g) },
					}
				})),
			)
		}
		const w, h = 6, 5
		init := func() { g = grid{}.resize(w, h) }
		prog := pbt.Commands(init, commands).Draw(t, "events")
		s = screen.New(w, h)
		for id := 1; id <= images; id++ {
			s.HandleRedraw([]any{event("ui_send", transmit(t, id))})
		}
		prog.RunSequential(t)
	})
}
