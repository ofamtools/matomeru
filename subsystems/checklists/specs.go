package checklists

// ChecklistSpec is the data used to start a living checklist.
type ChecklistSpec struct {
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	OwnerKind   string     `json:"ownerKind,omitempty"`
	Items       []ItemSpec `json:"items,omitempty"`
}

// ItemSpec is the data used to add a checklist item.
type ItemSpec struct {
	Title    string `json:"title"`
	Notes    string `json:"notes,omitempty"`
	Assignee string `json:"assignee,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
}
