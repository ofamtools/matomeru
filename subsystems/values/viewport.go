package values

// ScrollViewport moves the viewport while keeping the same item selected
// until the item leaves the visible range.
func (w Window) ScrollViewport(delta int) MotionResult {
	return AxisFromWindow(w).ScrollViewport(delta)
}

// AnchorViewport places the selected item at top, center, or bottom.
func (w Window) AnchorViewport(anchor string) MotionResult {
	return AxisFromWindow(w).AnchorViewport(anchor)
}

// JumpViewport selects the top, middle, or bottom visible item.
func (w Window) JumpViewport(anchor string) MotionResult {
	return AxisFromWindow(w).JumpViewport(anchor)
}

// ScrollViewport moves only the viewport unless the selected row is pushed out.
func (a Axis) ScrollViewport(delta int) MotionResult {
	before := a.Window()
	if a.IsEmpty() {
		return a.reset().viewportResult(before)
	}
	height := a.viewportHeight()
	a.window.Offset = min(max(0, a.Offset()+delta), max(0, a.Total()-height))
	a.window.Cursor = min(max(a.Cursor(), a.Offset()), min(a.Total()-1, a.Offset()+height-1))
	return a.viewportResult(before)
}

// AnchorViewport keeps the selected item and adjusts the viewport around it.
func (a Axis) AnchorViewport(anchor string) MotionResult {
	before := a.Window()
	if a.IsEmpty() {
		return a.reset().viewportResult(before)
	}
	height := a.viewportHeight()
	a.window.Cursor = min(max(0, a.Cursor()), a.Total()-1)
	offset := a.Cursor()
	switch anchor {
	case "center", "middle":
		offset -= height / 2
	case "bottom":
		offset -= height - 1
	}
	a.window.Offset = min(max(0, offset), max(0, a.Total()-height))
	return a.viewportResult(before)
}

// JumpViewport selects a visible row while retaining the viewport position.
func (a Axis) JumpViewport(anchor string) MotionResult {
	before := a.Window()
	if a.IsEmpty() {
		return a.reset().viewportResult(before)
	}
	height := a.viewportHeight()
	a.window.Offset = min(max(0, a.Offset()), max(0, a.Total()-height))
	start, end := a.VisibleRange()
	pad := min(max(0, a.window.ScrollOff), max(0, (end-start-1)/2))
	switch anchor {
	case "center", "middle":
		a.window.Cursor = start + (end-start-1)/2
	case "bottom":
		a.window.Cursor = end - 1 - pad
	default:
		a.window.Cursor = start + pad
	}
	return a.viewportResult(before)
}

func (a Axis) viewportHeight() int {
	if a.Height() <= 0 {
		return max(1, a.Total())
	}
	return a.Height()
}

func (a Axis) viewportResult(before Window) MotionResult {
	result := a.result(before.Cursor, "")
	result.Moved = result.Moved || before.Offset != a.Offset()
	return result
}
