package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/widgets/form"
)

// SetWorkDefaultCaptureReadiness names the readiness a newly captured task
// starts with.
const SetWorkDefaultCaptureReadiness = "work.defaultCaptureReadiness"

// WorkCaptureReadiness lists the readiness values a capture may default to,
// default first.
var WorkCaptureReadiness = []string{data.ReadinessRaw, data.ReadinessRefined}

// workDefaultCaptureReadiness is the configured capture readiness, or raw when
// the stored value is not one of WorkCaptureReadiness.
func (a *App) workDefaultCaptureReadiness() string {
	r := strings.TrimSpace(a.workText(SetWorkDefaultCaptureReadiness, data.ReadinessRaw))
	if slices.Contains(WorkCaptureReadiness, r) {
		return r
	}
	return data.ReadinessRaw
}

// stampCaptureReadiness gives a task the owner just captured its starting
// readiness. A readiness the caller already chose is kept, and a kind with no
// readiness field is left alone. Existing tasks are never touched: one with no
// stored readiness still reads as refined.
func (a *App) stampCaptureReadiness(kind string, fields map[string]any) {
	if _, ok := a.schema(kind).Field(data.FieldReadiness); !ok || fields == nil {
		return
	}
	if strings.TrimSpace(data.Text(fields[data.FieldReadiness])) == "" {
		fields[data.FieldReadiness] = a.workDefaultCaptureReadiness()
	}
}

// prefillCaptureReadiness puts the capture readiness into a new-record form,
// so an untouched submit stores it and the owner can still change it first. A
// record with no parent is a project root, which is never captured work.
func (a *App) prefillCaptureReadiness(kind string, getField func(string) any, setField func(string, any)) {
	if _, ok := a.schema(kind).Field(data.FieldReadiness); !ok {
		return
	}
	if getField("parent") != nil && getField(data.FieldReadiness) == nil {
		setField(data.FieldReadiness, a.workDefaultCaptureReadiness())
	}
}

// setOutlineCaptureReadiness stamps a line typed into an outline (o, O, Clean
// Slate): always the capture default, whatever its length or page. A Clean
// Slate dump or a long line stays raw even when the default is refined.
func (a *App) setOutlineCaptureReadiness(fields map[string]any, kind, treeID, title string) {
	if _, ok := a.schema(kind).Field(data.FieldReadiness); !ok {
		return
	}
	if data.CaptureRawTask(title, a.isCleanSlateActive(kind, treeID)) {
		fields[data.FieldReadiness] = data.ReadinessRaw
	}
	a.stampCaptureReadiness(kind, fields)
}

// prefillFormCaptureReadiness is prefillCaptureReadiness over a form model.
func (a *App) prefillFormCaptureReadiness(kind string, fm *form.Model) {
	get := func(name string) any {
		if v := fm.Values[name]; v != nil && strings.TrimSpace(data.Text(v)) != "" {
			return v
		}
		return nil
	}
	a.prefillCaptureReadiness(kind, get, func(name string, v any) { fm.SetValue(name, v) })
}
