package gui

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/Shougo/ng/internal/msgpack"
	"github.com/Shougo/ng/internal/nvim"
	"github.com/Shougo/ng/internal/rpc"
	"github.com/Shougo/ng/internal/screen"
)

// SDL's values: cgo is not available in test files.
const (
	kmodShift = 0x0001 // SDL_KMOD_LSHIFT
	kmodCtrl  = 0x0040 // SDL_KMOD_LCTRL
	kmodSuper = 0x0400 // SDL_KMOD_LGUI
	kmodAlt   = 0x0100 // SDL_KMOD_LALT

	mouseButtonUp = 0x402 // SDL_EVENT_MOUSE_BUTTON_UP

)

// testApp returns an App whose keys arrive in the channel.
func testApp(t *testing.T) (*App, <-chan string) {
	t.Helper()
	ours, theirs := net.Pipe()
	t.Cleanup(func() { ours.Close(); theirs.Close() })
	keys := make(chan string, 16)
	go func() {
		dec := msgpack.NewDecoder(theirs)
		for {
			v, err := dec.Decode()
			if err != nil {
				return
			}
			msg := v.([]any) // [2, "nvim_input", [keys]]
			keys <- msg[2].([]any)[0].(string)
		}
	}()
	a := New()
	a.scr = screen.New(80, 24)
	a.nv = &nvim.Nvim{Client: rpc.NewClient(ours, nil, nil)}
	a.textInput = true
	return a, keys
}

func TestTextAfterChord(t *testing.T) {
	press := func(ch rune, mod uint16) event { return event{key: uint32(ch), typed: uint32(ch), mod: mod} }
	for _, c := range []struct {
		name  string
		chord event
		text  string
		want  []string
	}{
		{"its own text", press('a', kmodSuper), "a", []string{"<D-a>"}},
		{"Shift changes the character", event{key: '1', typed: '!', mod: kmodAlt | kmodShift}, "end", []string{"<M-!>"}},
		{"Shift+Space", press(' ', kmodShift), " ", []string{"<S-Space>"}},
		{"text committed without a key event", press('f', kmodCtrl), "あ", []string{"<C-f>", "あ"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, keys := testApp(t)
			a.keyDown(c.chord)
			a.commit(event{text: c.text})
			a.commit(event{text: "end"})
			var got []string
			for {
				select {
				case k := <-keys:
					if k != "end" {
						got = append(got, k)
						continue
					}
				case <-time.After(5 * time.Second):
					t.Fatal("the last key did not arrive")
				}
				break
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("sent %q, want %q", got, c.want)
			}
		})
	}
}

// A button released while Neovim has the mouse off is not held any more.
func TestReleaseWithMouseOff(t *testing.T) {
	a, _ := testApp(t)
	a.pointer.button, a.pointer.dragAt = "left", time.Now()
	a.scr.MouseEnabled = false
	a.mouse(event{typ: mouseButtonUp, button: 1})
	if a.pointer.button != "" || !a.pointer.dragAt.IsZero() {
		t.Errorf("button %q still held, drag at %v", a.pointer.button, a.pointer.dragAt)
	}
}

// A second button does not take over from, or end, the drag of the first.
func TestSecondButton(t *testing.T) {
	const left, right = 1, 4 // SDL_BUTTON_LMASK, SDL_BUTTON_RMASK
	var p pointer
	if !p.press("left", left) || p.press("right", left|right) || p.release("right") || p.button != "left" {
		t.Fatalf("a second button during a drag: button %q", p.button)
	}
	if !p.release("left") || p.button != "" {
		t.Fatalf("first button released: button %q", p.button)
	}
	if p.release("right") {
		t.Error("release of a button whose press was ignored")
	}
	// The release of the left button never came.
	p.button = "left"
	if !p.press("right", right) || p.button != "right" {
		t.Errorf("after a lost release: button %q", p.button)
	}
}
