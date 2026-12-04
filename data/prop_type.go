package data

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// PropTypeAuto is the property type that means "read it from the value".
const PropTypeAuto = "auto"

// PropTypeDate is a date or time: kept as RFC 3339 text in a string
// property whose showFormat is time (ShowFormatTime).
const PropTypeDate = "date"

// PropTypes are the types a property added by name and value can take:
// auto (read from the value), then each type the value can be read as.
func PropTypes() []string {
	return []string{PropTypeAuto, string(core.ParamString), string(core.ParamInt), string(core.ParamFloat),
		string(core.ParamBool), PropTypeDate, string(core.ParamRef), string(core.ParamList)}
}

// PropValue is a typed value read from text: the field spec a noun would
// declare for it (Type, ShowFormat) and the value to store.
type PropValue struct {
	Type       core.ParamType
	ShowFormat string
	Value      any
}

// dateLayouts are the spellings a date or time value is read in.
var dateLayouts = []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"}

// ReadPropValue reads raw as a value of typ (PropTypes). Auto picks the
// first that fits: an int, a float, a bool (true or false), a date, a
// reference (kind:id of a registered noun, or a bare record ID, both
// answered by ref), else text. ref is asked only for text that may name a
// record; nil reads no references.
func ReadPropValue(raw, typ string, ref func(string) (core.Ref, bool)) (PropValue, error) {
	text := strings.TrimSpace(raw)
	if typ == "" || typ == PropTypeAuto {
		return autoPropValue(text, ref), nil
	}
	if read, ok := propReaders[typ]; ok {
		return read(text, ref)
	}
	return PropValue{Type: core.ParamString, Value: raw}, nil
}

// propReaders read text as one named type.
var propReaders = map[string]func(string, func(string) (core.Ref, bool)) (PropValue, error){
	string(core.ParamInt): func(text string, _ func(string) (core.Ref, bool)) (PropValue, error) {
		n, err := strconv.ParseInt(text, 10, 64)
		return PropValue{Type: core.ParamInt, Value: n}, err
	},
	string(core.ParamFloat): func(text string, _ func(string) (core.Ref, bool)) (PropValue, error) {
		f, err := strconv.ParseFloat(text, 64)
		return PropValue{Type: core.ParamFloat, Value: f}, err
	},
	string(core.ParamBool): func(text string, _ func(string) (core.Ref, bool)) (PropValue, error) {
		b, err := strconv.ParseBool(text)
		return PropValue{Type: core.ParamBool, Value: b}, err
	},
	PropTypeDate: func(text string, _ func(string) (core.Ref, bool)) (PropValue, error) {
		t, ok := readDate(text)
		if !ok {
			return PropValue{}, fmt.Errorf("%q is not a date (YYYY-MM-DD or RFC 3339)", text)
		}
		return PropValue{Type: core.ParamString, ShowFormat: ShowFormatTime, Value: t.Format(time.RFC3339)}, nil
	},
	string(core.ParamRef): func(text string, ref func(string) (core.Ref, bool)) (PropValue, error) {
		if ref != nil {
			if r, ok := ref(text); ok {
				return PropValue{Type: core.ParamRef, Value: r}, nil
			}
		}
		return PropValue{}, fmt.Errorf("%q names no record (kind:id or a record ID)", text)
	},
	string(core.ParamList): func(text string, _ func(string) (core.Ref, bool)) (PropValue, error) {
		var items []any
		for _, part := range strings.Split(text, ",") {
			if part = strings.TrimSpace(part); part != "" {
				items = append(items, part)
			}
		}
		return PropValue{Type: core.ParamList, Value: items}, nil
	},
}

func autoPropValue(text string, ref func(string) (core.Ref, bool)) PropValue {
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return PropValue{Type: core.ParamInt, Value: n}
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return PropValue{Type: core.ParamFloat, Value: f} // "inf" and "nan" stay words
	}
	switch strings.ToLower(text) {
	case "true", "false":
		return PropValue{Type: core.ParamBool, Value: strings.EqualFold(text, "true")}
	}
	if t, ok := readDate(text); ok {
		return PropValue{Type: core.ParamString, ShowFormat: ShowFormatTime, Value: t.Format(time.RFC3339)}
	}
	if ref != nil && text != "" && !strings.ContainsAny(text, " \t\n") {
		if r, ok := ref(text); ok {
			return PropValue{Type: core.ParamRef, Value: r}
		}
	}
	return PropValue{Type: core.ParamString, Value: text}
}

func readDate(text string) (time.Time, bool) {
	for _, layout := range dateLayouts {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
