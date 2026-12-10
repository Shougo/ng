// Package drirc keeps Mesa from reading its drirc.d directory while ng
// starts OpenGL.
package drirc

import (
	"os"
	"path/filepath"
	"strings"
)

// name is the variable that points Mesa at its drirc.d directory.
const name = "DRIRC_CONFIGDIR"

// set is true when Skip set the variable; Environ then keeps it from the
// programs ng starts.
var set bool

// Skip points Mesa at an empty drirc.d directory.
//
// While it initializes EGL, Mesa parses every XML file in its drirc.d
// directory (/usr/share/drirc.d). Each entry there is a workaround for
// some other application or game; none applies to ng. In dtty, the same
// change made the first frame about 5 ms sooner (38.2 to 33.2 ms, median
// of 21 runs on Wayland).
//
// It does nothing when the user set the variable, and when a system-wide
// /etc/drirc exists, which Mesa also skips while the variable is set. The
// per-user ~/.drirc is read either way. Neovim, and so the programs it
// runs, does not get the variable (Environ).
//
// It must be called before any other goroutine of ng runs, as setenv is
// not safe while C code (fontconfig, SDL) may read the environment.
func Skip() {
	if _, ok := os.LookupEnv(name); ok {
		return
	}
	if _, err := os.Stat("/etc/drirc"); err == nil {
		return
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return
	}
	dir := filepath.Join(cache, "ng", "drirc.d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	if os.Setenv(name, dir) == nil {
		set = true
	}
}

// Environ is the environment for a program ng starts: its own, without
// the variable that Skip set.
func Environ() []string {
	return without(os.Environ(), set)
}

func without(env []string, set bool) []string {
	if !set {
		return env
	}
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}
	return out
}
