package app

import (
	"strings"

	"ofam.dev/ochazuke/widgets/hints"
)

// Values of the hints.fieldLabels setting.
const (
	zfLabelsLetters = "letters" // shortest prefix-free letters over one alphabet
	zfLabelsChord   = "chord"   // the earlier e+digit/letter field chord and fixed value keys
)

// zfReservedKeys are the lowercase letters the fixed actions start with
// (f g s mode, a any, x remove chord); field and value labels never use them.
const zfReservedKeys = "fgsax"

func (m *zeroFieldModal) setting(name, def string) string {
	if m.a == nil || m.a.cfg == nil || m.a.cfg.Settings == nil {
		return def
	}
	return m.a.cfg.Settings.String(name, def)
}

// zfFieldAlphabet is the label alphabet: the hints.fieldAlphabet setting
// (the hint alphabet, home row first, when empty) without the letters the
// fixed actions use.
func (m *zeroFieldModal) zfFieldAlphabet() string {
	alpha := strings.ToLower(m.setting(SetHintsFieldAlphabet, hints.DefaultAlphabet))
	if strings.TrimSpace(alpha) == "" {
		alpha = hints.DefaultAlphabet
	}
	var b strings.Builder
	for _, r := range alpha {
		if r >= 'a' && r <= 'z' && !strings.ContainsRune(zfReservedKeys, r) && !strings.ContainsRune(b.String(), r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// zfHintKeys returns the complete key of each of the draft's field chips (by
// place in the one field list) and of each of nValues value chips. Letters
// mode builds one prefix-free set over the fields followed by the most
// values a field can show, so a field keeps its key whether or not values
// are drawn, no key contains a digit, and no field key starts with a
// fixed letter.
func (m *zeroFieldModal) zfHintKeys(nFields, nValues int) (fields, values []string) {
	if m.setting(SetHintsFieldLabels, zfLabelsLetters) == zfLabelsChord {
		for _, l := range zfFieldLabelsChord(nFields) {
			fields = append(fields, zfChordField+l)
		}
		return fields, zfValueHints[:min(nValues, len(zfValueHints))]
	}
	all := hints.GenerateLabels(nFields+len(zfValueHints), m.zfFieldAlphabet())
	return all[:nFields], all[nFields : nFields+min(nValues, len(zfValueHints))]
}
