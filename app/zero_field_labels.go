package app

import "strings"

// Values of the hints.fieldLabels setting.
const (
	zfLabelsLetters = "letters" // shortest prefix-free letters over one alphabet
	zfLabelsChord   = "chord"   // the earlier e+digit/letter field chord and fixed value keys
)

// zfActionKeys are the single keys the fixed actions take, as a string: the
// mode, any/all, remove-chord, target, reset, save and preset-chord keys.
// The value keys (zfValueHints) are fixed too; fields never use any of them.
const zfActionKeys = "fgsaxATRSP"

func (m *zeroFieldModal) setting(name, def string) string {
	if m.a == nil || m.a.cfg == nil || m.a.cfg.Settings == nil {
		return def
	}
	return m.a.cfg.Settings.String(name, def)
}

// zfFieldAlphabet is the field label alphabet: the hints.fieldAlphabet
// setting (lowercase first, then shifted letters), without any key an action
// or a value chip takes. Case counts: D and d are different keys.
func (m *zeroFieldModal) zfFieldAlphabet() []rune {
	taken := zfActionKeys + strings.Join(zfValueHints, "")
	var out []rune
	seen := map[rune]bool{}
	for _, r := range m.setting(SetHintsFieldAlphabet, zfDefaultFieldAlphabet) {
		if r < '!' || r > '~' || r >= '0' && r <= '9' || seen[r] || strings.ContainsRune(taken, r) {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

// zfDefaultFieldAlphabet lists the letters no fixed action or value chip
// takes, lowercase first and then shifted.
const zfDefaultFieldAlphabet = "depBCDEFGHIJKLMNOQUVWXYZ"

// zfSpreadLabels gives n labels over alpha with no label a prefix of another:
// single keys first, in alphabet order; once n passes len(alpha), the last
// few letters become first letters of two-letter labels: at least two of
// them (when alpha has two), and more only while n labels do not fit; the
// two-letter labels are dealt round-robin across those first letters so no
// one key starts them all.
func zfSpreadLabels(n int, alpha []rune) []string {
	k := len(alpha)
	if k == 0 {
		return make([]string, n)
	}
	if n <= k {
		out := make([]string, n)
		for i := range out {
			out[i] = string(alpha[i])
		}
		return out
	}
	m := min(2, k) // at least two first letters, so no one key starts every two-key label
	for k-m+m*k < n && m < k {
		m++
	}
	out := make([]string, 0, n)
	for _, r := range alpha[:k-m] {
		out = append(out, string(r))
	}
	prefixes := alpha[k-m:]
	for j := 0; len(out) < n; j++ {
		out = append(out, string(prefixes[j%m])+string(alpha[(j/m)%k]))
	}
	return out
}

// zfHintKeys returns the complete key of each of the draft's field chips (by
// place in the one field list) and of each of nValues value chips. Values
// keep their fixed single keys. Letters mode gives fields generated letter
// labels, never a digit and never a key an action or value takes, and a
// field's label depends only on its place in the field list.
func (m *zeroFieldModal) zfHintKeys(nFields, nValues int) (fields, values []string) {
	values = zfValueHints[:min(nValues, len(zfValueHints))]
	if m.setting(SetHintsFieldLabels, zfLabelsLetters) == zfLabelsChord {
		for _, l := range zfFieldLabelsChord(nFields) {
			fields = append(fields, zfChordField+l)
		}
		return fields, values
	}
	return zfSpreadLabels(nFields, m.zfFieldAlphabet()), values
}
