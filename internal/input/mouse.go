package input

import "time"

// Wheel adds up the fractions of a step that a touchpad or a
// high-resolution wheel scrolls by, as SDL 3.2.12 does for integer_x and
// integer_y (SDL_mouse.c SDL_SendMouseWheel).
type Wheel struct {
	rest float64
}

// Add adds delta steps and returns the whole steps to send, keeping the
// fraction left over for the next call.
func (w *Wheel) Add(delta float64) int {
	w.rest += delta
	n := int(w.rest) // towards zero, like SDL_modff
	w.rest -= float64(n)
	return n
}

// WheelSteps returns the nvim_input_mouse wheel action and how many times
// to send it for ticks whole wheel steps along one axis: up (or right
// when horizontal) for positive ticks.
func WheelSteps(ticks int, horizontal bool) (action string, n int) {
	switch {
	case ticks > 0 && horizontal:
		return "right", ticks
	case ticks > 0:
		return "up", ticks
	case ticks < 0 && horizontal:
		return "left", -ticks
	case ticks < 0:
		return "down", -ticks
	}
	return "", 0
}

// DragRow maps the y of a dragging pointer, in pixels from the top of the
// grid, to the row to send: above the grid is row -1, which makes Neovim
// scroll up a line, as in GVim (gui.c gui_send_mouse_event); below it is
// row rows, one past the grid, which makes Neovim scroll down. Not the
// last row, as in GVim: with 'cmdheight' 0 and 'laststatus' 0 that is a
// line of the window, where a drag does not scroll.
// offshoot is how many pixels the pointer is above or below the grid, 0
// when it is on the grid.
func DragRow(y float64, cellH, rows int) (row int, offshoot float64) {
	bottom := float64(cellH * rows)
	switch {
	case y < 0:
		return -1, -y
	case y >= bottom:
		return rows, y - bottom + 1
	}
	return int(y) / cellH, 0
}

// DragRepeatDelay is how long to wait before sending a drag again while
// the pointer stays offshoot pixels outside the grid, so that holding it
// there keeps scrolling: 135ms at the edge, falling linearly to 5ms at 127
// pixels away, as in GVim (gui_gtk_x11.c motion_notify_event).
func DragRepeatDelay(offshoot float64) time.Duration {
	if offshoot > 127 {
		return 5 * time.Millisecond
	}
	ms := 130*(127-int(offshoot))/127 + 5
	return time.Duration(ms) * time.Millisecond
}
