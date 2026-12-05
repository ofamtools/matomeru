// Package routes is the navigation currency: a route says where a record of
// a noun kind can be shown (the page to open, the record to select, the
// guard that must hold and the routes to try when it fails). Routes are data:
// the embedded defaults/routes/*.json with the user's routes.json laid over
// them, through one loader. Nothing here branches on a noun kind.
package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	defaults "ofam.dev/matomeru/defaults/routes"
)

// AnyKind is the subjectKind of a route that applies to every noun.
const AnyKind = "*"

// AppKind is the subjectKind of a route that needs no record: a page of the
// app itself (defaults/routes/app.json), opened by path (route.open
// route=app.settings) and listed in the page picker.
const AppKind = "app"

// MenuKind is the subjectKind of a route that needs no record and is listed
// in a route menu (route.open pick=menu, its group) rather than in the page
// picker; route.open route=<name> opens it as it opens an app route.
const MenuKind = "menu"

// FileName is the user's routes file in the config directory.
const FileName = "routes.json"

// Sources a route can come from: the D3 provenance of the route noun's
// source field.
const (
	SourceBuiltin = data.ProvenanceBuiltin
	SourceUser    = data.ProvenanceUserConfig
)

// Route is one route record: the fields of data/nouns/route.json.
type Route struct {
	Path         string            `json:"path"`
	SubjectKind  string            `json:"subjectKind"`
	Name         string            `json:"name"`
	Label        string            `json:"label,omitempty"`
	PageTemplate string            `json:"pageTemplate"`
	PageParams   map[string]string `json:"pageParams,omitempty"`
	Component    string            `json:"component,omitempty"`
	FocusRef     string            `json:"focusRef,omitempty"`
	Mode         string            `json:"mode,omitempty"`
	When         string            `json:"when,omitempty"`
	Fallback     []string          `json:"fallback,omitempty"`
	Priority     int               `json:"priority,omitempty"`
	IsDefault    bool              `json:"isDefault,omitempty"`
	ActDefault   bool              `json:"actDefault,omitempty"`
	Page         string            `json:"page,omitempty"`
	Params       []any             `json:"params,omitempty"`
	Description  string            `json:"description,omitempty"`
	Notes        string            `json:"notes,omitempty"`
	// Group names a menu the route is listed in (route.open pick=menu
	// group=<name>): the kinds menu lists the menu routes of group "access".
	Group string `json:"group,omitempty"`
	// Each is "<kind>.<field>": the route is a template that stands for one
	// route per value of that field (its enum, its enumFrom source's values
	// and every value a record holds), {{value}} replaced (ExpandEach).
	Each string `json:"each,omitempty"`
	// Count is "<kind>.<field>=<value>": the menu shows how many active
	// records hold that value, from the value tallies (never a scan).
	Count string `json:"count,omitempty"`
	// MenuKey is the route's key in its menu (one letter); empty: the menu picks
	// a free letter of its label.
	MenuKey   string `json:"key,omitempty"`
	Source    string `json:"source,omitempty"`
	DefinedIn string `json:"definedIn,omitempty"`
}

// Key is the route's identity for overlays: its subject kind and name.
func (r Route) Key() string { return r.SubjectKind + "." + r.Name }

// Title is the label shown for the route: its label, else its path.
func (r Route) Title() string {
	if r.Label != "" {
		return r.Label
	}
	return r.Path
}

// Matches reports whether name names this route, by name or by path.
func (r Route) Matches(name string) bool { return name != "" && (r.Name == name || r.Path == name) }

// Fields is the route as a route record's fields, every field present.
func (r Route) Fields() map[string]any {
	b, _ := json.Marshal(r)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return out
}

// Set is every loaded route, in load order.
type Set struct {
	all []Route
}

// NewSet builds a set from routes laid over each other in order: a later
// route with the same subject kind and name replaces an earlier one.
func NewSet(layers ...[]Route) Set {
	var all []Route
	for _, layer := range layers {
		for _, r := range layer {
			if i := slices.IndexFunc(all, func(x Route) bool { return x.Key() == r.Key() }); i >= 0 {
				all[i] = r
				continue
			}
			all = append(all, r)
		}
	}
	return Set{all: all}
}

// All lists every route, in load order.
func (s Set) All() []Route { return slices.Clone(s.all) }

// For lists the routes for kind: its own and the AnyKind ones, by priority.
// A kind's own route shadows an AnyKind route of the same name.
func (s Set) For(kind string) []Route {
	var out []Route
	for _, r := range s.all {
		if r.SubjectKind == kind {
			out = append(out, r)
		}
	}
	for _, r := range s.all {
		if r.SubjectKind == AnyKind && !slices.ContainsFunc(out, func(x Route) bool { return x.Name == r.Name }) {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b Route) int { return a.Priority - b.Priority })
	return out
}

// Of lists the routes declared for exactly kind (no AnyKind ones), by
// priority.
func (s Set) Of(kind string) []Route {
	var out []Route
	for _, r := range s.all {
		if r.SubjectKind == kind {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b Route) int { return a.Priority - b.Priority })
	return out
}

// Find is the route of kind named by name or path.
func (s Set) Find(kind, name string) (Route, bool) {
	i := slices.IndexFunc(s.all, func(r Route) bool { return r.SubjectKind == kind && r.Matches(name) })
	if i < 0 {
		return Route{}, false
	}
	return s.all[i], true
}

// Load reads the embedded routes and the user's routes.json in configDir
// (when there is one) and lays them over each other, with each mounted
// extension's routes between them (the order pages resolve in: embedded,
// extensions, user). A broken user file is reported and left out; the
// embedded routes still load.
func Load(configDir string, extensions ...[]Route) (Set, error) {
	builtin, err := Embedded()
	if err != nil {
		return Set{}, err
	}
	user, err := LoadUser(configDir)
	layers := append([][]Route{builtin}, extensions...)
	return NewSet(append(layers, user)...), err
}

// Embedded reads defaults/routes/*.json in file name order.
func Embedded() ([]Route, error) {
	return readFS(defaults.Files, "defaults/routes")
}

func readFS(files fs.FS, dir string) ([]Route, error) {
	names, err := fs.Glob(files, "*.json")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []Route
	for _, name := range names {
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		rows, err := Parse(b, SourceBuiltin, dir+"/"+name)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// LoadUser reads <configDir>/routes.json. A missing file is no routes.
func LoadUser(configDir string) ([]Route, error) {
	if configDir == "" {
		return nil, nil
	}
	path := filepath.Join(configDir, FileName)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b, SourceUser, path)
}

// Stamp checks and stamps routes that arrived already decoded (an
// extension catalog's "routes"), exactly as Parse does for a file.
func Stamp(rows []Route, source, definedIn string) ([]Route, error) {
	out := slices.Clone(rows)
	for i := range out {
		if err := normalize(&out[i], source, definedIn); err != nil {
			return nil, fmt.Errorf("%s: route %d: %w", definedIn, i, err)
		}
	}
	return out, nil
}

// Parse decodes a list of routes and stamps where they come from. A row's
// own source wins (an extension or MCP client may name itself); a row with
// no path gets "<subjectKind>.<name>".
func Parse(b []byte, source, definedIn string) ([]Route, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var rows []Route
	if err := dec.Decode(&rows); err != nil {
		return nil, fmt.Errorf("%s: %w", definedIn, err)
	}
	for i := range rows {
		if err := normalize(&rows[i], source, definedIn); err != nil {
			return nil, fmt.Errorf("%s: route %d: %w", definedIn, i, err)
		}
	}
	return rows, nil
}

func normalize(r *Route, source, definedIn string) error {
	r.SubjectKind = strings.TrimSpace(r.SubjectKind)
	r.Name = strings.TrimSpace(r.Name)
	if r.SubjectKind == "" || r.Name == "" {
		return errors.New("subjectKind and name are required")
	}
	if r.Path == "" {
		r.Path = r.Key()
	}
	if r.Source == "" {
		r.Source = source
	}
	r.DefinedIn = definedIn
	return nil
}
