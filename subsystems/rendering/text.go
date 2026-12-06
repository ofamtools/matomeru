package rendering

import "strings"

const (
	escByte    = 0x1b
	bellByte   = 0x07
	csiIntro   = '['
	oscIntro   = ']'
	stringTerm = '\\'
)

// paintText is the terminal frame with every escape sequence removed and
// trailing blanks trimmed from each row.
func paintText(p Painted) ([]byte, error) {
	lines := strings.Split(StripEscapes(p.ANSI), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// StripEscapes removes terminal escape sequences (CSI, OSC and two-byte
// escapes) from s and keeps every other byte.
func StripEscapes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != escByte {
			b.WriteByte(s[i])
			i++
			continue
		}
		i = skipEscape(s, i)
	}
	return b.String()
}

// skipEscape returns the index just past the escape sequence starting at i.
func skipEscape(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case csiIntro:
		return skipCSI(s, i+2)
	case oscIntro:
		return skipOSC(s, i+2)
	}
	return i + 2
}

// skipCSI skips parameter and intermediate bytes up to and including the final byte.
func skipCSI(s string, i int) int {
	for ; i < len(s); i++ {
		if s[i] >= '@' && s[i] <= '~' {
			return i + 1
		}
	}
	return len(s)
}

// skipOSC skips an operating system command up to its BEL or ESC \ terminator.
func skipOSC(s string, i int) int {
	for ; i < len(s); i++ {
		if s[i] == bellByte {
			return i + 1
		}
		if s[i] == escByte && i+1 < len(s) && s[i+1] == stringTerm {
			return i + 2
		}
	}
	return len(s)
}
