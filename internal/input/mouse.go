package input

// WheelSteps returns the nvim_input_mouse wheel action and how many times
// to send it for ticks whole wheel steps along one axis: up (or right
// when horizontal) for positive ticks.
func WheelSteps(ticks int, horizontal bool) (action string, n int) {
	switch {
	case ticks > 0 && horizontal:
		return "right", ticks
	case ticks > 0:
		return "up", ticks
	case ticks < 0 && horizontal:
		return "left", -ticks
	case ticks < 0:
		return "down", -ticks
	}
	return "", 0
}
