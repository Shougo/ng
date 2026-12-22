package gui

import (
	"fmt"
	"time"
)

// tracef writes a timestamped line to the trace, if enabled.
func (a *App) tracef(at time.Time, format string, args ...any) {
	if a.trace == nil {
		return
	}
	ms := float64(at.Sub(a.traceStart).Microseconds()) / 1000
	fmt.Fprintf(a.trace, "%10.3f "+format+"\n", append([]any{ms}, args...)...)
}

// mark records a startup milestone in the trace.
func (a *App) mark(what string) { a.markAt(time.Now(), what) }

// markAt records a milestone that happened at t (on another goroutine).
func (a *App) markAt(t time.Time, what string) {
	if a.trace != nil {
		a.tracef(t, "startup %s", what)
	}
}

// msf is d in milliseconds, for traces.
func msf(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
