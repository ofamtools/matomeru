package settings

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/defaults"
)

// Sections: every setting belongs to exactly one section of
// catalog/sections.json, in that file's order. A section names the settings
// it holds by key prefix ("ui.") and by whole key ("maxFPS"); a key named
// whole belongs to its section, else the section with the longest prefix of
// the key does. A prefix or key named twice is an error, so a setting can
// never sit in two sections.

// Section is one section of the settings: its ID, its title and the
// prefixes and whole keys that place a setting in it.
type Section struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Prefixes []string `json:"prefixes"`
	Keys     []string `json:"keys"`
}

// sectionRules is the loaded sections with the owner of each prefix and key.
type sectionRules struct {
	list     []Section
	byKey    map[string]string
	byPrefix map[string]string
}

func loadSections() (sectionRules, error) {
	list, err := defaults.ReadJSON[[]Section](Files, "catalog/sections.json")
	if err != nil {
		return sectionRules{}, err
	}
	r := sectionRules{list: list, byKey: map[string]string{}, byPrefix: map[string]string{}}
	ids := map[string]bool{}
	for _, s := range list {
		if s.ID == "" || ids[s.ID] {
			return sectionRules{}, fmt.Errorf("sections: empty or duplicate section id %q", s.ID)
		}
		ids[s.ID] = true
		for _, p := range s.Prefixes {
			if owner, dup := r.byPrefix[p]; dup || p == "" {
				return sectionRules{}, fmt.Errorf("sections: prefix %q is in %q and %q", p, owner, s.ID)
			}
			r.byPrefix[p] = s.ID
		}
		for _, k := range s.Keys {
			if owner, dup := r.byKey[k]; dup || k == "" {
				return sectionRules{}, fmt.Errorf("sections: key %q is in %q and %q", k, owner, s.ID)
			}
			r.byKey[k] = s.ID
		}
	}
	return r, nil
}

// of returns the ID of the section key belongs to, and false when no
// section holds it.
func (r sectionRules) of(key string) (string, bool) {
	if id, ok := r.byKey[key]; ok {
		return id, true
	}
	best, id := -1, ""
	for p, owner := range r.byPrefix {
		if strings.HasPrefix(key, p) && len(p) > best {
			best, id = len(p), owner
		}
	}
	return id, best >= 0
}

// SectionOf returns the ID of the section setting key belongs to, and false
// when no section holds it.
func (c Catalog) SectionOf(key string) (string, bool) { return c.sections.of(key) }

// Sections returns the sections in order, copied for the caller.
func (c Catalog) Sections() []Section {
	out := make([]Section, len(c.sections.list))
	for i, s := range c.sections.list {
		s.Prefixes, s.Keys = slices.Clone(s.Prefixes), slices.Clone(s.Keys)
		out[i] = s
	}
	return out
}

// SectionFields returns, for each section in order, the settings of the
// form that belong to it, in form order.
func (c Catalog) SectionFields() map[string][]string {
	out := map[string][]string{}
	for _, name := range c.order {
		if id, ok := c.sections.of(name); ok {
			out[id] = append(out[id], name)
		}
	}
	return out
}

// Names returns every setting's key, sorted.
func (c Catalog) Names() []string {
	out := make([]string, 0, len(c.byName))
	for name := range c.byName {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
