package kitty

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// useShmDir points shmDir at a fresh directory for the test.
func useShmDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := shmDir
	shmDir = dir
	t.Cleanup(func() { shmDir = old })
	return dir
}

func writeShm(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

// What mpv --vo=kitty --vo-kitty-use-shm=yes writes for a frame, with the
// image id neokitty adds: m=1 although no chunk follows.
func TestSharedMemoryFrame(t *testing.T) {
	dir := useShmDir(t)
	writeShm(t, dir, "mpv-kitty-0x1", []byte{255, 0, 0, 0, 255, 0})
	term := New()
	term.Feed([]byte("\x1b[3;4H" + seq("a=T,t=s,f=24,s=2,v=1,i=7,C=1,q=2,m=1,c=1,r=1", b64("/mpv-kitty-0x1"))))
	img := term.Image(7)
	if img == nil || img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
		t.Fatalf("image %v", img)
	}
	if r, g, b, a := img.At(1, 0).RGBA(); r != 0 || g != 0xffff || b != 0 || a != 0xffff {
		t.Errorf("pixel 1 = %v", img.At(1, 0))
	}
	if ps := term.Placements(); len(ps) != 1 || ps[0].Row != 2 || ps[0].Col != 3 {
		t.Errorf("placements %+v", ps)
	}
	if exists(dir, "mpv-kitty-0x1") {
		t.Error("the object was not removed")
	}
	// The next command is not taken for a continuation chunk.
	term.Feed([]byte(seq("a=d,d=A,q=2", "")))
	if len(term.Placements()) != 0 || term.Image(7) != nil {
		t.Error("a=d after the frame was not handled")
	}
}

func TestSharedMemorySizeOffsetPNG(t *testing.T) {
	dir := useShmDir(t)
	p := pngBytes(t, 3, 2)
	writeShm(t, dir, "obj", append(append([]byte("junk"), p...), "tail"...))
	term := New()
	term.Feed([]byte(seq(fmt.Sprintf("a=t,t=s,f=100,i=3,O=4,S=%d", len(p)), b64("obj"))))
	if img := term.Image(3); img == nil || img.Bounds().Dx() != 3 {
		t.Fatalf("image %v, responses %q", img, term.TakeResponses())
	}
	if r := term.TakeResponses(); len(r) != 1 || !strings.Contains(r[0], ";OK") {
		t.Errorf("responses %q", r)
	}
}

// Every failure to read gets the same answer, and an object that was
// opened is removed even when its data is bad.
func TestSharedMemoryErrors(t *testing.T) {
	dir := useShmDir(t)
	if err := os.Mkdir(filepath.Join(dir, "adir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeShm(t, dir, "short", []byte{1, 2, 3})
	writeShm(t, dir, "target", []byte{1, 2, 3, 4})
	if err := os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing", "adir", "fifo", "link", "a/b", "..", "", "short"} {
		term := New()
		term.Feed([]byte(seq("a=t,t=s,f=32,s=1,v=1,i=1,S=4", b64(name))))
		if term.Image(1) != nil {
			t.Errorf("%q: loaded", name)
		}
		if r := term.TakeResponses(); len(r) != 1 || r[0] != "\x1b_Gi=1;EBADF:Failed to read image file\x1b\\" {
			t.Errorf("%q: responses %q", name, r)
		}
	}
	if exists(dir, "short") {
		t.Error("the short object was opened but not removed")
	}
	if !exists(dir, "target") {
		t.Error("the symlink was followed")
	}

	writeShm(t, dir, "garbage", []byte("not a png"))
	term := New()
	term.Feed([]byte(seq("a=t,t=s,f=100,i=2", b64("garbage"))))
	if r := term.TakeResponses(); len(r) != 1 || !strings.Contains(r[0], "EINVAL") {
		t.Errorf("garbage: responses %q", r)
	}
	if exists(dir, "garbage") {
		t.Error("the garbage object was not removed")
	}
}

// Clients (kitten icat) ask with a=q whether the terminal reads their
// shared memory: the object is read and removed, and the answer says
// whether that worked.
func TestSharedMemoryQuery(t *testing.T) {
	dir := useShmDir(t)
	writeShm(t, dir, "probe", []byte{0, 0, 0})
	term := New()
	term.Feed([]byte(seq("a=q,t=s,f=24,s=1,v=1,i=31", b64("/probe"))))
	if r := term.TakeResponses(); len(r) != 1 || r[0] != "\x1b_Gi=31;OK\x1b\\" {
		t.Errorf("responses %q", r)
	}
	if exists(dir, "probe") {
		t.Error("the object was not removed")
	}
	if term.Image(31) != nil {
		t.Error("a query stored the image")
	}
	term.Feed([]byte(seq("a=q,t=s,f=24,s=1,v=1,i=32", b64("/probe"))))
	if r := term.TakeResponses(); len(r) != 1 || !strings.Contains(r[0], "EBADF") {
		t.Errorf("missing: responses %q", r)
	}
}

// The real /dev/shm, as shm_open() makes objects on Linux.
func TestSharedMemoryDevShm(t *testing.T) {
	if _, err := os.Stat(shmDir); err != nil {
		t.Skip(err)
	}
	name := fmt.Sprintf("ng-kitty-test-%d", os.Getpid())
	writeShm(t, shmDir, name, []byte{9, 9, 9, 255})
	t.Cleanup(func() { os.Remove(filepath.Join(shmDir, name)) })
	term := New()
	term.Feed([]byte(seq("a=t,t=s,f=32,s=1,v=1,i=4,q=2", b64("/"+name))))
	if term.Image(4) == nil {
		t.Fatal("not loaded")
	}
	if exists(shmDir, name) {
		t.Error("not removed")
	}
}
