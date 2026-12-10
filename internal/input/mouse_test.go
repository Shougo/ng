package input

import "testing"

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
