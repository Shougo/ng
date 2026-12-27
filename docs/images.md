# Images (`vim.ui.img`)

2026-11-14, Neovim 0.13 nightly (v0.13.0-dev-2081).

## How Neovim sends images

`vim.ui.img` is not a UI event. `runtime/lua/vim/ui/img/_kitty.lua`
writes kitty graphics protocol sequences with `nvim_ui_send()`, which
reaches UIs with the `stdout_tty` option as `ui_send` events:

- transmit: `ESC _G f=100,a=t,t=d,i=<id>,q=2,m=1;<base64>` in 4096-byte
  chunks, continuation chunks carrying only `m`;
- place: `ESC 7`, `CSI ?25l`, `CSI <row>;<col> H`,
  `ESC _G a=p,i=,p=,C=1,q=2[,c=,r=,z=]`, `ESC 8`, `CSI ?25h`; an update
  places the same `(i, p)` again;
- delete: `a=d,d=i,i=<id>` or `a=d,d=A`;
- `_supported()`: `a=q,i=<id>,s=1,v=1` without `q`, answered through
  `nvim_ui_term_event("termresponse", ...)` with `ESC _G i=<id>;OK ESC \`.

Deleting with `d=i` keeps the image in the terminal, and `vim.ui.img`
does not use its id again. Like kitty, ng frees the images that are not
placed when all of them together exceed 320 MiB (as RGBA).

So ng acts as a terminal that speaks this part of the protocol (package
`kitty`) instead of using an ng-specific API: plugins written for kitty
work unchanged, and changes to the Lua side keep working as long as the
protocol stays the same.

## The cell size

Code that turns an image's size in pixels into cells asks the terminal
for its cell size with CSI 16t through `vim.tty.request()`, and waits for
the answer `CSI 6 ; height ; width t` (for example the `relative`
placements proposed for `vim.ui.img` in neovim#39496, which wait up to
600 ms and then use 10x20). ng answers it with the size of its cells
in pixels, through `nvim_ui_term_event("termresponse", ...)` like the
other replies, once its fonts are loaded. CSI 14t and 18t are not
answered.

## stdout_tty must be set after startup

Attaching with `stdout_tty` broke `TestGNgVisibleInConfig`. With a TTY
UI present at startup, `vim/_core/defaults.lua` asks the terminal for
its background color (OSC 11, plus a DSR probe) and waits up to 100 ms
with `vim.wait()` before the user's config runs, then reports E1568; it
also probes 'termguicolors'. ng does not answer those, so startup got
slower, and `vim.wait()` let RPC requests run in the middle of startup.
ng now sets the option with `nvim_ui_set_option` when its UIEnter
notification arrives. defaults.lua's UIEnter handler for terminals that
attach later checks the option at that moment, before ng sets it, so no
detection runs either.

With the option set, ng also receives sequences meant for real terminals
(OSC 9;4 progress, DA1 queries from the OSC 52 provider, kitty multiple
cursor shapes): the parser skips every sequence it does not handle.

## Images behave like text

Placements are kept in cells. On `grid_scroll` the placements whose
top-left cell lies in the region move by the same rows, and those that
leave the region are deleted, as the text is (kitty moves images with
scrolled text too). They are drawn over the grid at present time, after
the screen texture and before the cursor. Size: `c` and `r` fill those
cells; one of them keeps the aspect ratio; neither gives the image's own
pixel size.

A source rectangle (`x`, `y`, `w`, `h`, in the image's pixels) shows only
that part of the image, and the size above is then the part's. Neovim
does not send it, but plugins do, to crop an image that is partly
scrolled out of its window. Virtual placements always show the whole
image, as in kitty.

`grid_clear` does not delete placements: Neovim clears the grid for
`:redraw!` and resizes, and plugins do not place their images again
after those.

## Unicode placeholders

kitty's Unicode placeholders show an image as text: the client creates a
virtual placement (`a=p` or `a=T` with `U=1`, and `c`/`r` cells) and
writes cells whose text is U+10EEEE followed by diacritics that number
the tile's row and column (and the most significant byte of the image
id), with the image id in the foreground color and the placement id in
the underline color. Neovim passes these cells to ng as ordinary grid
text, so the image scrolls, is clipped by windows and floats, and can
appear in several windows at once, without the client placing it again.
`vim.ui.img`'s proposed `relative` placements (neovim#39496) and the
"virtual" placements of the proposed ext_images events (neovim#41287)
work this way.

- `kitty.Placeholder` reads a cell; missing diacritics are taken from the
  placeholder on the left, following the protocol's rules.
- `paint.Placeholders` draws the tiles, joining neighbouring cells of one
  image row into one `DrawImage`. It looks at the grid only while a
  virtual placement exists. The image is fitted into the placement's
  cells keeping its aspect ratio, and centered, as kitty and Ghostty do.
- `paint.Row` does not draw the placeholder's glyph.
- Virtual placements have no position: they are not moved by
  `grid_scroll`, nor deleted by `grid_clear` or `a=d,d=a`; `d=i` deletes
  them.
- U+10EEEE is an ambiguous width character: with 'ambiwidth' "double"
  Neovim gives it two cells, and ng draws one cell's worth of the tile in
  the left one.

## Shared memory (t=s)

Plugins that pass on what programs in `:terminal` write may send
`t=s`: the payload is the base64 name of a POSIX shared memory object
that holds the data (neokitty does this for mpv's
`--vo=kitty --vo-kitty-use-shm=yes`). ng reads the object from
`/dev/shm` (where glibc's `shm_open()` keeps it), honours `S` and `O`,
and unlinks it once opened, as the protocol asks. As in kitty, `m` is
ignored for `t=s` (mpv sets `m=1` on every frame and sends no further
chunk), every failure to read gets the same `EBADF:Failed to read image
file` answer, and `a=q` with `t=s` reads (and removes) the object so
that the answer says whether reading works. The object must be on the
machine ng runs on: with `--server` to another machine the name does
not exist there and the transmission fails.

## Tests

- `internal/kitty`: the exact byte sequences `_kitty.lua` writes, split
  at every 5 bytes, mixed with foreign sequences; scrolling; raw RGBA.
- `internal/paint` (`TestImages`): pixels of a placed and of a clipped
  image.
- `test/images_test.go` (`TestUIImg`, skipped before 0.13): a real
  Neovim calls `_supported()`, `set()`, moves the image, scrolls the
  window with `2<C-e>` and deletes it. `TestCellSizeQuery` (0.13): the
  answer to CSI 16t reaches `vim.tty.request()`. `TestPlaceholderImage`:
  placeholder cells in a buffer, highlighted with the image id, draw the
  image there, and it moves up with `<C-e>`.
- `internal/kitty` (`TestPlaceholder`, `TestVirtualPlacement`) and
  `internal/paint` (`TestPlaceholders`, `TestPlaceholderFit`): the
  diacritic rules, and the pixels of the tiles.
