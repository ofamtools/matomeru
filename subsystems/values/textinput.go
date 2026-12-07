package values

// TextInput is a leaf Capable value object owning its own local "insert" mode.
type TextInput struct {
	id              string
	label           string
	value           string
	mode            string // "insert" | "normal"
	onSubmit        func(RunState, string) RunState
	onCancel        func(RunState) RunState
	collectionQuery bool
}

// NewTextInput constructs a TextInput with its submit and cancel continuations.
func NewTextInput(id, label, value, mode string, onSubmit func(RunState, string) RunState, onCancel func(RunState) RunState) TextInput {
	return TextInput{id: id, label: label, value: value, mode: mode, onSubmit: onSubmit, onCancel: onCancel}
}

func (t TextInput) ID() string        { return t.id }
func (t TextInput) Label() string     { return t.label }
func (t TextInput) Value() string     { return t.value }
func (t TextInput) Title() string     { return t.label }
func (t TextInput) Mode() string      { return t.mode }
func (t TextInput) NounKind() string  { return "text" }
func (t TextInput) LocalMode() string { return t.mode }
func (t TextInput) Ref() Ref          { return Ref{Kind: "text", ID: t.id} }

// IsCollectionQuery reports whether this input edits a live filter or search.
func (t TextInput) IsCollectionQuery() bool { return t.collectionQuery }

func (t TextInput) forCollectionQuery() TextInput {
	t.collectionQuery = true
	return t
}

// Insert returns a copy with text appended to the value.
func (t TextInput) Insert(text string) TextInput { t.value += text; return t }

// Clear empties the input without submitting it.
func (t TextInput) Clear() TextInput { t.value = ""; return t }

// Backspace returns a copy with the last rune removed.
func (t TextInput) Backspace() TextInput {
	runes := []rune(t.value)
	if len(runes) > 0 {
		t.value = string(runes[:len(runes)-1])
	}
	return t
}

// Submit runs the submit continuation with the current value.
func (t TextInput) Submit(rs RunState) RunState {
	if t.onSubmit == nil {
		return rs
	}
	return t.onSubmit(rs, t.value)
}

// Cancel runs the cancel continuation.
func (t TextInput) Cancel(rs RunState) RunState {
	if t.onCancel == nil {
		return rs
	}
	return t.onCancel(rs)
}

// Capabilities returns live text editing methods (active only when in insert mode).
func (t TextInput) Capabilities() []Capability {
	if t.mode != "insert" {
		return nil
	}
	caps := []Capability{
		{
			Name:  "text.insert",
			Hint:  "type",
			Owner: t.Ref(),
			Apply: func(rs RunState, a Args) RunState {
				txt := a.String("text", "")
				return rs.WithScreen(rs.Screen().UpdateFocusedText(func(cur TextInput) TextInput {
					return cur.Insert(txt)
				})).WithValue("text", t.value+txt)
			},
		},
		{
			Name:  "text.backspace",
			Hint:  "backspace",
			Owner: t.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				if t.IsCollectionQuery() && t.Value() == "" {
					return t.Cancel(rs)
				}
				return rs.WithScreen(rs.Screen().UpdateFocusedText(TextInput.Backspace))
			},
		},
		{
			Name: "text.clear", Hint: "clear", Owner: t.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen().UpdateFocusedText(TextInput.Clear))
			},
		},
		{Name: "text.submit", Hint: "accept", Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState { return t.Submit(rs) }},
		{Name: "text.cancel", Hint: "cancel", Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState { return t.Cancel(rs) }},
	}
	if t.IsCollectionQuery() {
		caps = append(caps,
			t.queryCapability("text.cycleFilterMode", "cycle match mode", Region.cycleFilterMode),
			t.queryCapability("text.toggleSearchMode", "toggle filter and search", Region.toggleSearchMode),
		)
	}
	return caps
}

func (t TextInput) queryCapability(name, hint string, update func(Region) Region) Capability {
	return Capability{Name: name, Hint: hint, Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(update))
	}}
}
