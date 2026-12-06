package subsystems

import (
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
)

// UIFacade is the ui subsystem's high-level facade: Open, Mount, Project.
type UIFacade struct {
	loader    *ui.Loader
	projector *ui.Projector
}

// NewUI wires the view and decorator registries, page loader and projector.
func NewUI(reader values.GraphReader, settings values.SettingsReader) *UIFacade {
	views := ui.NewViewRegistry(ui.NewDecoratorRegistry())
	return &UIFacade{loader: ui.NewLoader(reader, settings, views), projector: ui.NewProjector(views, settings)}
}

// Open loads route into a Page aggregate.
func (u *UIFacade) Open(route values.Route) (values.Page, error) { return u.loader.Open(route) }

// Mount puts base on a live Screen at Z=0.
func (u *UIFacade) Mount(base values.Page) values.Screen { return u.loader.Mount(base) }

// Project compiles screen into a ViewTree for rendering.
func (u *UIFacade) Project(screen values.Screen) viewtree.ViewTree {
	return u.projector.Project(screen)
}
