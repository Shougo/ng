package nvim

import (
	"fmt"
	"os"
	"strings"

	"github.com/Shougo/ng/internal/msgpack"
)

// Prepare runs the bootstrap Lua and attaches the UI.
//
// It may block for a long time: a Neovim that is waiting for input (an
// input() or "Press ENTER" prompt, or a :confirm dialog left open by a GUI
// that crashed) handles ordinary requests only after the prompt is
// answered. The GUI therefore calls Prepare from a goroutine and keeps
// drawing and sending keys meanwhile. nvim_get_mode is answered even while
// Neovim waits, so onBlocked (if not nil) is called first in that case and
// the GUI can tell the user what is going on.
//
// With cols or rows 0 the UI attaches at Neovim's own 'columns' and
// 'lines': a server keeps the size of a UI that went away, so ng
// reattaching after a crash comes back at the same size.
func (n *Nvim) Prepare(bootstrap string, cols, rows int, onBlocked func()) error {
	if blocked, err := n.Blocking(); err != nil {
		return err
	} else if blocked && onBlocked != nil {
		onBlocked()
	}
	if bootstrap != "" {
		ch, err := n.ChannelID()
		if err != nil {
			return err
		}
		if _, err := n.ExecLua(bootstrap, ch); err != nil {
			return err
		}
	}
	if cols <= 0 || rows <= 0 {
		var err error
		if cols, rows, err = n.Size(); err != nil {
			return err
		}
	}
	return n.Attach(cols, rows)
}

// Size returns Neovim's 'columns' and 'lines'.
func (n *Nvim) Size() (cols, rows int, err error) {
	v, err := n.ExecLua("return { vim.o.columns, vim.o.lines }")
	if err != nil {
		return 0, 0, err
	}
	a, _ := v.([]any)
	if len(a) != 2 {
		return 0, 0, fmt.Errorf("nvim: size %#v", v)
	}
	c, err1 := msgpack.ToInt(a[0])
	r, err2 := msgpack.ToInt(a[1])
	if err1 != nil || err2 != nil || c < 1 || r < 1 {
		return 0, 0, fmt.Errorf("nvim: size %#v", v)
	}
	return int(c), int(r), nil
}

// ChannelID returns the id of ng's own channel in Neovim (for rpcnotify
// from Lua). nvim_get_chan_info(0) means "the calling channel".
func (n *Nvim) ChannelID() (int64, error) {
	v, err := n.Call("nvim_get_chan_info", 0)
	if err != nil {
		return 0, err
	}
	m, _ := v.(map[string]any)
	id, err := msgpack.ToInt(m["id"])
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("nvim: no channel id in %#v", v)
	}
	return id, nil
}

// Blocking reports whether Neovim is waiting for input. nvim_get_mode is
// a "fast" function that Neovim answers even then.
func (n *Nvim) Blocking() (bool, error) {
	v, err := n.Call("nvim_get_mode")
	if err != nil {
		return false, err
	}
	m, _ := v.(map[string]any)
	b, _ := m["blocking"].(bool)
	return b, nil
}

// StartupErrors returns what Neovim wrote to stderr while starting and
// removes the log. It returns "" when ng did not start this Neovim.
func (n *Nvim) StartupErrors() string {
	if n.LogPath == "" {
		return ""
	}
	out, _ := os.ReadFile(n.LogPath)
	os.Remove(n.LogPath) // Neovim keeps writing to the unlinked file
	n.LogPath = ""
	return strings.TrimRight(string(out), "\n")
}

// ReportStartupErrors shows startup errors in Neovim itself, as an
// ErrorMsg with a "Press ENTER" prompt, as if Neovim had been started in a
// terminal. It must be called after the UI is attached. It reports
// whether there was anything to show.
func (n *Nvim) ReportStartupErrors() bool {
	msg := n.StartupErrors()
	if msg == "" {
		return false
	}
	var chunks []any
	for i, line := range strings.Split(msg, "\n") {
		if i > 0 {
			chunks = append(chunks, []any{"\n"})
		}
		chunks = append(chunks, []any{line, "ErrorMsg"})
	}
	n.Notify("nvim_echo", chunks, true, map[string]any{})
	return true
}
