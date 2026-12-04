package app

import (
	"encoding/json"

	"ofam.dev/ochazuke/widgets/modal"
)

// configureModalStack hands the modal settings to the modal stack, which
// applies them to every modal open now or pushed later (start: every modal
// pushed later), whatever built it: the app's pickers, the palette, the path
// picker, and the pickers the library opens itself (a form's enum picker,
// the ref picker). Called whenever the stack is made and whenever settings
// change (applyRendererSettings).
//
//   - ui.modalScrolloff: the scroll margin of every modal list.
//   - ui.pickerWrap: every picker list's up/down motions wrap at the ends.
//   - ui.pickerDefaultMode and ui.pickerStart: where a picker's keyboard
//     focus starts (its list or its filter line); a ui.pickerStart row
//     matching the picker's modal ID wins over ui.pickerDefaultMode.
//   - ui.modalFixedSize and ui.modalSizes: every modal's size is a share of
//     the terminal from the size table (ochazuke's per-kind rows, then the
//     ui.modalSizes rows, which win), never of its contents.
func (a *App) configureModalStack() {
	if a == nil || a.modals == nil {
		return
	}
	a.modals.SetScrollOff(a.modalScrollOff())
	a.modals.SetWrap(a.settingBoolOr(SetPickerWrap, true))
	global := modal.PickerStartOwn
	if a.cfg != nil && a.cfg.Settings != nil {
		global = a.cfg.Settings.String(SetPickerDefaultMode, PickerDefaultModeNormal)
	}
	a.modals.SetPickerStart(global, settingRows[modal.PickerStartRule](a, SetPickerStart))
	a.modals.SetSizes(settingRows[modal.SizeRule](a, SetModalSizes), a.settingBoolOr(SetModalFixedSize, true))
}

// settingRows decodes the list setting name into rows of T (a list of JSON
// objects in settings.json); a missing or malformed list gives none.
func settingRows[T any](a *App, name string) []T {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return nil
	}
	raw, ok := a.cfg.Settings.Raw(name)
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var rows []T
	if json.Unmarshal(b, &rows) != nil {
		return nil
	}
	return rows
}
