//go:build integration

package test

import (
	"testing"
	"time"
)

// What ng relies on when a drag is held above or below the grid (gui
// repeatDrag, input.DragRow): a drag to row -1 scrolls up a line, a drag
// to the row past the grid scrolls down, and a drag to the cell of the
// previous one does nothing, so the repeats alternate between two columns.
func TestDragOutsideGridScrolls(t *testing.T) {
	h := start(t, 40, 10, false)
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = "line"
	}
	if _, err := h.nv.Call("nvim_buf_set_lines", 0, 0, -1, true, lines); err != nil {
		t.Fatal(err)
	}
	h.input("50Gzt")
	topline := func() int {
		t.Helper()
		v, err := h.nv.Call("nvim_eval", "line('w0')")
		if err != nil {
			t.Fatal(err)
		}
		n, _ := v.(int64)
		return int(n)
	}
	// Mouse input is queued like typed keys; give Neovim time to take it.
	settle := func() { time.Sleep(100 * time.Millisecond) }
	drag := func(row, col int) {
		t.Helper()
		if err := h.nv.InputMouse("left", "drag", "", row, col); err != nil {
			t.Fatal(err)
		}
		settle()
	}
	if err := h.nv.InputMouse("left", "press", "", 4, 2); err != nil {
		t.Fatal(err)
	}
	drag(3, 2)
	top := topline()

	drag(-1, 2)
	if got := topline(); got != top-1 {
		t.Fatalf("drag above the grid: topline %d, want %d", got, top-1)
	}
	drag(-1, 2)
	if got := topline(); got != top-1 {
		t.Errorf("drag to the same cell: topline %d, want %d (ignored)", got, top-1)
	}
	drag(-1, 3)
	drag(-1, 2)
	if got := topline(); got != top-3 {
		t.Errorf("drags alternating columns: topline %d, want %d", got, top-3)
	}

	// With 'cmdheight' 0 and 'laststatus' 0 the last row is in the
	// window, so only the row past the grid scrolls down.
	if err := h.nv.Command("set cmdheight=0 laststatus=0"); err != nil {
		t.Fatal(err)
	}
	settle()
	drag(9, 2)
	top = topline()
	drag(9, 3)
	if got := topline(); got != top {
		t.Errorf("drag to the last row, in the window: topline %d, want %d", got, top)
	}
	drag(10, 2)
	drag(10, 3)
	if got := topline(); got != top+2 {
		t.Errorf("drags below the grid: topline %d, want %d", got, top+2)
	}
	if m, _ := h.nv.Call("nvim_get_mode"); m.(map[string]any)["mode"] != "v" {
		t.Errorf("mode %v, want v", m)
	}
	h.nv.InputMouse("left", "release", "", 10, 3)
}
