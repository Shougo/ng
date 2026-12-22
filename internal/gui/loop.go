package gui

/*
#include "sdl.h"
*/
import "C"

import (
	"time"

	"github.com/Shougo/ng/internal/frame"
)

// post runs f on the main thread. Safe to call from any goroutine.
func (a *App) post(f func()) {
	a.mu.Lock()
	a.ctl = append(a.ctl, f)
	a.mu.Unlock()
	wake()
}

// showTimeout is how long ng waits for UIEnter before showing the window.
const showTimeout = 2 * time.Second

// Frame coalescing: see package frame.
const (
	quietMs  = int(frame.Quiet / time.Millisecond)
	maxDelay = frame.MaxDelay
)

func (a *App) loop() error {
	var ev C.SDL_Event
	for {
		a.timers()
		got, err := a.wait(&ev)
		if err != nil {
			return err
		}
		evp := &ev
		if !got {
			evp = nil // timed out: only process queued redraws
		}
		present, closed, err := a.drain(evp)
		if err != nil || closed {
			return err
		}
		if a.drawn {
			p, closed, err := a.coalesce(&ev)
			if err != nil || closed {
				return err
			}
			present = present || p
		}
		if a.drawn || present {
			a.drawn = false
			a.present()
		}
	}
}

// timers does what is due without an event: showing the window after
// showTimeout, answering a resize once the size settles, and repeating a
// drag held outside the grid.
func (a *App) timers() {
	if !a.shown && time.Since(a.traceStart) > showTimeout && a.flushed {
		// Show the window even if UIEnter never comes (an old Neovim, or
		// a config that never finishes), so the user is not left with
		// nothing.
		a.show()
		a.paintDirty()
		a.present()
	}
	if due(a.settleAt) {
		a.settle()
		a.present()
	}
	if due(a.pointer.dragAt) {
		a.repeatDrag()
	}
	if due(a.nextRefresh()) {
		for due(a.nextRefresh()) {
			a.refreshAt = a.refreshAt[1:]
		}
		a.tracef(time.Now(), "refresh after resize")
		a.scr.MarkAllDirty()
		a.paintDirty()
		a.present()
	}
}

// nextRefresh is when to repaint after a size change, zero if not at all.
func (a *App) nextRefresh() time.Time {
	if len(a.refreshAt) == 0 {
		return time.Time{}
	}
	return a.refreshAt[0]
}

// due reports whether the timer t has run out. A zero t is not set.
func due(t time.Time) bool { return !t.IsZero() && !time.Now().Before(t) }

// earliest returns the first of the timers that are set, or zero.
func earliest(timers ...time.Time) time.Time {
	var next time.Time
	for _, t := range timers {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	return next
}

// waitUntil waits for the next event into ev, but not past t. It reports
// whether there was one.
func waitUntil(ev *C.SDL_Event, t time.Time) bool {
	ms := max(1, int(time.Until(t)/time.Millisecond)+1)
	return C.ng_wait_timeout(ev, C.int(ms)) != 0
}

// wait waits for the next event into ev, or until the next timer is due
// (got == false).
func (a *App) wait(ev *C.SDL_Event) (got bool, err error) {
	if !a.shown {
		// Wake up regularly while hidden, for the timeout in timers.
		return C.ng_wait_timeout(ev, 50) != 0, nil
	}
	if next := earliest(a.settleAt, a.pointer.dragAt, a.nextRefresh()); !next.IsZero() {
		return waitUntil(ev, next), nil
	}
	if a.scr.Busy && !a.busySince.IsZero() && !a.busyHidesCursor(time.Now()) {
		// Busy, cursor still shown: wake up when it is to be hidden.
		got = waitUntil(ev, a.busySince.Add(busyDelay))
		if !got && a.busyHidesCursor(time.Now()) {
			a.drawn = true
		}
		return got, nil
	}
	if C.ng_wait(ev) == 0 {
		return false, sdlError("SDL_WaitEvent")
	}
	return true, nil
}

// coalesce handles the events that follow a paint within quietMs of each
// other, for at most maxDelay, so that they are presented together.
func (a *App) coalesce(ev *C.SDL_Event) (present, closed bool, err error) {
	deadline := time.Now().Add(maxDelay)
	for time.Now().Before(deadline) && C.ng_wait_timeout(ev, C.int(quietMs)) != 0 {
		p, closed, err := a.drain(ev)
		if err != nil || closed {
			return present, closed, err
		}
		present = present || p
	}
	return present, false, nil
}

// drain handles ev and every other pending event, then applies the queued
// redraws. Painting into the screen texture happens at each flush; only
// presenting is deferred.
func (a *App) drain(ev *C.SDL_Event) (present, closed bool, err error) {
	wakeType := uint32(C.ng_get_wake_type())
	for ev != nil {
		e := flatten(ev)
		if e.typ != wakeType && a.handle(e) {
			present = true
		}
		if C.ng_poll(ev) == 0 {
			break
		}
	}
	drawn, closed, err := a.processRedraws()
	a.drawn = a.drawn || drawn
	return present, closed, err
}
