package drirc

import (
	"os"
	"slices"
	"testing"
)

func TestWithout(t *testing.T) {
	env := []string{"HOME=/home/a", "DRIRC_CONFIGDIR=/c/ng/drirc.d", "DRIRC_CONFIGDIR_X=1"}
	if got := without(env, false); !slices.Equal(got, env) {
		t.Errorf("not set by ng: got %q, want it unchanged", got)
	}
	want := []string{"HOME=/home/a", "DRIRC_CONFIGDIR_X=1"}
	if got := without(env, true); !slices.Equal(got, want) {
		t.Errorf("set by ng: got %q, want %q", got, want)
	}
	if env[1] != "DRIRC_CONFIGDIR=/c/ng/drirc.d" {
		t.Errorf("the input was changed: %q", env)
	}
}

func TestSkip(t *testing.T) {
	if _, err := os.Stat("/etc/drirc"); err == nil {
		t.Skip("/etc/drirc exists: Skip leaves the variable alone")
	}
	t.Setenv(name, "") // restored after the test
	os.Unsetenv(name)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Cleanup(func() { set = false })
	Skip()
	dir, ok := os.LookupEnv(name)
	if !ok || !set {
		t.Fatalf("Skip did not set %s", name)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("%s=%s is not a directory: %v", name, dir, err)
	}
	for _, kv := range Environ() {
		if len(kv) >= len(name)+1 && kv[:len(name)+1] == name+"=" {
			t.Errorf("Environ has %s", kv)
		}
	}
}
