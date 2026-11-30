package data

import "ofam.dev/ochazuke/core"

// taskSchema declares the task noun: one work item, root (a project) or not.
// readiness and ownerReviewedAt are stored facts (see work_item.go); the mark
// an outline draws for a task is derived from them, never stored.
func taskSchema(work, agentStatus StatusColumn) Schema {
	return Schema{
		Kind: KindTask, Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []FieldSpec{
			{Name: "title", Type: core.ParamString, Required: true, Description: "what to do"},
			strFmt("description", "details", ShowFormatMarkdown),
			statusField(work, "one status set for every task, root or not"),
			{Name: "priority", Type: core.ParamString, Enum: []string{"P0", "P1", "P2", "P3", "P5"}, Description: "priority"},
			refTo("parent", KindTask, "parent task; empty for a root task, which displays as a project"),
			{Name: "defaultDir", Type: core.ParamPath, Description: "default directory; empty uses the parent's"},
			{Name: "repo", Type: core.ParamString, FormHidden: true, Description: "repository; empty uses the parent's"},
			str("defaultHarness", "default agent harness; empty uses the parent's"),
			str("projectTheme", "optional theme override for this project portal"),
			{Name: "defaultContextMd", Type: core.ParamString, Role: FieldRoleBody, ShowFormat: ShowFormatMarkdown, Description: "editable default context Markdown prose auto-injected into agent panes for this project"},
			{Name: "order", Type: core.ParamInt, Description: "sibling sort order in the task outline"},
			{Name: "forAgent", Type: core.ParamBool, Default: false, Description: "flagged for agent queue pickup"},
			statusField(agentStatus, "agent workflow state for this task"),
			str("agentAssignee", "agent harness or worker assigned to this task"),
			str("agentDispatchedAt", "when the queued task was last dispatched to an agent pane (RFC 3339)"),
			refTo("agentDispatchedPane", KindPane, "agent pane the task was last dispatched to"),
			{Name: "attachments", Type: core.ParamList, ShowFormat: ShowFormatList, Description: "attached files, images, URLs, or context references"},
			{Name: "threadLocked", Type: core.ParamBool, Default: false, Description: "prevent automatic agent replies in this task's note thread"},
			str("readAt", "when the owner read the task (RFC 3339)"),
			{Name: FieldTaskType, Type: core.ParamString, Enum: []string{TaskTypeHuman, TaskTypeRewrite, TaskTypeJoin, TaskTypeSplit}, Default: TaskTypeHuman, Description: "how the task originated"},
			queueNameField(),
			queueRefField(),
			{Name: FieldReadiness, Type: core.ParamString, FormHidden: true, Enum: []string{ReadinessIdea, ReadinessRaw, ReadinessProposed, ReadinessRefined}, Description: "how far the item is thought through (idea, raw, proposed, refined); empty is a legacy task and reads as refined"},
			{Name: FieldIdeaPromotedAt, Type: core.ParamString, FormHidden: true, Description: "when this retained idea was last promoted to a new raw task (RFC 3339)"},
			{Name: FieldOwnerReviewedAt, Type: core.ParamString, FormHidden: true, Description: "when the owner reviewed the finished work (RFC 3339); empty means not reviewed"},
		},
		StatusColumns:  []StatusColumn{work, agentStatus},
		DefaultColumns: []string{"title", "workStatus", "priority", "parent"},
		Relations: universalRelations(
			RelationSpec{Kind: RelRepo, Title: "Repos", TargetKinds: []string{KindRepo}, Direction: DirectionOutgoing, InForm: true, FormField: "repos", FormAddLabel: "repo", FormDescription: "linked repositories"},
			RelationSpec{Kind: RelDirectory, Title: "Directories", Direction: DirectionOutgoing},
			RelationSpec{Kind: RelDerivedFrom, Title: "Rewrites", TargetKinds: []string{KindTask}, Direction: DirectionBoth},
			RelationSpec{Kind: RelSplitFrom, Title: "Splits", TargetKinds: []string{KindTask}, Direction: DirectionBoth},
			RelationSpec{Kind: RelJoinedFrom, Title: "Joins", TargetKinds: []string{KindTask}, Direction: DirectionBoth},
			RelationSpec{Kind: RelFeature, Title: "Features", TargetKinds: []string{KindConcept}, Direction: DirectionOutgoing},
		),
		Hierarchy:  &HierarchySpec{ParentField: "parent", OrderField: "order", RootTitle: "Project", DefaultView: "tree"},
		FactFields: []string{"forAgent", "agentStatus", "agentDispatchedAt", "threadLocked"},
		BadgeRules: []BadgeRule{
			{When: `fields.agentStatus == "queued"`, Text: "agent:queued", Tone: "accent"},
			{When: `fields.agentStatus == "working"`, Text: "agent:working", Tone: "state.working"},
			{When: `fields.agentStatus == "needs_you"`, Text: "agent:needs you", Tone: "state.needs-input"},
			{When: `fields.agentStatus == "done"`, Text: "agent:done", Tone: "state.done.dim"},
		},
		GutterRules: []GutterRule{
			{When: `fields.agentStatus == "needs_you"`, Glyph: "?", Tone: "state.needs-input"},
			{When: `fields.agentStatus == "working"`, Glyph: "●", Tone: "state.working"},
			{When: `fields.agentStatus == "done"`, Glyph: "✓", Tone: "state.done"},
			{When: `fields.agentStatus == "queued" && fields.agentDispatchedAt`, Glyph: "↗", Tone: "accent"},
			{When: `fields.agentStatus == "queued" && !fields.agentDispatchedAt`, Glyph: "◇", Tone: "muted"},
		},
		StyleRules: []StyleRule{
			{When: `fields.priority == "P0"`, Target: "priority", Tone: "error"},
			{When: `fields.priority == "P1"`, Target: "priority", Tone: "warning"},
		},
	}
}
