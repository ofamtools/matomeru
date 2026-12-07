package values

// Capabilities exposes the buffer's atomic operations. Binding data selects
// which operations are invoked in each local mode.
func (t TextInput) Capabilities() []Capability {
	caps := []Capability{
		t.textCapability("text.insert", "type", func(cur TextInput, args Args) TextInput { return cur.Insert(args.String("text", "")) }),
		t.editCapability("text.clear", "clear", TextInput.Clear),
		t.editCapability("text.lineStart", "line start", TextInput.LineStart),
		t.editCapability("text.lineEnd", "line end", TextInput.LineEnd),
		t.editCapability("text.firstNonBlank", "first nonblank", TextInput.FirstNonBlank),
		t.editCapability("text.charBack", "previous character", TextInput.CharBack),
		t.editCapability("text.charForward", "next character", TextInput.CharForward),
		t.editCapability("text.wordBack", "previous word", TextInput.WordBack),
		t.editCapability("text.wordForward", "next word", TextInput.WordForward),
		t.editCapability("text.wordEnd", "word end", TextInput.WordEnd),
		t.editCapability("text.deleteForward", "delete character", TextInput.DeleteForward),
		t.editCapability("text.killWordBack", "kill previous word", TextInput.KillWordBack),
		t.editCapability("text.killWordForward", "kill next word", TextInput.KillWordForward),
		t.editCapability("text.killToStart", "kill to start", TextInput.KillToStart),
		t.editCapability("text.killToEnd", "kill to end", TextInput.KillToEnd),
		t.editCapability("text.yank", "yank", TextInput.Yank),
		t.editCapability("text.transpose", "transpose", TextInput.Transpose),
		t.editCapability("text.undo", "undo", TextInput.Undo),
		t.editCapability("text.historyPrev", "previous history", TextInput.HistoryPrev),
		t.editCapability("text.historyNext", "next history", TextInput.HistoryNext),
		t.editCapability("text.enterNormal", "normal mode", TextInput.EnterNormal),
		t.editCapability("text.enterInsert", "insert mode", TextInput.EnterInsert),
		t.editCapability("text.append", "append", TextInput.Append),
		t.editCapability("text.insertStart", "insert at start", TextInput.InsertStart),
		t.editCapability("text.appendEnd", "append at end", TextInput.AppendEnd),
		t.editCapability("text.changeToEnd", "change to end", TextInput.ChangeToEnd),
		t.textCapability("text.findChar", "find character", func(cur TextInput, args Args) TextInput {
			chars := []rune(args.String("char", ""))
			if len(chars) != 1 {
				return cur
			}
			return cur.Find(FindChar{Char: chars[0], Forward: args.Bool("forward", true), Till: args.Bool("till", false)})
		}),
		t.editCapability("text.repeatFind", "repeat find", func(cur TextInput) TextInput { return cur.RepeatFind(false) }),
		t.editCapability("text.repeatFindReverse", "reverse find", func(cur TextInput) TextInput { return cur.RepeatFind(true) }),
		{Name: "text.backspace", Hint: "backspace", Owner: t.Ref(), Apply: func(rs RunState, args Args) RunState {
			if t.IsCollectionQuery() && t.Value() == "" {
				return t.Cancel(rs)
			}
			return t.editCapability("text.backspace", "backspace", TextInput.Backspace).Apply(rs, args)
		}},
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

func (t TextInput) editCapability(name, hint string, update func(TextInput) TextInput) Capability {
	return t.textCapability(name, hint, func(cur TextInput, _ Args) TextInput { return update(cur) })
}

func (t TextInput) textCapability(name, hint string, update func(TextInput, Args) TextInput) Capability {
	return Capability{Name: name, Hint: hint, Owner: t.Ref(), Apply: func(rs RunState, args Args) RunState {
		value := t.Value()
		screen := rs.Screen().UpdateFocusedText(func(cur TextInput) TextInput {
			next := update(cur, args)
			value = next.Value()
			return next
		})
		return rs.WithScreen(screen).WithValue("text", value)
	}}
}

func (t TextInput) queryCapability(name, hint string, update func(Region) Region) Capability {
	return Capability{Name: name, Hint: hint, Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(update))
	}}
}
