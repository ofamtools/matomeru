package ui

import (
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
)

// UI is the ui subsystem's entry point: Open, Mount, Project.
type UI struct {
	loader    *Loader
	projector *Projector
}

// New wires the view and decorator registries, page loader and projector.
func New(reader values.GraphReader, settings values.SettingsReader) *UI {
	views := NewViewRegistry(NewDecoratorRegistry())
	return &UI{loader: NewLoader(reader, settings, views), projector: NewProjector(views, settings)}
}

// NewConfigured is New opening the pages pages answers.
func NewConfigured(reader values.GraphReader, settings values.SettingsReader, pages values.PageSource) *UI {
	views := NewViewRegistry(NewDecoratorRegistry())
	return &UI{loader: NewConfigLoader(reader, settings, views, pages), projector: NewProjector(views, settings)}
}

// Open loads route into a Page aggregate.
func (u *UI) Open(route values.Route) (values.Page, error) { return u.loader.Open(route) }

// Mount puts base on a live Screen at Z=0.
func (u *UI) Mount(base values.Page) values.Screen { return u.loader.Mount(base) }

// Project compiles screen into a ViewTree for rendering.
func (u *UI) Project(screen values.Screen) viewtree.ViewTree {
	return u.projector.Project(screen)
}
