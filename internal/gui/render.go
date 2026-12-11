package gui

/*
#include "sdl.h"
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Shougo/ng/internal/atlas"
	"github.com/Shougo/ng/internal/font"
	"github.com/Shougo/ng/internal/glr"
	"github.com/Shougo/ng/internal/paint"
	"github.com/Shougo/ng/internal/screen"
)

const atlasSize = 2048

// glCacheDir is where glr keeps the compiled shader program:
// $XDG_CACHE_HOME/ng (~/.cache/ng). "" (no cache) if there is no home.
func glCacheDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "ng")
}

type rect struct{ x, y, w, h int }

// loadOptionFonts loads the fonts that 'guifont', 'guifontwide' and
// 'linespace' ask for.
func (a *App) loadOptionFonts() error {
	return a.loadFonts(a.scr.OptionString("guifont"), a.scr.OptionString("guifontwide"),
		a.scr.OptionInt("linespace"))
}

// loadFonts replaces the font set. The atlas is emptied and every row is
// repainted.
func (a *App) loadFonts(guifont, guifontwide string, linespace int) error {
	dpi := a.dpi()
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%f", guifont, guifontwide, linespace, dpi)
	if key == a.fontKey && a.fonts != nil {
		a.tracef(time.Now(), "font    unchanged guifont=%q guifontwide=%q dpi=%.1f", guifont, guifontwide, dpi)
		return nil
	}
	f, err := font.NewSet(guifont, guifontwide, dpi, linespace)
	if err != nil {
		a.tracef(time.Now(), "font    guifont=%q guifontwide=%q dpi=%.1f: %v", guifont, guifontwide, dpi, err)
		return err
	}
	a.tracef(time.Now(), "font    guifont=%q guifontwide=%q dpi=%.1f -> %s warnings=%q",
		guifont, guifontwide, dpi, f.Describe(), f.Warnings)
	for _, w := range f.Warnings {
		a.errorMessage(w)
	}
	if a.fonts != nil {
		a.fonts.Close()
	}
	a.fonts, a.fontKey = f, key
	a.scr.Graphics.SetCellSize(f.CellW, f.CellH) // the answer to CSI 16t
	a.resetAtlas()
	a.scr.MarkAllDirty()
	return nil
}

func (a *App) resetAtlas() {
	clear(a.glyphs)
	a.packer.Reset()
}

// ensureScreenTexture (re)creates the texture that holds the painted grid.
// It reports whether the texture is new and must be painted completely.
func (a *App) ensureScreenTexture() bool {
	if a.screenTex != nil && a.screenTex.W == max(1, a.pixW) && a.screenTex.H == max(1, a.pixH) {
		return false
	}
	a.gl.Delete(a.screenTex)
	a.screenTex = a.gl.NewTarget(max(1, a.pixW), max(1, a.pixH))
	return true
}

// paintDirty repaints the changed rows into the screen texture.
func (a *App) paintDirty() {
	if !a.shown || a.fonts == nil {
		return
	}
	full := a.ensureScreenTexture()
	if a.screenTex == nil {
		return
	}
	if full {
		a.scr.MarkAllDirty()
	}
	rows := a.scr.TakeDirty()
	a.gl.Target(a.screenTex, 0, 0)
	padding := full || len(rows) == a.scr.Height
	if padding {
		paint.Padding(a, a.scr, a.fonts, a.pixW, a.pixH)
	}
	if a.trace != nil && len(rows) > 0 {
		a.tracef(time.Now(), "paint   full=%v rows=%d padding=%v grid=%dx%d pix=%dx%d texture=%dx%d",
			full, len(rows), padding, a.scr.Width, a.scr.Height, a.pixW, a.pixH, a.screenTex.W, a.screenTex.H)
	}
	for _, r := range rows {
		paint.Row(a, a.scr, a.fonts, r)
	}
	a.flushGlyphs()
	a.gl.Target(nil, a.pixW, a.pixH)
}

// present shows the screen texture and the cursor on top of it.
func (a *App) present() {
	if a.screenTex == nil || !a.shown {
		return
	}
	if !a.presented {
		a.presented = true
		a.mark("first frame presented")
	}
	a.gl.Target(nil, a.pixW, a.pixH)
	a.blit(a.screenTex)
	a.dropImages()
	paint.Images(a, a.scr, a.fonts)
	if !a.busyHidesCursor(time.Now()) {
		paint.Cursor(a, a.scr, a.fonts, a.focused)
	}
	area, candidateX := paint.CursorRect(a.scr, a.fonts), 0
	if a.preedit.Text != "" {
		area, candidateX = paint.DrawPreedit(a, a.scr, a.fonts, a.preedit)
		candidateX -= area.X
	}
	a.flushGlyphs()
	a.setIMEArea(area, candidateX)
	C.SDL_GL_SwapWindow(a.win)
	if a.trace != nil {
		if l, ok := a.latency.Present(time.Now()); ok {
			a.tracef(time.Now(), "latency %.2f ms for %s (queue %.2f, nvim %.2f, frame %.2f)",
				msf(l.Total()), l.Key, msf(l.Queue), msf(l.Nvim), msf(l.Frame))
		}
		m := a.scr.CurrentMode()
		// The sizes that must agree for the frame to fill the window: the
		// window's pixels and the screen texture.
		var ww, wh C.int
		C.SDL_GetWindowSizeInPixels(a.win, &ww, &wh)
		a.tracef(time.Now(), "present cursor=(%d,%d) mode=%s busy=%v window=%dx%d pix=%dx%d texture=%dx%d grid=%dx%d",
			a.scr.CursorRow, a.scr.CursorCol, m.Name, a.scr.Busy,
			ww, wh, a.pixW, a.pixH, a.screenTex.W, a.screenTex.H, a.scr.Width, a.scr.Height)
	}
}

// busyDelay is how long Neovim must stay busy before ng hides the
// cursor. Neovim sends busy_start and busy_stop around short pieces of
// work too, for example for every key typed on the command line with ui2.
// A terminal hides the cursor for those as well, but it shows the screen
// only at its refresh, so a busy period of a few milliseconds never
// appears; ng presents frames in between and the cursor blinked away.
const busyDelay = 100 * time.Millisecond

// busyHidesCursor reports whether the cursor is hidden at now because
// Neovim has been busy for at least busyDelay.
func (a *App) busyHidesCursor(now time.Time) bool {
	return a.scr.Busy && !a.busySince.IsZero() && now.Sub(a.busySince) >= busyDelay
}

// blit draws the whole screen texture onto the window, replacing what is
// there. The texture may be larger than the window while a resize is
// pending; only the window's part is drawn, at its own size.
func (a *App) blit(t *glr.Texture) {
	if t == nil {
		return
	}
	w, h := float32(min(a.pixW, t.W)), float32(min(a.pixH, t.H))
	a.gl.SetBlend(glr.Replace)
	a.gl.Draw(t, 0, 0, w, h, 0, 0, w, h, glr.White)
	a.gl.SetBlend(glr.Alpha)
}

// FillRect implements paint.Painter.
func (a *App) FillRect(x, y, w, h int, c screen.Color) {
	a.gl.Fill(x, y, w, h, glr.RGB(uint32(c)))
}

// DrawGlyph implements paint.Painter. Glyphs are queued in glr with the
// fills around them and drawn in one call per flushGlyphs.
func (a *App) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	r, ok := a.glyphs[g]
	if !ok {
		px, py, fits := a.packer.Alloc(g.W, g.H)
		if !fits {
			// Atlas full: draw what is queued, then start over.
			a.flushGlyphs()
			a.resetAtlas()
			if px, py, fits = a.packer.Alloc(g.W, g.H); !fits {
				return
			}
		}
		if g.RGBA != nil {
			a.upload = append(a.upload[:0], g.RGBA...)
		} else {
			a.upload = atlas.AlphaToRGBA(g.Pix, g.W, g.H, g.Stride, a.upload)
		}
		a.gl.Update(a.atlasTex, px, py, g.W, g.H, a.upload)
		r = rect{px, py, g.W, g.H}
		a.glyphs[g] = r
	}
	col := glr.RGB(uint32(c))
	if g.RGBA != nil {
		// A color glyph (emoji) keeps its own colors.
		col = glr.White
	}
	a.gl.Draw(a.atlasTex, float32(r.x), float32(r.y), float32(r.w), float32(r.h),
		float32(x), float32(y), float32(r.w), float32(r.h), col)
}

// flushGlyphs draws what is queued.
func (a *App) flushGlyphs() {
	a.gl.Flush()
}
