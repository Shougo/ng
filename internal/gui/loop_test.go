package gui

import (
	"testing"
	"time"
)

func TestTimers(t *testing.T) {
	now := time.Now()
	past, soon, later := now.Add(-time.Second), now.Add(time.Hour), now.Add(2*time.Hour)
	var unset time.Time
	for _, c := range []struct {
		timers []time.Time
		want   time.Time
	}{
		{nil, unset},
		{[]time.Time{unset, unset, unset}, unset},
		{[]time.Time{unset, later, unset}, later},
		{[]time.Time{later, unset, soon}, soon},
		{[]time.Time{soon, later, past}, past},
	} {
		if got := earliest(c.timers...); !got.Equal(c.want) {
			t.Errorf("earliest(%v) = %v, want %v", c.timers, got, c.want)
		}
	}
	if due(unset) || !due(past) || due(soon) {
		t.Errorf("due: unset %v, past %v, soon %v; want false, true, false", due(unset), due(past), due(soon))
	}

	a := &App{}
	if got := a.nextRefresh(); !got.IsZero() {
		t.Errorf("nextRefresh with none set = %v", got)
	}
	a.refreshAt = []time.Time{soon, later}
	if got := a.nextRefresh(); !got.Equal(soon) {
		t.Errorf("nextRefresh = %v, want %v", got, soon)
	}
}
