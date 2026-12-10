package gui

/*
#cgo pkg-config: sdl3
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"errors"
	"runtime"
	"time"
	"unsafe"
)

func init() {
	// SDL must be driven from the thread that initialized it.
	runtime.LockOSThread()
}

func sdlError(what string) error {
	return errors.New(what + ": " + C.GoString(C.SDL_GetError()))
}

// event is the Go copy of ng_event.
type event struct {
	typ    uint32
	age    time.Duration // time spent in SDL's queue
	key    uint32
	typed  uint32 // character typed, Shift/CapsLock/AltGr applied
	mod    uint16
	repeat bool
	kbd    uint32  // keyboard id of a key event
	scan   int     // scancode of a key event
	stamp  float64 // SDL event timestamp in ms
	text   string
	x, y   float32 // pointer position, in window coordinates
	button int
	state  uint32
	drop   string
	// SDL_EVENT_TEXT_EDITING
	editStart, editLength int
	// SDL_EVENT_MOUSE_WHEEL: steps, maybe fractions, positive up and right
	wheelX, wheelY float32
}

func flatten(e *C.SDL_Event) event {
	var o C.ng_event
	C.ng_flatten(e, &o)
	ev := event{
		typ:        uint32(o._type),
		age:        time.Duration(o.age_ns),
		key:        uint32(o.key),
		typed:      uint32(o.typed),
		mod:        uint16(o.mod),
		repeat:     o.repeat != 0,
		kbd:        uint32(o.keyboard),
		scan:       int(o.scancode),
		stamp:      float64(o.timestamp) / 1e6,
		editStart:  int(o.edit_start),
		editLength: int(o.edit_length),
		x:          float32(o.x),
		y:          float32(o.y),
		wheelX:     float32(o.wheel_x),
		wheelY:     float32(o.wheel_y),
		button:     int(o.button),
		state:      uint32(o.state),
	}
	if ev.typ == C.SDL_EVENT_TEXT_INPUT || ev.typ == C.SDL_EVENT_TEXT_EDITING {
		if p := C.ng_event_text(e); p != nil {
			ev.text = C.GoString(p)
			C.SDL_free(unsafe.Pointer(p))
		}
	}
	if ev.typ == C.SDL_EVENT_DROP_FILE || ev.typ == C.SDL_EVENT_DROP_TEXT {
		if p := C.ng_drop_data(e); p != nil {
			ev.drop = C.GoString(p)
			C.SDL_free(unsafe.Pointer(p))
		}
	}
	return ev
}

// wake interrupts waitEvent from another goroutine.
func wake() { C.ng_wake() }
