package values

import "unicode"

func textWordClass(r rune) int {
	if unicode.IsSpace(r) {
		return 0
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return 1
	}
	return 2
}

func (t TextInput) FirstNonBlank() TextInput {
	runes := []rune(t.value)
	cursor := 0
	for cursor < len(runes) && unicode.IsSpace(runes[cursor]) {
		cursor++
	}
	return t.move(cursor)
}

func readlineWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func (t TextInput) wordBackIndex() int {
	runes, cursor := []rune(t.value), t.cursor
	if t.mode != "normal" {
		for cursor > 0 && !readlineWord(runes[cursor-1]) {
			cursor--
		}
		for cursor > 0 && readlineWord(runes[cursor-1]) {
			cursor--
		}
		return cursor
	}
	for cursor > 0 && textWordClass(runes[cursor-1]) == 0 {
		cursor--
	}
	if cursor > 0 {
		class := textWordClass(runes[cursor-1])
		for cursor > 0 && textWordClass(runes[cursor-1]) == class {
			cursor--
		}
	}
	return cursor
}
func (t TextInput) WordBack() TextInput { return t.move(t.wordBackIndex()) }

func (t TextInput) wordForwardIndex(normal bool) int {
	runes, cursor := []rune(t.value), t.cursor
	if normal {
		if cursor < len(runes) {
			class := textWordClass(runes[cursor])
			for cursor < len(runes) && textWordClass(runes[cursor]) == class {
				cursor++
			}
		}
		for cursor < len(runes) && textWordClass(runes[cursor]) == 0 {
			cursor++
		}
	} else {
		for cursor < len(runes) && !readlineWord(runes[cursor]) {
			cursor++
		}
		for cursor < len(runes) && readlineWord(runes[cursor]) {
			cursor++
		}
	}
	return cursor
}
func (t TextInput) WordForward() TextInput { return t.move(t.wordForwardIndex(t.mode == "normal")) }
func (t TextInput) WordEnd() TextInput {
	runes, cursor := []rune(t.value), t.cursor+1
	for cursor < len(runes) && textWordClass(runes[cursor]) == 0 {
		cursor++
	}
	if cursor < len(runes) {
		class := textWordClass(runes[cursor])
		for cursor+1 < len(runes) && textWordClass(runes[cursor+1]) == class {
			cursor++
		}
	}
	return t.move(cursor)
}
func (t TextInput) KillWordBack() TextInput    { return t.kill(t.wordBackIndex(), t.cursor) }
func (t TextInput) KillWordForward() TextInput { return t.kill(t.cursor, t.wordForwardIndex(false)) }

// Find remembers the requested direction even when no match exists.
func (t TextInput) Find(fc FindChar) TextInput {
	t.lastFind = &fc
	if cursor, found := FindInText([]rune(t.value), t.cursor, fc); found {
		return t.move(cursor)
	}
	return t
}
func (t TextInput) RepeatFind(reverse bool) TextInput {
	if t.lastFind == nil {
		return t
	}
	fc := *t.lastFind
	if reverse {
		fc.Forward = !fc.Forward
	}
	if cursor, found := RepeatFindInText([]rune(t.value), t.cursor, fc); found {
		return t.move(cursor)
	}
	return t
}
