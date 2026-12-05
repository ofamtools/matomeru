package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
)

// Group levels in the Zero-Field overlay: Group mode keeps an ordered list
// of levels (gmtm's GroupConfigModal, by hint key). A field chip adds a
// level, focuses it, or removes the focused one; "<" and ">" move the
// focused level; the focused level's values (chips, or "/" for the search)
// list the groups it draws, in order. The field chips show each field's
// type and how many records hold it (the store's prop tallies, read as a
// lookup), as o-json's structure rows do.

// SetZeroFieldFieldInfo shows each field chip's type and record count in
// Group mode; off, the chips are the field names alone.
const SetZeroFieldFieldInfo = "query.zeroFieldFieldInfo"

// levelActions are "<" and ">": move the focused group level.
func (m *zeroFieldModal) levelActions() []zeroFieldAction {
	d := m.draft
	if d.Mode != data.QueryModeGroup || d.FocusedGroupField() == "" {
		return nil
	}
	var rows []zeroFieldAction
	for _, mv := range []struct {
		keys, label string
		delta       int
	}{{"<", "earlier", -1}, {">", "later", 1}} {
		if d.CanMoveGroup(mv.delta) {
			rows = append(rows, zeroFieldAction{Keys: mv.keys, Label: d.FocusedGroupField() + " " + mv.label, Row: zfRowLevel,
				InactiveTone: "success", Cmd: zeroFieldCommand{Verb: zfVerbLevel, Index: mv.delta}})
		}
	}
	return rows
}

// levelNumber is n as a circled digit (①..⑳), "(n)" past twenty.
func levelNumber(n int) string {
	if n >= 1 && n <= 20 {
		return string(rune('①' + n - 1))
	}
	return fmt.Sprintf("(%d)", n)
}

// groupLevelMark is a field chip's level number in Group mode ("① "), with
// a pointer on the focused level; empty for a field that is no level.
func (m *zeroFieldModal) groupLevelMark(fd data.QueryFieldDef) string {
	if m.draft.Mode != data.QueryModeGroup {
		return ""
	}
	at := m.draft.Query.GroupIndex(fd.Name)
	if at == 0 {
		return ""
	}
	mark := levelNumber(at) + " "
	if at == m.draft.GroupLevel && len(m.draft.Query.Groups) > 1 {
		mark = "▸" + mark
	}
	return mark
}

// fieldInfo is a field chip's type and record count in Group mode
// ("  enum ×12"), read from the prop tallies; empty when the setting is off.
func (m *zeroFieldModal) fieldInfo(fd data.QueryFieldDef) string {
	if m.draft.Mode != data.QueryModeGroup || (m.a != nil && !m.a.settingBoolOr(SetZeroFieldFieldInfo, true)) {
		return ""
	}
	info := "  " + fd.Type
	if n, ok := m.fieldCount(fd.Name); ok {
		info += fmt.Sprintf(" ×%d", n)
	}
	return info
}

// fieldCount is how many records of the modal's noun (every noun when it
// has none) hold a value in field, from the prop tallies.
func (m *zeroFieldModal) fieldCount(field string) (int, bool) {
	if m.a == nil || m.a.Store == nil || m.a.fieldUsageStamp() < 0 {
		return 0, false
	}
	usage := m.a.fieldUsageSnapshot()
	total, found := 0, false
	for kind, uses := range usage {
		if m.kind != "" && kind != m.kind {
			continue
		}
		if use, ok := uses[field]; ok {
			total, found = total+use.Count, true
		}
	}
	return total, found
}

// groupLevelsLabel is the CURRENT strip's group value: every level in
// order, numbered, with its listed values ("① kind › ② tag[A|C|G]").
func (m *zeroFieldModal) groupLevelsLabel() string {
	parts := make([]string, 0, len(m.draft.Query.Groups))
	for i, g := range m.draft.Query.Groups {
		part := levelNumber(i+1) + " " + g.Field
		if len(g.Values) > 0 {
			part += "[" + strings.Join(g.Values, "|") + "]"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " › ")
}
