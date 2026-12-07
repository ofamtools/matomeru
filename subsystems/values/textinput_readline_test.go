package values

import "testing"

func textBuffer(value string) TextInput { return NewTextInput("text", "/", value, "insert", nil, nil) }

func assertText(t *testing.T, got TextInput, value string, cursor int) {
	t.Helper()
	if got.Value() != value || got.Cursor() != cursor {
		t.Fatalf("text = %q @ %d, want %q @ %d", got.Value(), got.Cursor(), value, cursor)
	}
}

func TestTextInputReadlineEditing(t *testing.T) {
	base := textBuffer("a界c")
	assertText(t, base, "a界c", 3)
	mid := base.CharBack().Insert("🙂")
	assertText(t, mid, "a界🙂c", 3)
	assertText(t, base, "a界c", 3)
	assertText(t, mid.Backspace(), "a界c", 2)
	assertText(t, mid.CharBack().DeleteForward(), "a界c", 2)
	assertText(t, base.LineStart().Backspace(), "a界c", 0)
	assertText(t, base.DeleteForward(), "a界c", 3)
	assertText(t, base.LineStart().CharForward(), "a界c", 1)
	assertText(t, base.LineStart().LineEnd(), "a界c", 3)
	assertText(t, base.Clear().Undo(), "a界c", 3)
	assertText(t, textBuffer("").Transpose(), "", 0)
	assertText(t, textBuffer("a").Transpose(), "a", 1)
	assertText(t, base.Transpose(), "ac界", 3)
	assertText(t, base.CharBack().Transpose(), "ac界", 3)
}

func TestTextInputReadlineWordsAndKills(t *testing.T) {
	base := textBuffer("one  two!")
	assertText(t, base.WordBack(), "one  two!", 5)
	assertText(t, base.WordBack().WordBack(), "one  two!", 0)
	assertText(t, base.LineStart().WordForward(), "one  two!", 3)
	assertText(t, base.LineStart().WordForward().WordForward(), "one  two!", 8)
	back := base.KillWordBack()
	assertText(t, back, "one  ", 5)
	if back.KillRing() != "two!" {
		t.Fatal(back.KillRing())
	}
	front := base.LineStart().KillWordForward()
	assertText(t, front, "  two!", 0)
	assertText(t, front.Yank(), "one  two!", 3)
	start := base.CharBack().KillToStart()
	assertText(t, start, "!", 0)
	if start.KillRing() != "one  two" {
		t.Fatal(start.KillRing())
	}
	assertText(t, start.Yank(), "one  two!", 8)
	end := base.LineStart().CharForward().KillToEnd()
	assertText(t, end, "o", 1)
	assertText(t, end.Yank(), "one  two!", 9)
	assertText(t, end.Undo(), "one  two!", 1)
	if base.KillRing() != "" {
		t.Fatal("kill mutated original")
	}
}

func TestTextInputUndoHistoryImmutable(t *testing.T) {
	base := textBuffer("draft").CharBack()
	history := []string{"first", "界second"}
	b := base.WithHistory(history)
	history[0] = "mutated"
	assertText(t, b.HistoryPrev(), "界second", 7)
	assertText(t, b.HistoryPrev().HistoryPrev(), "first", 5)
	assertText(t, b.HistoryPrev().HistoryPrev().HistoryNext(), "界second", 7)
	assertText(t, b.HistoryPrev().HistoryNext(), "draft", 4)
	assertText(t, b.HistoryPrev().HistoryNext().HistoryNext(), "draft", 4)
	exported := b.History()
	exported[0] = "changed"
	if b.History()[0] != "first" {
		t.Fatal("history getter aliases")
	}
	one := base.Insert("1")
	two := one.Insert("2")
	other := one.Insert("x")
	assertText(t, two.Undo(), "draf1t", 5)
	assertText(t, other.Undo().Undo(), "draft", 4)
	assertText(t, one, "draf1t", 5)
	assertText(t, base.Undo(), "draft", 4)
	if got := b.AddHistory("new").History(); len(got) != 3 || got[2] != "new" {
		t.Fatal(got)
	}
	if len(b.History()) != 2 {
		t.Fatal("append mutated history")
	}
}

func TestTextInputVimNormalMotions(t *testing.T) {
	base := textBuffer("  one two!").EnterNormal()
	assertText(t, base, "  one two!", 9)
	assertText(t, base.LineStart(), "  one two!", 0)
	assertText(t, base.FirstNonBlank(), "  one two!", 2)
	assertText(t, base.LineStart().LineEnd(), "  one two!", 9)
	assertText(t, base.FirstNonBlank().WordForward(), "  one two!", 6)
	assertText(t, base.FirstNonBlank().WordEnd(), "  one two!", 4)
	assertText(t, base.WordBack(), "  one two!", 6)
	assertText(t, base.DeleteForward(), "  one two", 8)
	assertText(t, base.LineStart().ChangeToEnd(), "", 0)
	if base.LineStart().ChangeToEnd().Mode() != "insert" {
		t.Fatal("C did not insert")
	}
	assertText(t, base.FirstNonBlank().Append(), "  one two!", 3)
	assertText(t, base.InsertStart(), "  one two!", 2)
	assertText(t, base.AppendEnd(), "  one two!", 10)
	if base.EnterInsert().Mode() != "insert" {
		t.Fatal("i did not insert")
	}
}

func TestTextInputVimFindRepeat(t *testing.T) {
	base := textBuffer("abcbdb").EnterNormal().LineStart()
	for _, tc := range []struct {
		name          string
		forward, till bool
		start, want   int
	}{
		{"f", true, false, 0, 1}, {"t", true, true, 0, 0}, {"F", false, false, 5, 3}, {"T", false, true, 5, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertText(t, base.move(tc.start).Find(FindChar{Char: 'b', Forward: tc.forward, Till: tc.till}), "abcbdb", tc.want)
		})
	}
	f := base.Find(FindChar{Char: 'b', Forward: true})
	assertText(t, f.RepeatFind(false), "abcbdb", 3)
	assertText(t, f.RepeatFind(false).RepeatFind(true), "abcbdb", 1)
	assertText(t, f.RepeatFind(false).RepeatFind(true).RepeatFind(false), "abcbdb", 3)
	till := base.Find(FindChar{Char: 'b', Forward: true, Till: true})
	assertText(t, till.RepeatFind(false), "abcbdb", 2)
	assertText(t, till.RepeatFind(false).RepeatFind(false), "abcbdb", 4)
	assertText(t, base.Find(FindChar{Char: 'x', Forward: true}), "abcbdb", 0)
	assertText(t, base.RepeatFind(false), "abcbdb", 0)
}

func TestTextInputReadlineAndVimWordBoundaries(t *testing.T) {
	insert := textBuffer("foo-bar")
	assertText(t, insert.move(4).WordBack(), "foo-bar", 0)
	assertText(t, insert.move(3).WordForward(), "foo-bar", 7)
	assertText(t, insert.move(4).KillWordBack(), "bar", 0)
	normal := insert.EnterNormal()
	assertText(t, normal.move(4).WordBack(), "foo-bar", 3)
	assertText(t, normal.move(0).WordForward(), "foo-bar", 3)
}
