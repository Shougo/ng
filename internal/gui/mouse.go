package gui

/*
#include "sdl.h"
*/
import "C"

import (
	"time"

	"github.com/Shougo/ng/internal/input"
)

// pointer is what ng remembers of the mouse between events.
type pointer struct {
	button         string      // the button held down, "" if none
	hidden         bool        // hidden while typing ('mousehide')
	row, col       int         // the cell last seen under it, or last sent for a drag
	wheelX, wheelY input.Wheel // fractions of a wheel step not sent yet
	dragX, dragY   float32     // where it was in the last drag, window coordinates
	dragAt         time.Time   // when to send the drag again (zero: not outside the grid)
	dragShift      bool        // the next repeated drag is one column over; see repeatDrag
}

// hideMouse hides the mouse pointer when a key is typed, if 'mousehide' is
// set (on by default), as GVim does. Using the mouse shows it again.
func (a *App) hideMouse() {
	if !a.pointer.hidden && a.scr.OptionBool("mousehide") {
		a.pointer.hidden = bool(C.SDL_HideCursor())
	}
}

// showMouse shows the pointer hidden by hideMouse.
func (a *App) showMouse() {
	if a.pointer.hidden {
		C.SDL_ShowCursor()
		a.pointer.hidden = false
	}
}

func (a *App) cellAt(x, y float32) (row, col int) {
	d := float32(C.ng_pixel_density(a.win))
	col = int(x*d) / a.fonts.CellW
	row = int(y*d) / a.fonts.CellH
	return min(max(row, 0), a.scr.Height-1), min(max(col, 0), a.scr.Width-1)
}

func (a *App) mouse(e event) {
	if !a.scr.MouseEnabled {
		if e.typ == C.SDL_EVENT_MOUSE_BUTTON_UP {
			// Neovim turned the mouse off while the button was down
			// ('mouse' without the mode a click led to). Forget the
			// button, or moving the pointer would drag once the mouse
			// is on again.
			a.pointer.button = ""
			a.pointer.dragAt = time.Time{}
		}
		return
	}
	mod := input.MouseModifier(mods(uint16(C.SDL_GetModState())))
	switch e.typ {
	case C.SDL_EVENT_MOUSE_BUTTON_DOWN, C.SDL_EVENT_MOUSE_BUTTON_UP:
		var name string
		switch e.button {
		case C.SDL_BUTTON_LEFT:
			name = "left"
		case C.SDL_BUTTON_MIDDLE:
			name = "middle"
		case C.SDL_BUTTON_RIGHT:
			name = "right"
		default:
			return
		}
		row, col := a.cellAt(e.x, e.y)
		a.pointer.row, a.pointer.col = row, col
		if e.typ == C.SDL_EVENT_MOUSE_BUTTON_DOWN {
			a.pointer.button = name
			a.nv.InputMouse(name, "press", mod, row, col)
		} else {
			a.pointer.button = ""
			a.pointer.dragAt = time.Time{}
			a.nv.InputMouse(name, "release", mod, row, col)
		}
	case C.SDL_EVENT_MOUSE_MOTION:
		if a.pointer.button != "" {
			a.drag(e.x, e.y, mod)
			return
		}
		a.pointer.row, a.pointer.col = a.cellAt(e.x, e.y)
	case C.SDL_EVENT_MOUSE_WHEEL:
		row, col := a.cellAt(e.x, e.y)
		a.wheel(a.pointer.wheelY.Add(float64(e.wheelY)), false, mod, row, col)
		a.wheel(a.pointer.wheelX.Add(float64(e.wheelX)), true, mod, row, col)
	}
}

// dragCell is the cell to send for a drag with the pointer at x, y, and
// how many pixels (window coordinates) it is above or below the grid. A
// pointer above the grid is on row -1 and one below it on the row past it,
// which make Neovim scroll; see input.DragRow.
func (a *App) dragCell(x, y float32) (row, col int, offshoot float64) {
	d := float64(C.ng_pixel_density(a.win))
	row, off := input.DragRow(float64(y)*d, a.fonts.CellH, a.scr.Height)
	_, col = a.cellAt(x, y)
	return row, col, off / d
}

// drag sends a drag to the cell under the pointer when it changes cell,
// and, while the pointer is above or below the grid, has repeatDrag send
// it again so that holding it there keeps scrolling the selection.
func (a *App) drag(x, y float32, mod string) {
	a.pointer.dragX, a.pointer.dragY = x, y
	row, col, offshoot := a.dragCell(x, y)
	if row != a.pointer.row || col != a.pointer.col {
		a.pointer.row, a.pointer.col = row, col
		a.nv.InputMouse(a.pointer.button, "drag", mod, row, col)
	}
	switch {
	case offshoot == 0:
		a.pointer.dragAt = time.Time{}
	case a.pointer.dragAt.IsZero():
		a.pointer.dragAt = time.Now().Add(input.DragRepeatDelay(offshoot))
	}
}

// repeatDrag sends the drag again while the pointer stays above or below
// the grid, sooner the farther away it is (input.DragRepeatDelay). Neovim ignores a
// drag to the cell of the previous one, so every other one is a column
// over, as GVim does (gui_gtk_x11.c motion_repeat_timer_cb).
func (a *App) repeatDrag() {
	a.pointer.dragAt = time.Time{}
	if a.pointer.button == "" || !a.scr.MouseEnabled || C.SDL_GetMouseState(nil, nil) == 0 {
		return // released where ng did not see it, or the mouse is off
	}
	row, col, offshoot := a.dragCell(a.pointer.dragX, a.pointer.dragY)
	if offshoot == 0 {
		return
	}
	a.pointer.dragShift = !a.pointer.dragShift
	if a.pointer.dragShift {
		if col+1 < a.scr.Width {
			col++
		} else {
			col--
		}
	}
	a.pointer.row, a.pointer.col = row, col
	mod := input.MouseModifier(mods(uint16(C.SDL_GetModState())))
	if a.trace != nil {
		a.tracef(time.Now(), "drag    repeat %s at %d,%d offshoot=%.0f", a.pointer.button, row, col, offshoot)
	}
	a.nv.InputMouse(a.pointer.button, "drag", mod, row, col)
	a.pointer.dragAt = time.Now().Add(input.DragRepeatDelay(offshoot))
}

// wheel sends ticks whole wheel steps along one axis, one event each.
func (a *App) wheel(ticks int, horizontal bool, mod string, row, col int) {
	action, n := input.WheelSteps(ticks, horizontal)
	if n == 0 {
		return
	}
	if a.trace != nil {
		a.tracef(time.Now(), "wheel   %s x%d at %d,%d", action, n, row, col)
	}
	for range n {
		a.nv.InputMouse("wheel", action, mod, row, col)
	}
}
