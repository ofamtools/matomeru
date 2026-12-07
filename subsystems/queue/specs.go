package queue

import "ofam.dev/matomeru/subsystems/values"

// QueueSpec supplies the initial properties of a named work queue.
// A nonpositive MaxConcurrent leaves capacity uncapped.
type QueueSpec struct {
	Title          string
	ProjectRef     values.Ref
	LaneRef        values.Ref
	Harness        string
	Model          string
	PromptTemplate string
	MaxConcurrent  int
	Paused         bool
}

func (s QueueSpec) fields() values.Map {
	return values.Map{
		"title": s.Title, "project": s.ProjectRef, "lane": s.LaneRef,
		"defaultHarness": s.Harness, "model": s.Model, "promptOverride": s.PromptTemplate,
		"maxConcurrent": s.MaxConcurrent, "paused": s.Paused,
	}
}

// ItemSpec supplies a work title, its linked records, and dispatch rank.
// Higher priorities dispatch first. Equal priorities use ascending Order.
type ItemSpec struct {
	Title    string
	TaskRef  values.Ref
	LaneRef  values.Ref
	Priority int
	Order    int
}

func (s ItemSpec) fields(parent values.Ref) values.Map {
	return values.Map{
		"parent": parent, "title": s.Title, "task": s.TaskRef, "lane": s.LaneRef,
		"priority": s.Priority, "order": s.Order, "status": statusPending,
	}
}
