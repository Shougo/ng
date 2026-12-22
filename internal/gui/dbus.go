package gui

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// holdForks keeps Neovim from being started while SDL_Init runs, if that
// may start a D-Bus session bus. release lets it start.
//
// Without the address of a session bus, libdbus (used by SDL_Init) runs
// dbus-launch and reads its output until end of file, from pipes that are
// not close-on-exec. ng starts Neovim at the same time, on another
// goroutine: a Neovim forked between the two inherited the write ends and
// kept them open, so the read never ended and no window appeared. Go's
// ForkLock is there for descriptors like these. With a bus, as on most
// desktops, there are no pipes, and the two still start in parallel.
func holdForks() (release func()) {
	if !mayLaunchBus() {
		return func() {}
	}
	syscall.ForkLock.RLock()
	return syscall.ForkLock.RUnlock
}

// mayLaunchBus reports whether libdbus will look for the session bus with
// dbus-launch: no address is set, there is no bus of the user's in
// $XDG_RUNTIME_DIR, and there is an X display to look on.
func mayLaunchBus() bool {
	if addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); addr != "" {
		return strings.Contains(addr, "autolaunch:")
	}
	if os.Getenv("DISPLAY") == "" {
		return false
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return true
	}
	fi, err := os.Lstat(filepath.Join(dir, "bus"))
	if err != nil || fi.Mode().Type() != os.ModeSocket {
		return true
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return !ok || int(st.Uid) != os.Getuid()
}
