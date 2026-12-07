package checklists

import (
	_ "embed"
	"html/template"
	"strings"
)

//go:embed checklist.html
var checklistHTML string

//go:embed checklist.css
var checklistCSS string

//go:embed checklist.js
var checklistJS string

var checklistTemplates = template.Must(template.New("checklist").Funcs(template.FuncMap{
	// These values come exclusively from the embedded assets.
	"stylesheet": func() template.CSS { return template.CSS(checklistCSS) },
	"script":     func() template.JS { return template.JS(checklistJS) },
	"blankItem":  func() ChecklistItem { return ChecklistItem{} },
}).Parse(checklistHTML))

// ToHTML renders one escaped item for use in a checklist's item list.
func (i ChecklistItem) ToHTML() string { return renderHTML("item", i) }

// ToHTML renders an ordered list of escaped items.
func (items ChecklistItems) ToHTML() string { return renderHTML("items", items) }

// ToHTML renders a standalone checklist preview with embedded controls.
func (c Checklist) ToHTML() string { return renderHTML("document", c) }

func renderHTML(name string, value any) string {
	var output strings.Builder
	if err := checklistTemplates.ExecuteTemplate(&output, name, value); err != nil {
		panic(err) // An embedded template calling an invalid method is a programming error.
	}
	return output.String()
}
