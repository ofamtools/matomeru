package navigation

import "ofam.dev/matomeru/subsystems/values"

type engine struct{}

func (engine) axis(win values.Window) Axis { return values.AxisFromWindow(win) }
