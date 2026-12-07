package values

import (
	"unicode"
	"unicode/utf8"
)

// FindChar describes a directional single-character search.
type FindChar struct {
	Char    rune
	Forward bool
	Till    bool
}

// FindInText finds the next matching rune, excluding the current position.
func FindInText(runes []rune, cursor int, fc FindChar) (int, bool) {
	return findChar(len(runes), cursor, fc, func(i int) bool { return runes[i] == fc.Char })
}

// FindInTitles searches visible titles by their case-insensitive initial rune.
func FindInTitles(titles []string, cursor int, fc FindChar) (int, bool) {
	return findChar(len(titles), cursor, fc, func(i int) bool {
		first, size := utf8.DecodeRuneInString(titles[i])
		return size > 0 && unicode.ToLower(first) == unicode.ToLower(fc.Char)
	})
}

func findChar(total, cursor int, fc FindChar, matches func(int) bool) (int, bool) {
	step := -1
	if fc.Forward {
		step = 1
	}
	for i := cursor + step; i >= 0 && i < total; i += step {
		if matches(i) {
			if fc.Till {
				return i - step, true
			}
			return i, true
		}
	}
	return cursor, false
}

// RepeatFindInText advances past the last till match without changing its direction.
func RepeatFindInText(runes []rune, cursor int, fc FindChar) (int, bool) {
	start := repeatFindStart(cursor, fc)
	if target, ok := FindInText(runes, start, fc); ok {
		return target, true
	}
	return cursor, false
}

// RepeatFindInTitles advances past the previous till match in visible title order.
func RepeatFindInTitles(titles []string, cursor int, fc FindChar) (int, bool) {
	if target, ok := FindInTitles(titles, repeatFindStart(cursor, fc), fc); ok {
		return target, true
	}
	return cursor, false
}

func repeatFindStart(cursor int, fc FindChar) int {
	if !fc.Till {
		return cursor
	}
	if fc.Forward {
		return cursor + 1
	}
	return cursor - 1
}
