//go:build integration

package test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Shougo/ng/internal/screen"
	"github.com/Shougo/ng/internal/width"
)

// Neovim's own idea of the screen. ng's screen model must agree with it
// cell by cell: that is what "behaves like the TUI" means.
const screenLua = `
local out = {}
for r = 1, vim.o.lines do
  local t = {}
  for c = 1, vim.o.columns do t[c] = vim.fn.screenstring(r, c) end
  out[r] = t
end
return out`

// matchesNvim waits until ng's screen model equals Neovim's screen.
func (h *harness) matchesNvim(what string) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var diff string
	for {
		v, err := h.nv.ExecLua(screenLua)
		if err != nil {
			h.t.Fatalf("%s: %v", what, err)
		}
		rows, _ := v.([]any)
		h.mu.Lock()
		diff = h.compare(rows)
		h.mu.Unlock()
		if diff == "" {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("%s: ng's screen differs from Neovim's:\n%s", what, diff)
		}
		select {
		case <-h.flushed:
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// compare returns a description of the differences, or "".
func (h *harness) compare(rows []any) string {
	s := h.scr
	if len(rows) != s.Height {
		return fmt.Sprintf("height: nvim %d, ng %d", len(rows), s.Height)
	}
	var b strings.Builder
	for r, rv := range rows {
		cols, _ := rv.([]any)
		if len(cols) != s.Width {
			return fmt.Sprintf("width: nvim %d, ng %d", len(cols), s.Width)
		}
		var want, got strings.Builder
		bad := false
		for c, cv := range cols {
			nv, _ := cv.(string)
			cell := s.Cell(r, c).Text
			if cell == "" {
				// Right half of a double-width character in ng; Neovim
				// may report it as "" or as the character itself.
				continue
			}
			if nv == "" {
				nv = " "
			}
			want.WriteString(nv)
			got.WriteString(cell)
			if nv != cell {
				bad = true
			}
		}
		if bad {
			fmt.Fprintf(&b, "row %d\n  nvim: %q\n  ng:   %q\n", r, want.String(), got.String())
		}
	}
	return b.String()
}

// cmdheight=0: entering the command line and command line completion must
// look exactly as Neovim says.
func TestCmdheightZeroMatchesNeovim(t *testing.T) {
	for _, stl := range []string{
		"STATUS",
		`%{'\ '->repeat(winwidth(0))}`, // a blank statusline
	} {
		t.Run(stl, func(t *testing.T) {
			h := start(t, 40, 10, false,
				"--cmd", "set cmdheight=0 laststatus=2",
				"--cmd", "set statusline="+stl)
			h.matchesNvim("initial screen")
			if stl == "STATUS" {
				h.waitFor("statusline on the last row", func(s *screen.Screen) bool {
					return strings.HasPrefix(row(s, 9), "STATUS")
				})
			}

			h.input(":")
			// Whether the statusline moves up or is covered by the command
			// line is Neovim's decision; ng must only agree with it.
			h.matchesNvim("after entering the command line")

			h.input("set filet")
			h.matchesNvim("while typing")
			h.input("<Tab>")
			h.matchesNvim("completion menu")
			h.input("<Tab><Tab>")
			h.matchesNvim("cycling completions")
			h.input("<Esc>")
			h.matchesNvim("after leaving the command line")
			if stl == "STATUS" {
				h.waitFor("statusline back on the last row", func(s *screen.Screen) bool {
					return strings.HasPrefix(row(s, 9), "STATUS")
				})
			}
		})
	}
}

// The same check for ordinary editing, scrolling and splits.
func TestEditingMatchesNeovim(t *testing.T) {
	h := start(t, 50, 12, false)
	h.input(":call setline(1, map(range(1, 60), {_, v -> v .. ' 日本語 ▽かな ' .. v}))<CR>")
	h.matchesNvim("text")
	h.input("<C-d>")
	h.matchesNvim("scroll down")
	h.input(":vsplit<CR>")
	h.matchesNvim("vertical split")
	h.input("<C-e><C-e>")
	h.matchesNvim("scroll in a split")
	h.input("ggi漢字<Esc>")
	h.matchesNvim("insert in a split")
	h.input(":split<CR>:resize 3<CR>")
	h.matchesNvim("horizontal split")
}

// With cmdheight=0 and a blended float, Neovim composes the command line
// of ui2 over the text below it and writes one cell per key, so a cell
// of the command line can cover one half of a double-width character
// there. ng must blank the other half, as a terminal does: a right half
// left behind made the cell before it double-width, and a left half
// left behind was drawn over the next cell.
func TestCmdheightZeroOverDoubleWidth(t *testing.T) {
	h := start(t, 40, 6, false,
		"--cmd", "set cmdheight=0 laststatus=0 winblend=20",
		"-c", "lua vim.g.ui2_ok = pcall(function() require('vim._core.ui2').enable({}) end)")
	var ok any
	for range 100 {
		var err error
		if ok, err = h.nv.Call("nvim_get_var", "ui2_ok"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ok != true {
		t.Skip("vim._core.ui2 is not available in this Neovim")
	}
	h.input(":call setline(1, map(range(1, 20), {_, v -> v .. '. 起動し直して'}))<CR>")
	h.waitFor("text on the last row", func(s *screen.Screen) bool {
		return strings.HasPrefix(row(s, 5), "6. 起動し直して")
	})
	typed := ""
	for _, k := range []string{":", "c", "a", "l", "l", " ", "l"} {
		h.input(k)
		typed += k
		h.waitFor("cursor after "+typed, func(s *screen.Screen) bool {
			return s.CursorRow == 5 && s.CursorCol == len(typed)
		})
		h.mu.Lock()
		err := halvesPaired(h.scr, 5)
		h.mu.Unlock()
		if err != "" {
			t.Fatalf("after %q: %s", typed, err)
		}
	}
	h.input("<Esc>")
}

// halvesPaired reports a right half (a cell with empty text) that does
// not follow a double-width character, or "".
func halvesPaired(s *screen.Screen, r int) string {
	for c := range s.Width {
		if s.Cell(r, c).Text != "" {
			continue
		}
		if c == 0 {
			return "right half at column 0"
		}
		left := []rune(s.Cell(r, c-1).Text)
		if len(left) == 0 || width.Rune(left[0], false) != 2 {
			return fmt.Sprintf("right half at column %d after %q", c, s.Cell(r, c-1).Text)
		}
	}
	return ""
}
