package values

import (
	"fmt"
	"slices"
)

func (r Region) HasInnerTabs() bool { return r.hasInnerTabs }
func (r Region) InnerTabs() TabBar  { return r.innerTabs }
func (r Region) ScopeRef() Ref      { return r.innerScope }

// WorkspaceScope returns the first tab host's current record scope.
func (p Page) WorkspaceScope() Ref {
	for _, region := range p.Regions() {
		if scope := region.ScopeRef(); !scope.IsZero() {
			return scope
		}
	}
	return Ref{}
}

// seedInnerTabs opens the first scope record on each linked navigation source,
// retaining the page's configured initial focus.
func (p Page) seedInnerTabs() (Page, error) {
	for _, source := range p.Regions() {
		host, ok := p.RegionByID(source.tabTarget)
		if !ok || !host.HasInnerTabs() || host.scopeKind == "" || host.InnerTabs().Len() != 0 {
			continue
		}
		for _, record := range source.Nav().Items().Items() {
			if record.Kind() == host.scopeKind {
				next, err := p.openInnerTab(host, record)
				if err != nil {
					return p, err
				}
				p = next
				break
			}
		}
	}
	return p, nil
}

func (p Page) openInnerTab(host Region, record Record) (Page, error) {
	if p.Loader() == nil {
		return p, fmt.Errorf("region %s: no page loader", host.ID())
	}
	route := record.DefaultRoute()
	tabs := host.InnerTabs()
	if active, ok := tabs.activate(route.Key()); ok {
		tabs = active
	} else {
		child, err := p.Loader().Open(route)
		if err != nil {
			return p, err
		}
		child.tabSubject = record.Ref()
		tabs = tabs.open(child)
	}
	return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.activateInnerTab(tabs) }), nil
}

func (r Region) activateInnerTab(tabs TabBar) Region {
	r.innerTabs = tabs
	if page, ok := tabs.ActivePage(); ok && page.tabSubject.Kind == r.scopeKind {
		r.innerScope = page.tabSubject
	}
	return r
}

func (p Page) syncInnerCollections() (Page, error) {
	for _, host := range p.Regions() {
		tabs := host.InnerTabs()
		child, ok := tabs.ActivePage()
		if !ok {
			continue
		}
		next, err := child.Refresh()
		if err != nil {
			return p, err
		}
		p = p.withChildPage(host, next)
	}
	return p, nil
}

func (r Region) innerTabCapabilities() []Capability {
	var caps []Capability
	if r.tabTarget != "" {
		if _, ok := r.Selected(); ok {
			caps = append(caps, Capability{
				Name: "region.openTab", Hint: "open inner tab", Owner: r.Ref(),
				Apply: r.openTab,
			})
		}
	}
	if r.InnerTabs().Len() > 1 {
		caps = append(caps,
			r.innerTabAction("region.nextInnerTab", "next inner tab", func(tabs TabBar) TabBar { return tabs.moved(1) }),
			r.innerTabAction("region.prevInnerTab", "previous inner tab", func(tabs TabBar) TabBar { return tabs.moved(-1) }),
		)
		if r.canCloseInnerTab() {
			caps = append(caps, r.innerTabAction("region.closeInnerTab", "close inner tab", TabBar.closeActive))
		}
	}
	return caps
}

func (r Region) canCloseInnerTab() bool {
	tabs := r.InnerTabs()
	page, ok := tabs.ActivePage()
	return ok && (tabs.Active() != 0 || r.scopeKind == "" || page.tabSubject.Kind != r.scopeKind)
}

func (r Region) openTab(rs RunState, _ Args) RunState {
	record, ok := r.Selected()
	if !ok {
		return rs
	}
	var failed error
	screen := rs.Screen().updateContainingPage(r.ID(), func(page Page) Page {
		host, ok := page.RegionByID(r.tabTarget)
		if !ok || !host.HasInnerTabs() {
			failed = fmt.Errorf("region %s: %s is not a tab host", r.ID(), r.tabTarget)
			return page
		}
		next, err := page.openInnerTab(host, record)
		failed = err
		return next.Focus(host.ID())
	})
	if failed != nil {
		return rs.Fail(failed)
	}
	return rs.WithScreen(screen)
}

func (r Region) innerTabAction(verb, hint string, apply func(TabBar) TabBar) Capability {
	return Capability{
		Name: verb, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(host Region) Region {
				return host.activateInnerTab(apply(host.InnerTabs()))
			}))
		},
	}
}

// Len reports the number of open pages.
func (t TabBar) Len() int { return len(t.pages) }

// ActivePage returns the active tab's page, if there is one.
func (t TabBar) ActivePage() (Page, bool) {
	if t.Active() < 0 || t.Active() >= len(t.pages) {
		return Page{}, false
	}
	return t.pages[t.Active()], true
}

func (t TabBar) activate(key string) (TabBar, bool) {
	for i, page := range t.pages {
		if key != "" && page.Route().Key() == key {
			t.active = i
			return t, true
		}
	}
	return t, false
}

func (t TabBar) moved(delta int) TabBar {
	next, _, _ := t.step(delta)
	return next
}

func (t TabBar) closeActive() TabBar {
	if len(t.pages) <= 1 {
		return t
	}
	pages := slices.Delete(t.Pages(), t.active, t.active+1)
	return NewTabBar(pages, min(t.active, len(pages)-1))
}

// FocusedLeaf returns the page and region that own the current input focus.
func (p Page) FocusedLeaf() (Page, Region) {
	region, _ := p.FocusedRegion()
	if child, ok := region.InnerTabs().ActivePage(); ok {
		return child.FocusedLeaf()
	}
	return p, region
}

func (p Page) updateContainingPage(id string, fn func(Page) Page) (Page, bool) {
	if _, ok := p.RegionByID(id); ok {
		return fn(p), true
	}
	focused, _ := p.FocusedRegion()
	if next, found := p.updateChildContaining(focused, id, fn); found {
		return next, true
	}
	for _, host := range p.Regions() {
		if host.ID() == focused.ID() {
			continue
		}
		if next, found := p.updateChildContaining(host, id, fn); found {
			return next, true
		}
	}
	return p, false
}

func (p Page) updateChildContaining(host Region, id string, fn func(Page) Page) (Page, bool) {
	tabs := host.InnerTabs()
	if child, ok := tabs.ActivePage(); ok {
		if next, found := child.updateContainingPage(id, fn); found {
			return p.withChildPage(host, next), true
		}
	}
	return p, false
}

func (p Page) withChildPage(host Region, child Page) Page {
	return p.UpdateRegion(host.ID(), func(cur Region) Region {
		return cur.activateInnerTab(cur.InnerTabs().withActivePage(child))
	})
}
