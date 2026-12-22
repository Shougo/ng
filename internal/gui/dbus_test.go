package gui

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMayLaunchBus(t *testing.T) {
	empty, file, bus := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(file, "bus"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(bus, "bus"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, c := range []struct {
		addr, runtimeDir, display string
		want                      bool
	}{
		{"unix:path=/run/user/1000/bus", "", ":0", false},
		{"autolaunch:", bus, ":0", true},
		{"", "", ":0", true},
		{"", empty, ":0", true},
		{"", file, ":0", true},
		{"", bus, ":0", false},
		{"", "", "", false},
	} {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", c.addr)
		t.Setenv("XDG_RUNTIME_DIR", c.runtimeDir)
		t.Setenv("DISPLAY", c.display)
		if got := mayLaunchBus(); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
		release := holdForks()
		free := syscall.ForkLock.TryLock()
		if free {
			syscall.ForkLock.Unlock()
		}
		if free == c.want {
			t.Errorf("%+v: a program could be started: %v", c, free)
		}
		release()
		if !syscall.ForkLock.TryLock() {
			t.Fatalf("%+v: still held after release", c)
		}
		syscall.ForkLock.Unlock()
	}
}
