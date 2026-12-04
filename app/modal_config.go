package app

// configureModalStack hands the modal settings to the modal stack, which
// applies them to every modal open now and every modal pushed later,
// whatever built it (the app's pickers, the palette, the path picker, and
// the pickers the library opens itself: a form's enum picker, the ref
// picker). Called whenever the stack is made and whenever settings change
// (applyRendererSettings).
//
// ui.pickerWrap: every picker list's up/down motions wrap at the ends.
func (a *App) configureModalStack() {
	if a == nil || a.modals == nil {
		return
	}
	a.modals.SetScrollOff(a.modalScrollOff())
	a.modals.SetWrap(a.settingBoolOr(SetPickerWrap, true))
}
