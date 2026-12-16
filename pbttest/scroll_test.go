package pbttest

import (
	"strconv"
	"testing"

	"github.com/Shougo/ng/internal/screen"
	"go.ymotongpoo.com/pbt"
)

// TestScrollThereAndBack scrolls a region by n rows and back by -n. The
// rows that both scrolls fill from inside the region must hold their
// first text again, and nothing outside the region may change. Unlike
// TestRedrawMatchesModel this needs no model, so it cannot share the
// model's mistakes.
func TestScrollThereAndBack(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		w := pbt.IntRange(1, maxWidth).Draw(t, "width")
		h := pbt.IntRange(2, maxHeight).Draw(t, "height")
		top := pbt.IntRange(0, h-2).Draw(t, "top")
		bot := pbt.IntRange(top+2, h).Draw(t, "bot")
		left := pbt.IntRange(0, w-1).Draw(t, "left")
		right := pbt.IntRange(left+1, w).Draw(t, "right")
		n := pbt.IntRange(1, bot-top-1).Draw(t, "n")
		if pbt.SampledFrom([]bool{false, true}).Draw(t, "down first") {
			n = -n
		}

		s := screen.New(w, h)
		for r := range h {
			var cells []any
			for c := range w {
				cells = append(cells, []any{strconv.Itoa(r*w + c), int64(0)})
			}
			redraw(s, event("grid_line", 1, r, 0, cells, false))
		}
		before := snap(s)
		for _, rows := range []int{n, -n} {
			if err, ok := redraw(s, event("grid_scroll", 1, top, bot, left, right, rows, 0)).(error); ok {
				t.Fatalf("scroll %d: %v", rows, err)
			}
		}
		after := snap(s)

		// Up then down restores [top+n, bot); down then up restores
		// [top, bot+n) (n is negative then).
		from, to := top+n, bot
		if n < 0 {
			from, to = top, bot+n
		}
		for r := range h {
			for c := range w {
				inside := r >= top && r < bot && c >= left && c < right
				restored := r >= from && r < to
				if (!inside || restored) && after.rows[r][c] != before.rows[r][c] {
					t.Fatalf("cell (%d, %d) = %q, was %q", r, c, after.rows[r][c], before.rows[r][c])
				}
			}
		}
	})
}
