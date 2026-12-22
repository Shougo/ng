//go:build integration

package test

import (
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Shougo/ng/internal/font"
	"github.com/Shougo/ng/internal/msgpack"
	"github.com/Shougo/ng/internal/nvim"
	"github.com/Shougo/ng/internal/paint"
	"github.com/Shougo/ng/internal/rpc"
	"github.com/Shougo/ng/internal/screen"
)

// tee keeps a copy of everything read from the connection.
type tee struct {
	net.Conn
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *tee) Read(p []byte) (int, error) {
	n, err := t.Conn.Read(p)
	t.mu.Lock()
	t.buf.Write(p[:n])
	t.mu.Unlock()
	return n, err
}

func (t *tee) len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.Len()
}

// record starts Neovim with a cols x rows UI, runs setup and types keys one
// after another, each once the screen has settled. It returns the bytes
// Neovim sent before the first key and from then on.
func record(b *testing.B, cols, rows int, setup string, keys []string) (before, after []byte) {
	b.Helper()
	bin := os.Getenv("NG_TEST_NVIM")
	if bin == "" {
		bin = "nvim"
	}
	sock := filepath.Join(b.TempDir(), "s")
	cmd := exec.Command(bin, "--clean", "-n", "-i", "NONE", "--headless", "--listen", sock)
	if err := cmd.Start(); err != nil {
		b.Skipf("cannot start nvim: %v", err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	var conn net.Conn
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var err error
		if conn, err = net.Dial("unix", sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			b.Fatal(err)
		}
	}
	t := &tee{Conn: conn}
	flushed := make(chan struct{}, 1000)
	nv := &nvim.Nvim{Client: rpc.NewClient(t, func(method string, params []any) {
		if method == "redraw" {
			flushed <- struct{}{}
		}
	}, nil)}
	go nv.Serve()
	defer nv.Close()
	// settle waits for a redraw, then until none has come for a while.
	settle := func(quiet time.Duration) {
		select {
		case <-flushed:
		case <-time.After(2 * time.Second):
			b.Fatal("no redraw")
		}
		for {
			select {
			case <-flushed:
			case <-time.After(quiet):
				return
			}
		}
	}
	if err := nv.Attach(cols, rows); err != nil {
		b.Fatal(err)
	}
	if _, err := nv.Call("nvim_exec2", setup, map[string]any{}); err != nil {
		b.Fatal(err)
	}
	settle(300 * time.Millisecond)
	n := t.len()
	for _, k := range keys {
		if err := nv.Input(k); err != nil {
			b.Fatal(err)
		}
		settle(20 * time.Millisecond)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	all := bytes.Clone(t.buf.Bytes())
	return all[:n], all[n:]
}

// decodeAll decodes every message of stream and passes on the params of
// the redraws.
func decodeAll(b *testing.B, stream []byte, redraw func(params []any)) {
	d := msgpack.NewDecoder(bytes.NewReader(stream))
	for {
		v, err := d.Decode()
		if err == io.EOF {
			return
		}
		if err != nil {
			b.Fatal(err)
		}
		msg, _ := v.([]any)
		if len(msg) == 3 && msg[1] == "redraw" {
			redraw(msg[2].([]any))
		}
	}
}

// discard is a painter that draws nothing: what remains is the CPU's part
// of a frame, before the GPU.
type discard struct{}

func (discard) FillRect(x, y, w, h int, c screen.Color)           {}
func (discard) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {}

// BenchmarkRedraw measures what ng does with redraws recorded from a real
// Neovim on a 200x60 grid: decoding them, applying them to the screen, and
// applying them and painting the changed rows. One iteration is the whole
// recording; ms/flush is the time per flush.
//
//	go test -tags integration -run '^$' -bench Redraw ./test/
func BenchmarkRedraw(b *testing.B) {
	const cols, rows = 200, 60
	times := func(n int, key string) []string { return strings.Fields(strings.Repeat(key+" ", n)) }
	for _, sc := range []struct {
		name, setup string
		keys        []string
	}{
		{"page", "edit ../internal/font/font.go", times(15, "<C-f>")},
		{"line", "edit ../internal/font/font.go", times(100, "<C-e>")},
		// Two windows, tree-sitter highlighting and search matches.
		{"colors", `edit $VIMRUNTIME/lua/vim/lsp.lua
			set number cursorline list
			let @/ = '\w\+('
			set hlsearch
			vsplit
			windo set scrollbind`, times(15, "<C-f>")},
		{"japanese", `call setline(1, repeat(readfile('../docs/screenshots/sample.md')->map({_, v -> v .. v .. v}), 60))
			set filetype=markdown`, times(15, "<C-f>")},
	} {
		b.Run(sc.name, func(b *testing.B) {
			before, after := record(b, cols, rows, sc.setup, sc.keys)
			s := screen.New(cols, rows)
			decodeAll(b, before, func(p []any) { s.HandleRedraw(p) })
			f, err := font.NewSet("DejaVu Sans Mono,monospace:h11", "", 96, 0)
			if err != nil {
				b.Skip(err)
			}
			defer f.Close()
			var redraws [][]any
			flushes := 0
			decodeAll(b, after, func(p []any) {
				redraws = append(redraws, p)
				if flush, _ := s.HandleRedraw(p); flush {
					flushes++
				}
			})
			perFlush := func(b *testing.B) {
				b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(b.N*flushes), "ms/flush")
			}
			b.Run("decode", func(b *testing.B) {
				b.SetBytes(int64(len(after)))
				b.ReportAllocs()
				for b.Loop() {
					decodeAll(b, after, func([]any) {})
				}
				perFlush(b)
			})
			b.Run("apply", func(b *testing.B) {
				for b.Loop() {
					for _, p := range redraws {
						s.HandleRedraw(p)
						s.TakeDirty()
					}
				}
				perFlush(b)
			})
			b.Run("paint", func(b *testing.B) {
				for b.Loop() {
					for _, p := range redraws {
						flush, _ := s.HandleRedraw(p)
						if !flush {
							continue
						}
						for _, r := range s.TakeDirty() {
							paint.Row(discard{}, s, f, r)
						}
					}
				}
				perFlush(b)
			})
		})
	}
}
