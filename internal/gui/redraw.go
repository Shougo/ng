package gui

/*
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"fmt"
	"os"
	"slices"
	"time"
	"unsafe"

	"github.com/Shougo/ng/internal/msgpack"
	"github.com/Shougo/ng/internal/nvim"
	"github.com/Shougo/ng/internal/screen"
)

// batch is one redraw notification and when it arrived.
type batch struct {
	params  []any
	at      time.Time
	uiEnter bool   // the UIEnter notification, kept in order with redraws
	setSize []int  // columns, lines from SetSizeNotification
	varName string // VarNotification
	varVal  any
	copy    *string // CopyNotification
}

// Enqueue is the redraw notification handler. It runs on the RPC reader
// goroutine and only hands the batch to the main thread.
func (a *App) Enqueue(method string, params []any) {
	var b batch
	switch method {
	case "redraw":
		b = batch{params: params, at: time.Now()}
	case nvim.UIEnterNotification:
		b = batch{at: time.Now(), uiEnter: true}
	case nvim.VarNotification:
		if len(params) != 2 {
			return
		}
		name, _ := params[0].(string)
		b = batch{at: time.Now(), varName: name, varVal: params[1]}
	case nvim.CopyNotification:
		if len(params) != 1 {
			return
		}
		text, _ := params[0].(string)
		b = batch{at: time.Now(), copy: &text}
	case nvim.SetSizeNotification:
		if len(params) != 2 {
			return
		}
		c, _ := msgpack.ToInt(params[0])
		r, _ := msgpack.ToInt(params[1])
		b = batch{at: time.Now(), setSize: []int{int(c), int(r)}}
	default:
		return
	}
	a.mu.Lock()
	a.batches = append(a.batches, b)
	a.mu.Unlock()
	wake()
}

func (a *App) markClosed() {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	wake()
}

// processRedraws applies queued redraw batches and paints at each flush.
func (a *App) processRedraws() (drawn, closed bool, err error) {
	a.mu.Lock()
	batches, ctl := a.batches, a.ctl
	a.batches, a.ctl = nil, nil
	closed = a.closed
	a.mu.Unlock()
	for _, f := range ctl {
		f()
	}
	if a.fatal != nil {
		return drawn, closed, a.fatal
	}
	for _, b := range batches {
		d, err := a.applyBatch(b)
		if err != nil {
			return drawn, closed, err
		}
		drawn = drawn || d
	}
	if closed && a.restart != nil {
		a.restartSession()
		closed = false
	}
	return drawn, closed, nil
}

// applyBatch applies one queued batch and reports whether it painted.
func (a *App) applyBatch(b batch) (drawn bool, err error) {
	switch {
	case b.varName != "":
		a.applyVar(b)
		return false, nil
	case b.setSize != nil:
		a.tracef(b.at, "set size %dx%d (:set columns/lines)", b.setSize[0], b.setSize[1])
		if a.shown && a.fonts != nil {
			// Like GVim: the window follows 'columns' and 'lines'.
			a.resizeWindowToGrid(b.setSize[0], b.setSize[1])
		}
		return false, nil
	case b.uiEnter:
		a.applyUIEnter(b)
		return false, nil
	case b.copy != nil:
		a.tracef(b.at, "copy    %d bytes", len(*b.copy))
		setClipboard(*b.copy)
		return false, nil
	}
	return a.applyRedraw(b)
}

// applyVar records a change of a g:ng_* variable.
func (a *App) applyVar(b batch) {
	a.tracef(b.at, "var     g:%s = %v", b.varName, b.varVal)
	if b.varVal == nil {
		delete(a.vars, b.varName)
	} else {
		a.vars[b.varName] = b.varVal
	}
	a.updateTextInput()
}

// applyUIEnter handles UIEnter, after which the config has run.
func (a *App) applyUIEnter(b batch) {
	a.tracef(b.at, "startup UIEnter (config has run)")
	a.uiEntered = true
	a.nv.EnableTTY() // for vim.ui.img; see its comment
	// The window is shown at the next flush, not now. Neovim holds UI
	// events until a flush, but sends this notification at once, so the
	// option_set of a 'guifont' set in the config can arrive after it when
	// the config flushed earlier (vim._core.ui2's enable(), :redraw).
	// Showing now would size the window with the old font.
}

// applyRedraw applies one redraw notification and reports whether it
// painted.
func (a *App) applyRedraw(b batch) (drawn bool, err error) {
	if a.trace != nil {
		a.tracef(b.at, "redraw  %s", screen.Describe(b.params))
	}
	if r := nvim.ParseRestart(b.params); r != nil {
		// The old server exits next; attach to r once it has.
		a.restart = r
	}
	flush, err := a.scr.HandleRedraw(b.params)
	if err != nil {
		return false, err
	}
	// Replies to what Neovim wrote to the "terminal" (vim.ui.img asks
	// whether images are supported), and images placed or removed:
	// those need a present even if no row changed.
	for _, r := range a.scr.Graphics.TakeResponses() {
		a.tracef(b.at, "termresponse %q", r)
		a.nv.TermResponse(r)
	}
	if a.scr.Graphics.TakeChanged() && a.shown {
		drawn = true
	}
	switch {
	case a.scr.Busy && a.busySince.IsZero():
		a.busySince = b.at
	case !a.scr.Busy:
		a.busySince = time.Time{}
	}
	if !flush {
		return drawn, nil
	}
	a.flushed = true
	a.latency.Flush(b.at)
	a.applyUIChanges()
	a.keepGridFitted()
	a.updateTextInput()
	if a.uiEntered && !a.shown {
		a.show()
	}
	a.paintDirty()
	return true, nil
}

// applyUIChanges reacts to option_set and set_title after a flush.
func (a *App) applyUIChanges() {
	changed := a.scr.TakeOptionChanges()
	if slices.Contains(changed, "guifont") || slices.Contains(changed, "guifontwide") ||
		slices.Contains(changed, "linespace") {
		if err := a.loadOptionFonts(); err != nil {
			a.errorMessage(err.Error())
		} else if a.shown {
			// Like GVim: keep 'lines' and 'columns' and resize the window.
			a.resizeWindowToGrid(a.scr.Width, a.scr.Height)
		}
	}
	if slices.Contains(changed, "mousehide") && !a.scr.OptionBool("mousehide") {
		a.showMouse()
	}
	if a.scr.TakeColorsChanged() {
		a.scr.MarkAllDirty()
	}
	if a.scr.Title != a.title {
		a.title = a.scr.Title
		t := C.CString(a.title)
		C.SDL_SetWindowTitle(a.win, t)
		C.free(unsafe.Pointer(t))
	}
}

func (a *App) errorMessage(msg string) {
	fmt.Fprintln(os.Stderr, "ng:", msg)
	a.nv.Notify("nvim_echo", []any{[]any{"ng: " + msg, "ErrorMsg"}}, true, map[string]any{})
}
