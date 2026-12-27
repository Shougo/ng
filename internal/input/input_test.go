package input

import "testing"

func TestSpecialKey(t *testing.T) {
	cases := []struct {
		k    Key
		m    Mod
		want string
	}{
		{KeyEscape, 0, "<Esc>"},
		{KeyEnter, 0, "<CR>"},
		{KeyTab, ModShift, "<S-Tab>"},
		{KeyUp, ModCtrl, "<C-Up>"},
		{KeyF1, 0, "<F1>"},
		{KeyF1 + 11, ModAlt, "<M-F12>"},
		{KeyBackspace, ModCtrl | ModShift, "<C-S-BS>"},
		{KeySpace, 0, ""},
		{KeySpace, ModCtrl, "<C-Space>"},
		{KeyNone, ModCtrl, ""},
	}
	for _, c := range cases {
		if got := SpecialKey(c.k, c.m); got != c.want {
			t.Errorf("SpecialKey(%d,%d)=%q want %q", c.k, c.m, got, c.want)
		}
	}
}

func TestChordKey(t *testing.T) {
	cases := []struct {
		ch    rune
		typed rune
		m     Mod
		want  string
	}{
		{'a', 'a', 0, ""},
		{'a', 'A', ModShift, ""},
		{'a', 'a', ModCtrl, "<C-a>"},
		{'a', 'A', ModCtrl | ModShift, "<C-a>"},
		{'x', 'x', ModAlt, "<M-x>"},
		{'x', 'X', ModAlt | ModShift, "<M-X>"},
		{'x', 'X', ModSuper | ModShift, "<D-X>"},
		{'x', 'X', ModCtrl | ModAlt | ModShift, "<C-M-x>"},
		{'<', '<', ModCtrl, "<C-lt>"},
		{'\\', '\\', ModCtrl, "<C-Bslash>"},
		{'|', '|', ModAlt, "<M-Bar>"},
		{'1', '!', ModCtrl | ModShift, "<C-S-1>"},
		{'1', '!', ModAlt | ModShift, "<M-!>"},
		{',', '<', ModAlt | ModShift, "<M-lt>"},
		{'<', '>', ModAlt | ModShift, "<M->>"},
		{'\\', '|', ModAlt | ModShift, "<M-Bar>"},
		{'é', 'É', ModAlt | ModShift, "<M-É>"},
		{'/', '/', ModAlt | ModShift, "<S-M-/>"},   // Shift types nothing else
		{'x', 'x', ModAlt | ModShift, "<M-X>"},     // with CapsLock
		{'1', 0, ModAlt | ModShift, "<S-M-1>"},     // no character
		{'1', '!', ModAlt, "<M-1>"},                // not from Shift
		{'1', '!', ModSuper | ModShift, "<S-D-1>"}, // as terminals send it
		{'1', '!', ModCtrl | ModAlt | ModShift, "<C-S-M-1>"},
		{'^', '^', ModCtrl, "<C-^>"},
		{']', ']', ModCtrl, "<C-]>"},
	}
	for _, c := range cases {
		if got := ChordKey(c.ch, c.typed, c.m); got != c.want {
			t.Errorf("ChordKey(%q,%q,%d)=%q want %q", c.ch, c.typed, c.m, got, c.want)
		}
	}
}

func TestText(t *testing.T) {
	if got := Text("a<b>漢"); got != "a<lt>b>漢" {
		t.Errorf("got %q", got)
	}
}

func TestMouseModifier(t *testing.T) {
	if got := MouseModifier(ModCtrl | ModShift | ModAlt); got != "CSA" {
		t.Errorf("got %q", got)
	}
}

func TestIsPaste(t *testing.T) {
	cases := []struct {
		ch   rune
		m    Mod
		want bool
	}{
		{'v', ModCtrl | ModShift, true},
		{'V', ModCtrl | ModShift, true},
		{'v', ModCtrl, false}, // <C-v> stays Neovim's
		{'v', ModCtrl | ModShift | ModAlt, false},
		{'c', ModCtrl | ModShift, false},
	}
	for _, c := range cases {
		if got := IsPaste(c.ch, c.m); got != c.want {
			t.Errorf("IsPaste(%q,%d)=%v", c.ch, c.m, got)
		}
	}
}

func TestIMEWanted(t *testing.T) {
	for _, m := range []string{"insert", "replace", "cmdline_normal", "cmdline_insert", "terminal", "showmatch"} {
		if !IMEWanted(m, true) {
			t.Errorf("%s: IME should be on", m)
		}
	}
	for _, m := range []string{"normal", "visual", "operator", "visual_select", "more", ""} {
		if IMEWanted(m, true) {
			t.Errorf("%s: IME should be off", m)
		}
		if !IMEWanted(m, false) {
			t.Errorf("%s: IME should be on with g:ng_ime_insert_only = 0", m)
		}
	}
}

func TestDirectText(t *testing.T) {
	cases := []struct {
		ch   rune
		m    Mod
		want string
	}{
		{'j', 0, "j"}, {'J', ModShift, "J"}, {'<', ModShift, "<lt>"}, {' ', 0, " "},
		{'ü', 0, "ü"}, {'j', ModCtrl, ""}, {'j', ModAlt, ""}, {0x1b, 0, ""},
		{0x40000052, 0, ""}, // an SDL scancode-based key (Up)
	}
	for _, c := range cases {
		if got := DirectText(c.ch, c.m); got != c.want {
			t.Errorf("DirectText(%q,%d) = %q, want %q", c.ch, c.m, got, c.want)
		}
	}
}

func TestIsCopy(t *testing.T) {
	for _, c := range []struct {
		ch   rune
		m    Mod
		want bool
	}{
		{'c', ModCtrl | ModShift, true},
		{'C', ModCtrl | ModShift, true},
		{'c', ModCtrl, false}, // <C-c> stays Neovim's
		{'c', ModCtrl | ModShift | ModAlt, false},
		{'v', ModCtrl | ModShift, false},
	} {
		if got := IsCopy(c.ch, c.m); got != c.want {
			t.Errorf("IsCopy(%q,%d)=%v", c.ch, c.m, got)
		}
	}
}
