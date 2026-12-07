package navigation

import (
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// JumpHistory stores a route trail and the current position in it. Route
// map entries are copied as values when a route enters or leaves the trail.
type JumpHistory struct {
	routes   []values.Route
	position int
}

// Visit appends a route and drops any forward history from this position.
func (h JumpHistory) Visit(r values.Route) JumpHistory {
	if r.View == "" {
		return h
	}
	end := min(h.position+1, len(h.routes))
	h.routes = append(slices.Clone(h.routes[:end]), copyRoute(r))
	h.position = end
	return h
}

// Back moves to the previous route if one exists.
func (h JumpHistory) Back() (JumpHistory, values.Route, bool) { return h.jump(-1) }

// Forward moves to the next route if one exists.
func (h JumpHistory) Forward() (JumpHistory, values.Route, bool) { return h.jump(1) }

// CanBack reports whether a previous route exists.
func (h JumpHistory) CanBack() bool { return h.position > 0 }

// CanForward reports whether a next route exists.
func (h JumpHistory) CanForward() bool { return h.position+1 < len(h.routes) }

// Current returns the route at the current position.
func (h JumpHistory) Current() (values.Route, bool) { return h.routeAt(h.position) }

// Trail returns the routes in visit order, including any forward history.
func (h JumpHistory) Trail() []values.Route {
	trail := slices.Clone(h.routes)
	for i, r := range trail {
		trail[i] = copyRoute(r)
	}
	return trail
}

func (h JumpHistory) jump(delta int) (JumpHistory, values.Route, bool) {
	r, ok := h.routeAt(h.position + delta)
	if ok {
		h.position += delta
	}
	return h, r, ok
}

func (h JumpHistory) routeAt(index int) (values.Route, bool) {
	if index < 0 || index >= len(h.routes) {
		return values.Route{}, false
	}
	return copyRoute(h.routes[index]), true
}

func copyRoute(r values.Route) values.Route {
	r.Params = maps.Clone(r.Params)
	if r.Ref != nil {
		ref := *r.Ref
		r.Ref = &ref
	}
	if r.SetSpec != nil {
		spec := *r.SetSpec
		spec.Where = maps.Clone(spec.Where)
		spec.Hops = slices.Clone(spec.Hops)
		if spec.Page != nil {
			page := *spec.Page
			spec.Page = &page
		}
		r.SetSpec = &spec
	}
	return r
}
