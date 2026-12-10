package input

import (
	"testing"
	"time"
)

func TestWheelAdd(t *testing.T) {
	var w Wheel
	for i, c := range []struct {
		delta float64
		want  int
	}{
		{1, 1},
		{-1, -1},
		{2, 2},
		{0.25, 0}, {0.25, 0}, {0.25, 0}, {0.25, 1},
		{0.5, 0}, {-1, 0}, {-0.25, 0}, {-0.75, -1}, // 0.5 -0.5 -0.75 -1.5
		{1.5, 1}, {0.5, 0}, {0.5, 1}, // -0.5 + 1.5 = 1, then 0.5, 1
	} {
		if got := w.Add(c.delta); got != c.want {
			t.Errorf("%d: Add(%v) = %d, want %d", i, c.delta, got, c.want)
		}
	}
}

func TestWheelSteps(t *testing.T) {
	for _, c := range []struct {
		ticks      int
		horizontal bool
		action     string
		n          int
	}{
		{0, false, "", 0},
		{1, false, "up", 1},
		{-1, false, "down", 1},
		{3, false, "up", 3},
		{-2, false, "down", 2},
		{1, true, "right", 1},
		{-4, true, "left", 4},
	} {
		action, n := WheelSteps(c.ticks, c.horizontal)
		if action != c.action || n != c.n {
			t.Errorf("WheelSteps(%d, %v) = %q, %d; want %q, %d",
				c.ticks, c.horizontal, action, n, c.action, c.n)
		}
	}
}

func TestDragRow(t *testing.T) {
	const cellH, rows = 20, 10 // the grid is 200 pixels high
	for _, c := range []struct {
		y        float64
		row      int
		offshoot float64
	}{
		{0, 0, 0},
		{19.9, 0, 0},
		{20, 1, 0},
		{199.5, 9, 0},
		{-0.5, -1, 0.5},
		{-30, -1, 30},
		{200, 10, 1},
		{260, 10, 61},
	} {
		row, off := DragRow(c.y, cellH, rows)
		if row != c.row || off != c.offshoot {
			t.Errorf("DragRow(%v) = %d, %v; want %d, %v", c.y, row, off, c.row, c.offshoot)
		}
	}
}

func TestDragRepeatDelay(t *testing.T) {
	for _, c := range []struct {
		offshoot float64
		want     time.Duration
	}{
		{0.5, 50 * time.Millisecond},
		{1, 49 * time.Millisecond},
		{32, 27 * time.Millisecond},
		{63, 5 * time.Millisecond},
		{64, 5 * time.Millisecond},
		{500, 5 * time.Millisecond},
	} {
		if got := DragRepeatDelay(c.offshoot); got != c.want {
			t.Errorf("DragRepeatDelay(%v) = %v, want %v", c.offshoot, got, c.want)
		}
	}
}
