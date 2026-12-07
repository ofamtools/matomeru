package navigation

import "ofam.dev/matomeru/subsystems/values"

type engine struct{}

func (e engine) moveTo(win values.Window, target int, wrap bool) (Axis, values.Dir) {
	win.Cursor = target
	result := (values.Motion{Wrap: wrap}).Apply(win)
	return newAxis(result.Window, e), result.HitEdge
}
