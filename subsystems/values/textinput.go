package values

import "slices"

// TextInput owns an immutable rune-indexed buffer and its local editing mode.
type TextInput struct {
	id              string
	label           string
	value           string
	cursor          int
	mode            string
	keyScope        Ref
	killRing        string
	undo            []textSnapshot
	history         []string
	historyIdx      int
	historyDraft    textSnapshot
	lastFind        *FindChar
	onSubmit        func(RunState, string) RunState
	onCancel        func(RunState) RunState
	collectionQuery bool
}

type textSnapshot struct {
	value  string
	cursor int
}

func NewTextInput(id, label, value, mode string, onSubmit func(RunState, string) RunState, onCancel func(RunState) RunState) TextInput {
	return TextInput{id: id, label: label, value: value, cursor: len([]rune(value)), mode: mode, onSubmit: onSubmit, onCancel: onCancel}
}

func (t TextInput) ID() string              { return t.id }
func (t TextInput) Label() string           { return t.label }
func (t TextInput) Value() string           { return t.value }
func (t TextInput) Title() string           { return t.label }
func (t TextInput) Mode() string            { return t.mode }
func (t TextInput) Cursor() int             { return t.cursor }
func (t TextInput) KillRing() string        { return t.killRing }
func (t TextInput) NounKind() string        { return "text" }
func (t TextInput) LocalMode() string       { return t.mode }
func (t TextInput) ExclusiveKeys() bool     { return t.mode == "insert" }
func (t TextInput) KeyScope() Ref           { return t.keyScope }
func (t TextInput) Ref() Ref                { return Ref{Kind: "text", ID: t.id} }
func (t TextInput) IsCollectionQuery() bool { return t.collectionQuery }

func (t TextInput) withKeyScope(scope Ref) TextInput {
	t.keyScope = scope
	return t
}

func (t TextInput) forCollectionQuery() TextInput {
	t.collectionQuery = true
	return t
}

func (t TextInput) snapshot() textSnapshot { return textSnapshot{value: t.value, cursor: t.cursor} }

func (t TextInput) move(cursor int) TextInput {
	limit := len([]rune(t.value))
	if t.mode == "normal" {
		limit = max(0, limit-1)
	}
	t.cursor = min(max(0, cursor), limit)
	return t
}

func (t TextInput) replace(start, end int, text string) TextInput {
	runes := []rune(t.value)
	start, end = min(max(0, start), len(runes)), min(max(0, end), len(runes))
	if start > end {
		start, end = end, start
	}
	next := string(runes[:start]) + text + string(runes[end:])
	if next == t.value {
		return t
	}
	t.undo = append(slices.Clone(t.undo), t.snapshot())
	t.value = next
	return t.move(start + len([]rune(text)))
}

// Insert inserts text at the rune cursor, retaining the prior value for undo.
func (t TextInput) Insert(text string) TextInput { return t.replace(t.cursor, t.cursor, text) }
func (t TextInput) Clear() TextInput             { return t.replace(0, len([]rune(t.value)), "") }
func (t TextInput) Backspace() TextInput         { return t.replace(t.cursor-1, t.cursor, "") }
func (t TextInput) DeleteForward() TextInput     { return t.replace(t.cursor, t.cursor+1, "") }
func (t TextInput) LineStart() TextInput         { return t.move(0) }
func (t TextInput) LineEnd() TextInput           { return t.move(len([]rune(t.value))) }
func (t TextInput) CharBack() TextInput          { return t.move(t.cursor - 1) }
func (t TextInput) CharForward() TextInput       { return t.move(t.cursor + 1) }

func (t TextInput) kill(start, end int) TextInput {
	runes := []rune(t.value)
	start, end = min(max(0, start), len(runes)), min(max(0, end), len(runes))
	if start == end {
		return t
	}
	t.killRing = string(runes[start:end])
	return t.replace(start, end, "")
}
func (t TextInput) KillToStart() TextInput { return t.kill(0, t.cursor) }
func (t TextInput) KillToEnd() TextInput   { return t.kill(t.cursor, len([]rune(t.value))) }
func (t TextInput) Yank() TextInput        { return t.Insert(t.killRing) }

func (t TextInput) Transpose() TextInput {
	runes := []rune(t.value)
	if len(runes) < 2 || t.cursor == 0 {
		return t
	}
	right := min(t.cursor, len(runes)-1)
	runes[right-1], runes[right] = runes[right], runes[right-1]
	return t.replace(0, len(runes), string(runes)).move(right + 1)
}

func (t TextInput) Undo() TextInput {
	if len(t.undo) == 0 {
		return t
	}
	prior := t.undo[len(t.undo)-1]
	t.undo = slices.Clone(t.undo[:len(t.undo)-1])
	t.value = prior.value
	return t.move(prior.cursor)
}

// WithHistory copies caller-owned history and starts browsing at the draft.
func (t TextInput) WithHistory(history []string) TextInput {
	t.history = slices.Clone(history)
	t.historyIdx = len(t.history)
	t.historyDraft = t.snapshot()
	return t
}
func (t TextInput) History() []string { return slices.Clone(t.history) }
func (t TextInput) AddHistory(value string) TextInput {
	if value != "" && (len(t.history) == 0 || t.history[len(t.history)-1] != value) {
		t.history = append(slices.Clone(t.history), value)
	}
	t.historyIdx = len(t.history)
	return t
}
func (t TextInput) HistoryPrev() TextInput {
	if t.historyIdx <= 0 {
		return t
	}
	if t.historyIdx == len(t.history) {
		t.historyDraft = t.snapshot()
	}
	t.historyIdx--
	return t.replace(0, len([]rune(t.value)), t.history[t.historyIdx]).LineEnd()
}
func (t TextInput) HistoryNext() TextInput {
	if t.historyIdx >= len(t.history) {
		return t
	}
	t.historyIdx++
	if t.historyIdx == len(t.history) {
		return t.replace(0, len([]rune(t.value)), t.historyDraft.value).move(t.historyDraft.cursor)
	}
	return t.replace(0, len([]rune(t.value)), t.history[t.historyIdx]).LineEnd()
}

func (t TextInput) EnterNormal() TextInput {
	if t.mode == "insert" && t.cursor > 0 {
		t.cursor--
	}
	t.mode = "normal"
	return t.move(t.cursor)
}
func (t TextInput) EnterInsert() TextInput { t.mode = "insert"; return t }
func (t TextInput) Append() TextInput      { return t.EnterInsert().CharForward() }
func (t TextInput) InsertStart() TextInput { return t.EnterInsert().FirstNonBlank() }
func (t TextInput) AppendEnd() TextInput   { return t.EnterInsert().LineEnd() }
func (t TextInput) ChangeToEnd() TextInput { return t.EnterInsert().KillToEnd() }

func (t TextInput) Submit(rs RunState) RunState {
	rs = rs.WithScreen(rs.Screen().UpdateFocusedText(func(cur TextInput) TextInput { return cur.AddHistory(cur.Value()) }))
	if t.onSubmit == nil {
		return rs
	}
	return t.onSubmit(rs, t.value)
}
func (t TextInput) Cancel(rs RunState) RunState {
	if t.onCancel == nil {
		return rs
	}
	return t.onCancel(rs)
}
