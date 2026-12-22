package msgpack

import (
	"bytes"
	"testing"
)

// fullScreen is the encoding of a "redraw" notification that fills a cols x
// rows screen with mixed ASCII and Japanese text in several highlights, a
// cell at a time: the worst case, as Neovim sends only cells that changed
// and a repeated cell once. BenchmarkRedraw in package test has real ones.
func fullScreen(tb testing.TB, cols, rows int) []byte {
	params := []any{}
	for r := range rows {
		cells := []any{}
		for col := 0; col < cols; {
			if col%20 < 10 && col+2 <= cols {
				cells = append(cells, []any{"漢", col % 3}, []any{""})
				col += 2
			} else {
				cells = append(cells, []any{string(rune('a' + col%26)), col % 3})
				col++
			}
		}
		params = append(params, []any{"grid_line", []any{1, r, 0, cells, false}})
	}
	b, err := Marshal([]any{2, "redraw", append(params, []any{"flush"})})
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// BenchmarkDecodeFullScreen measures decoding a full-screen redraw of a
// 200x60 grid.
func BenchmarkDecodeFullScreen(b *testing.B) {
	msg := fullScreen(b, 200, 60)
	r := bytes.NewReader(msg)
	d := NewDecoder(r)
	b.SetBytes(int64(len(msg)))
	b.ReportAllocs()
	for b.Loop() {
		r.Reset(msg)
		if _, err := d.Decode(); err != nil {
			b.Fatal(err)
		}
	}
}
