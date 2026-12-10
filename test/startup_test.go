//go:build integration

package test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Shougo/ng/internal/nvim"
	"github.com/Shougo/ng/internal/screen"
)

// Errors from startup files must be visible, like Neovim in a terminal
// shows them: either Neovim shows them in the UI itself (it reads the
// config after the UI attached), or ng shows what went to stderr.
func TestStartupErrorIsShown(t *testing.T) {
	h := start(t, 60, 8, false, "--cmd", "call NgNoSuchFunction()")
	h.nv.ReportStartupErrors()
	h.waitFor("E117 on screen", func(s *screen.Screen) bool {
		return strings.Contains(s.Dump(), "E117")
	})
	// Neovim waits for Enter like in a terminal; the UI keeps working.
	h.input("<CR>ok<Esc>")
}

// Attaching to a Neovim that waits at a "Press ENTER" prompt (for example
// left open by a GUI that crashed) must work: the attach completes, the
// prompt can be answered, and if Neovim reports that it is blocked, ng is
// told so (and shows a message in the window). Whether Neovim blocks
// requests at such prompts depends on its version; ng must work either
// way, which is what this test checks.
func TestAttachToServerAtPrompt(t *testing.T) {
	h := start(t, 60, 8, false)
	h.input(":echo \"one\\ntwo\\nthree\"<CR>")
	h.waitFor("hit-enter prompt", func(s *screen.Screen) bool {
		return strings.Contains(s.Dump(), "Press ENTER")
	})
	reported, _ := h.nv.Blocking()
	addr := h.nv.Addr
	h.nv.Close() // the GUI "crashes" at the prompt

	h2, nv := reconnect(t, addr)
	blocked := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- nv.Prepare(nvim.Bootstrap, 60, 8, func() { blocked <- struct{}{} })
	}()
	if reported {
		select {
		case <-blocked:
		case <-time.After(5 * time.Second):
			t.Fatal("Neovim reported blocking, but Prepare did not")
		}
	}
	// Answer the prompt, as the user would (seeing it or not).
	if err := nv.Input("<CR>"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("attach did not finish after answering the prompt")
	}
	if v, err := nv.Call("nvim_get_var", "ng"); err != nil || v != int64(1) {
		t.Errorf("g:ng = %#v, %v", v, err)
	}
	h2.waitFor("prompt answered", func(s *screen.Screen) bool {
		return s.Width == 60 && !strings.Contains(s.Dump(), "Press ENTER")
	})
	t.Logf("Neovim reported blocking at the hit-enter prompt: %v", reported)
}

// An input() prompt runs in command line mode, where Neovim keeps
// answering requests: attaching is not blocked at all, and the prompt is
// shown in the new UI.
func TestAttachDuringInputPrompt(t *testing.T) {
	h := start(t, 60, 8, false)
	h.input(":let g:answer = input('ng-prompt> ')<CR>")
	h.waitFor("prompt", func(s *screen.Screen) bool { return strings.Contains(s.Dump(), "ng-prompt>") })
	addr := h.nv.Addr
	h.nv.Close()

	h2, nv := reconnect(t, addr)
	called := false
	if err := nv.Prepare("vim.g.ng = 1", 60, 8, func() { called = true }); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("input() reported as blocking")
	}
	h2.waitFor("prompt in the new UI", func(s *screen.Screen) bool { return strings.Contains(s.Dump(), "ng-prompt>") })
	nv.Input("yes<CR>")
	for i := 0; i < 100; i++ {
		if v, err := nv.Call("nvim_get_var", "answer"); err == nil {
			if v != "yes" {
				t.Errorf("g:answer = %#v", v)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("answer not received")
}

// reconnect attaches a second client to addr (without a UI yet).
func reconnect(t *testing.T, addr string) (*harness, *nvim.Nvim) {
	t.Helper()
	h := &harness{t: t, scr: screen.New(60, 8), flushed: make(chan struct{}, 1),
		uiEntered: make(chan struct{}, 1), enterFlush: make(chan map[string]any, 1)}
	var nv *nvim.Nvim
	var err error
	for i := 0; i < 50; i++ {
		if nv, err = nvim.Connect(addr, h.onNotify, nil); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	h.nv = nv
	go nv.Serve()
	t.Cleanup(func() { nv.Notify("nvim_command", "qall!") })
	return h, nv
}

// init.vim must be able to detect ng: g:ng exists before the user's config
// is read, although the UI attaches only afterwards.
func TestGNgVisibleInConfig(t *testing.T) {
	h := start(t, 40, 6, false, "--cmd", "let g:seen_ng = exists('g:ng')")
	v, err := h.nv.Call("nvim_get_var", "seen_ng")
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := v.(int64); !ok || n != 1 {
		t.Errorf("exists('g:ng') during startup = %#v, want 1", v)
	}
}

// Like the TUI, Neovim must read the user's config only after ng's UI has
// attached: plugins such as vim._core.ui2 and anything that looks at
// nvim_list_uis(), &lines or &columns while starting depend on it.
func TestConfigRunsWithUIAttached(t *testing.T) {
	h := start(t, 61, 9, false,
		"-c", "let g:c_uis = len(nvim_list_uis())",
		"-c", "let g:c_size = [&columns, &lines]")
	var uis, size any
	for i := 0; i < 100; i++ {
		var err error
		if uis, err = h.nv.Call("nvim_get_var", "c_uis"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	size, _ = h.nv.Call("nvim_get_var", "c_size")
	if n, ok := uis.(int64); !ok || n != 1 {
		t.Errorf("UIs while reading the config: %#v, want 1", uis)
	}
	if s, ok := size.([]any); !ok || len(s) != 2 || s[0] != int64(61) || s[1] != int64(9) {
		t.Errorf("[&columns, &lines] while reading the config: %#v, want [61 9]", size)
	}
}

// vim._core.ui2 enabled from the config must work in ng as in the TUI:
// the command line it draws is highlighted.
func TestUI2CommandLineIsHighlighted(t *testing.T) {
	h := start(t, 60, 10, false,
		"-c", "lua vim.g.ui2_ok = pcall(function() require('vim._core.ui2').enable({}) end)")
	var ok any
	for i := 0; i < 100; i++ {
		var err error
		if ok, err = h.nv.Call("nvim_get_var", "ui2_ok"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ok != true {
		t.Skip("vim._core.ui2 is not available in this Neovim")
	}
	h.input(":echo 'ng'")
	h.waitFor("highlighted command line", func(s *screen.Screen) bool {
		for r := 0; r < s.Height; r++ {
			if !strings.Contains(row(s, r), "echo 'ng'") {
				continue
			}
			for c := 0; c < s.Width; c++ {
				if s.Cell(r, c).Text == "e" && s.Cell(r, c).HL != 0 {
					return true
				}
			}
		}
		return false
	})
	h.input("<Esc>")
}

// ng shows its window only after UIEnter, so that it appears once, with
// the fonts and size from the config. UIEnter must therefore arrive after
// the config (and -c commands) have run.
func TestUIEnterAfterConfig(t *testing.T) {
	h := start(t, 40, 6, false, "-c", "let g:c_done = 1")
	select {
	case <-h.uiEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("no UIEnter notification")
	}
	if v, err := h.nv.Call("nvim_get_var", "c_done"); err != nil || v != int64(1) {
		t.Errorf("config had not run at UIEnter: %#v, %v", v, err)
	}
}

// ng shows its window at the first flush after UIEnter, with the fonts in
// the UI options then. A 'guifont' set in the config must be there, even
// when the config flushed earlier (vim._core.ui2's enable() does, like
// :redraw here): Neovim holds UI events until a flush but sends the
// UIEnter notification at once, so the option_set can come after it
// (issue #4).
func TestConfigFontAtFlushAfterUIEnter(t *testing.T) {
	h := start(t, 40, 6, false, "-c", "redraw", "-c", "set guifont=NgTestFont:h12")
	select {
	case opts := <-h.enterFlush:
		if g := opts["guifont"]; g != "NgTestFont:h12" {
			t.Errorf("guifont at the first flush after UIEnter = %#v, want the config's", g)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no flush after UIEnter")
	}
}

// Attaching to a running server also sends UIEnter, so "ng --server"
// shows its window too.
func TestUIEnterOnReattach(t *testing.T) {
	h := start(t, 40, 6, false)
	<-h.uiEntered
	addr := h.nv.Addr
	h.nv.Close()

	h2, nv := reconnect(t, addr)
	if err := nv.Prepare(nvim.Bootstrap, 40, 6, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h2.uiEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("no UIEnter notification after reattaching")
	}
	// The window is shown at the flush that follows.
	select {
	case <-h2.enterFlush:
	case <-time.After(5 * time.Second):
		t.Fatal("no flush after UIEnter on reattaching")
	}
}

// CI runs the latest stable release and nightly: both must be supported.
func TestSupportedVersion(t *testing.T) {
	h := start(t, 40, 6, false)
	v, err := h.nv.Version()
	if err != nil {
		t.Fatal(err)
	}
	if v.Less(nvim.MinVersion) {
		t.Errorf("Neovim %s in CI is older than nvim.MinVersion %s", v, nvim.MinVersion)
	}
	t.Logf("Neovim %s", v)
}

// ng --listen PATH: the Neovim ng starts listens where scripts expect it,
// and starting a second one on the same path is refused.
func TestListenAddress(t *testing.T) {
	addr := filepath.Join(t.TempDir(), "work.sock")
	nv, err := nvim.Start(nvimBin(), addr, []string{"--clean", "-n", "-i", "NONE"}, nil, nil)
	if err != nil {
		t.Skipf("cannot start nvim: %v", err)
	}
	go nv.Serve()
	defer nv.Notify("nvim_command", "qall!")
	if err := nv.Prepare(nvim.Bootstrap, 40, 6, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := nv.Call("nvim_get_vvar", "servername"); err != nil || v != addr {
		t.Errorf("v:servername = %#v, %v; want %s", v, err, addr)
	}
	if _, err := nvim.Start(nvimBin(), addr, nil, nil, nil); err == nil ||
		!strings.Contains(err.Error(), "ng --server "+addr) {
		t.Errorf("second start on the same address: %v", err)
	}
}

// g:ng_* variables reach ng: those set in the config, later changes and
// removals. Paste's temporary variables must not.
func TestVarNotifications(t *testing.T) {
	h := start(t, 40, 6, false, "-c", "let g:ng_ime_insert_only = 0")
	want := func(name string, val any) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case p := <-h.vars:
				if len(p) == 2 && p[0] == name && reflect.DeepEqual(p[1], val) {
					return
				}
				if s, _ := p[0].(string); strings.HasPrefix(s, "ngpaste") || strings.HasPrefix(s, "ng_paste") {
					t.Errorf("paste variable reported: %v", p)
				}
			case <-deadline:
				t.Fatalf("no ng_var %s = %v", name, val)
			}
		}
	}
	want("ng_ime_insert_only", int64(0))
	h.input(":let g:ng_ime_insert_only = 1<CR>")
	want("ng_ime_insert_only", int64(1))
	h.input(":unlet g:ng_ime_insert_only<CR>")
	want("ng_ime_insert_only", nil)
	h.input("i")
	if err := h.nv.Paste("x"); err != nil {
		t.Fatal(err)
	}
	h.input("<Esc>")
	select {
	case p := <-h.vars:
		t.Errorf("unexpected ng_var %v", p)
	case <-time.After(300 * time.Millisecond):
	}
}
