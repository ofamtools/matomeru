package data

import (
	"cmp"
	"slices"
	"strings"
)

// The groupings of the unified Work outline. A grouping only changes which
// header rows the same items sit under; it never changes a parent link.
const (
	WorkGroupingDomainFeature = "domain_feature"
	WorkGroupingProjectTree   = "project_tree"
	WorkGroupingQueue         = "queue"

	WorkGroupDomain   = "domain"
	WorkGroupFeature  = "feature"
	WorkGroupQueue    = "queue"
	WorkGroupUnsorted = "unsorted"
	WorkGroupItem     = "item"
	// WorkGroupAlias is a second listing of an item that belongs to more
	// than one feature. The item's children are listed only under its first
	// feature.
	WorkGroupAlias = "alias"

	workGroupIDPrefix = "workgroup:"
)

// WorkFeature is a feature concept as the grouping needs it: who it is and
// which problem domain it files under ("" when it names none).
type WorkFeature struct {
	ID, Title, Domain string
}

// GroupNode is one row of a grouped Work outline: a virtual header (domain,
// feature, queue, unsorted) or an item. Count is the number of items listed
// directly under a header.
type GroupNode struct {
	ID        string      `json:"id"`
	Kind      string      `json:"kind"`
	Title     string      `json:"title,omitempty"`
	ItemID    string      `json:"itemId,omitempty"`
	FeatureID string      `json:"featureId,omitempty"`
	Queue     string      `json:"queue,omitempty"`
	Count     int         `json:"count,omitempty"`
	Children  []GroupNode `json:"children,omitempty"`
}

// IsWorkGroupID reports whether id names a virtual row (a header or an
// alias) rather than a stored record.
func IsWorkGroupID(id string) bool { return strings.HasPrefix(id, workGroupIDPrefix) }

func workGroupID(kind string, parts ...string) string {
	return workGroupIDPrefix + kind + ":" + strings.Join(parts, ":")
}

// ParseWorkGroupID splits a virtual row ID into its kind and what it names:
// a feature header names its feature, a queue header its queue, and an alias
// both its feature and the item it repeats.
func ParseWorkGroupID(id string) (GroupNode, bool) {
	rest, ok := strings.CutPrefix(id, workGroupIDPrefix)
	if !ok {
		return GroupNode{}, false
	}
	kind, name, _ := strings.Cut(rest, ":")
	node := GroupNode{ID: id, Kind: kind}
	switch kind {
	case WorkGroupFeature:
		node.FeatureID = name
	case WorkGroupQueue:
		node.Queue = name
	case WorkGroupAlias:
		node.FeatureID, node.ItemID, _ = strings.Cut(name, ":")
	case WorkGroupDomain, WorkGroupUnsorted:
	default:
		return GroupNode{}, false
	}
	return node, true
}

// GroupWorkItems lays items (a project's work items in parent order) out
// under the virtual headers of grouping:
//
//   - project_tree: no headers, the parent tree as it is.
//   - domain_feature: Domain › Feature › items. An item is listed under each
//     feature it belongs to (in full under the first, as an alias under the
//     rest); an item with no feature of its own stays beneath its parent, and
//     a top-level item with none lands in Unsorted.
//   - queue: Queue › items, by the queue an item names itself; the rest stay
//     beneath their parent or land in the unqueued group.
//
// When no item has a feature (or none is queued) the only group would be
// the leftover one, so the items come back flat with no header: a project
// that has not adopted features yet looks like the plain outline.
//
// featuresOf and queueOf report an item's own membership, not an inherited
// one. Either may be nil.
func GroupWorkItems(items []TreeNode, grouping string, featuresOf func(Record) []WorkFeature, queueOf func(Record) string) []GroupNode {
	switch grouping {
	case WorkGroupingDomainFeature:
		if featuresOf == nil {
			featuresOf = func(Record) []WorkFeature { return nil }
		}
		return groupWorkByFeature(items, featuresOf)
	case WorkGroupingQueue:
		if queueOf == nil {
			queueOf = func(Record) string { return "" }
		}
		return groupWorkByQueue(items, queueOf)
	default:
		return workItemNodes(items, func(Record) bool { return false })
	}
}

// workItemNodes mirrors nodes as item rows, leaving out every descendant
// that lifted reports as listed elsewhere.
func workItemNodes(nodes []TreeNode, lifted func(Record) bool) []GroupNode {
	var out []GroupNode
	for _, nd := range nodes {
		if lifted(nd.Record) {
			continue
		}
		out = append(out, workItemNode(nd, lifted))
	}
	return out
}

func workItemNode(nd TreeNode, lifted func(Record) bool) GroupNode {
	return GroupNode{ID: nd.Record.ID, Kind: WorkGroupItem, ItemID: nd.Record.ID, Children: workItemNodes(nd.Children, lifted)}
}

// walkWorkRoots calls visit for every top-level item and for every deeper
// item that lifted reports as having a membership of its own.
func walkWorkRoots(nodes []TreeNode, top bool, lifted func(Record) bool, visit func(TreeNode)) {
	for _, nd := range nodes {
		if top || lifted(nd.Record) {
			visit(nd)
		}
		walkWorkRoots(nd.Children, false, lifted, visit)
	}
}

func groupWorkByFeature(items []TreeNode, featuresOf func(Record) []WorkFeature) []GroupNode {
	memo := map[string][]WorkFeature{}
	features := func(rec Record) []WorkFeature {
		if fs, ok := memo[rec.ID]; ok {
			return fs
		}
		fs := slices.Clone(featuresOf(rec))
		slices.SortStableFunc(fs, compareWorkFeatures)
		memo[rec.ID] = fs
		return fs
	}
	lifted := func(rec Record) bool { return len(features(rec)) > 0 }

	type featureGroup struct {
		feature WorkFeature
		rows    []GroupNode
	}
	byFeature := map[string]*featureGroup{}
	var order []*featureGroup
	unsorted := GroupNode{ID: workGroupID(WorkGroupUnsorted), Kind: WorkGroupUnsorted, Title: "Unsorted"}
	walkWorkRoots(items, true, lifted, func(nd TreeNode) {
		fs := features(nd.Record)
		if len(fs) == 0 {
			unsorted.Children = append(unsorted.Children, workItemNode(nd, lifted))
			return
		}
		for i, f := range fs {
			g := byFeature[f.ID]
			if g == nil {
				g = &featureGroup{feature: f}
				byFeature[f.ID] = g
				order = append(order, g)
			}
			if i == 0 {
				g.rows = append(g.rows, workItemNode(nd, lifted))
				continue
			}
			g.rows = append(g.rows, GroupNode{
				ID: workGroupID(WorkGroupAlias, f.ID, nd.Record.ID), Kind: WorkGroupAlias, ItemID: nd.Record.ID, FeatureID: f.ID,
			})
		}
	})
	if len(order) == 0 {
		// Nothing is sorted into a feature yet: a lone Unsorted header would
		// only add a level, so the items are drawn flat, as the plain outline.
		return unsorted.Children
	}
	slices.SortStableFunc(order, func(x, y *featureGroup) int { return compareWorkFeatures(x.feature, y.feature) })

	var out []GroupNode
	domainAt := map[string]int{}
	for _, g := range order {
		domain := strings.TrimSpace(g.feature.Domain)
		i, ok := domainAt[strings.ToLower(domain)]
		if !ok {
			title := domain
			if title == "" {
				title = "No domain"
			}
			i = len(out)
			domainAt[strings.ToLower(domain)] = i
			out = append(out, GroupNode{ID: workGroupID(WorkGroupDomain, strings.ToLower(domain)), Kind: WorkGroupDomain, Title: title})
		}
		out[i].Children = append(out[i].Children, GroupNode{
			ID: workGroupID(WorkGroupFeature, g.feature.ID), Kind: WorkGroupFeature, Title: g.feature.Title,
			FeatureID: g.feature.ID, Count: len(g.rows), Children: g.rows,
		})
		out[i].Count += len(g.rows)
	}
	if len(unsorted.Children) > 0 {
		unsorted.Count = len(unsorted.Children)
		out = append(out, unsorted)
	}
	return out
}

// compareWorkFeatures orders features by domain then title; features that
// name no domain come last.
func compareWorkFeatures(x, y WorkFeature) int {
	xd, yd := strings.ToLower(strings.TrimSpace(x.Domain)), strings.ToLower(strings.TrimSpace(y.Domain))
	if (xd == "") != (yd == "") {
		if xd == "" {
			return 1
		}
		return -1
	}
	return cmp.Or(cmp.Compare(xd, yd), cmp.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title)), cmp.Compare(x.ID, y.ID))
}

func groupWorkByQueue(items []TreeNode, queueOf func(Record) string) []GroupNode {
	queue := func(rec Record) string { return strings.TrimSpace(queueOf(rec)) }
	lifted := func(rec Record) bool { return queue(rec) != "" }
	byQueue := map[string]*GroupNode{}
	var names []string
	walkWorkRoots(items, true, lifted, func(nd TreeNode) {
		name := queue(nd.Record)
		g := byQueue[name]
		if g == nil {
			title := name
			if title == "" {
				title = "Not queued"
			}
			g = &GroupNode{ID: workGroupID(WorkGroupQueue, name), Kind: WorkGroupQueue, Title: title, Queue: name}
			byQueue[name] = g
			names = append(names, name)
		}
		g.Children = append(g.Children, workItemNode(nd, lifted))
	})
	slices.SortStableFunc(names, func(x, y string) int {
		if (x == "") != (y == "") {
			if x == "" {
				return 1
			}
			return -1
		}
		return cmp.Compare(strings.ToLower(x), strings.ToLower(y))
	})
	if len(names) == 1 && names[0] == "" {
		// Nothing is queued: no lone "Not queued" header, the items flat.
		return byQueue[""].Children
	}
	out := make([]GroupNode, 0, len(names))
	for _, name := range names {
		g := *byQueue[name]
		g.Count = len(g.Children)
		out = append(out, g)
	}
	return out
}

// IsActiveWorkItem reports whether an item belongs in the Work section's
// Active view: its own status is active or blocked, or one of its lanes is
// running or in review.
func IsActiveWorkItem(rec Record, lanes []LaneState) bool {
	switch rec.Text("workStatus") {
	case "active", "blocked":
		return true
	}
	return slices.ContainsFunc(lanes, func(l LaneState) bool { return l.Status == "running" || l.Status == "review" })
}

// LiveLaneStatesByTask returns, per task ID, the running and review lanes
// working on it: by the lane's "task" field and by its track relations. It
// answers what TaskLaneStates answers for one task, in one pass over the
// lanes.
func LiveLaneStatesByTask(s *Store) (map[string][]LaneState, error) {
	res, err := s.Query(Query{Kind: KindLane})
	if err != nil {
		return nil, err
	}
	out := map[string][]LaneState{}
	for _, lane := range res.Items {
		state := LaneState{ID: lane.ID, Status: lane.Text(laneStatusField), UpdatedAt: lane.UpdatedAt}
		if state.Status != "running" && state.Status != "review" {
			continue
		}
		tasks := map[string]bool{}
		if ref, ok := lane.RefField("task"); ok && ref.Kind == KindTask {
			tasks[ref.ID] = true
		}
		tracked, err := s.Related(lane.Ref(), RelTrack, Outgoing)
		if err != nil {
			return nil, err
		}
		for _, rel := range tracked {
			if rel.To.Kind == KindTask {
				tasks[rel.To.ID] = true
			}
		}
		for id := range tasks {
			out[id] = append(out[id], state)
		}
	}
	return out, nil
}

// WorkFeaturesByTask returns, per task ID, the feature concepts the task
// belongs to, read from the concept side so the cost follows the number of
// concepts, not tasks. A feature's problem domain is its concept's
// targetKind: the same key the Features page files a concept under.
func WorkFeaturesByTask(s *Store) (map[string][]WorkFeature, error) {
	res, err := s.Query(Query{Kind: KindConcept})
	if err != nil {
		return nil, err
	}
	out := map[string][]WorkFeature{}
	for _, concept := range res.Items {
		tasks, err := ItemsOfFeature(s, concept.Ref())
		if err != nil {
			return nil, err
		}
		if len(tasks) == 0 {
			continue
		}
		title := strings.TrimSpace(concept.Text("title"))
		if title == "" {
			title = concept.ID
		}
		feature := WorkFeature{ID: concept.ID, Title: title, Domain: strings.TrimSpace(concept.Text(FieldConceptTargetKind))}
		for _, task := range tasks {
			out[task.ID] = append(out[task.ID], feature)
		}
	}
	return out, nil
}

// WorkQueueOf reports the named queue an item puts itself in: its queue ref
// or queueName. An item that names neither is not queued and reads "".
func WorkQueueOf(rec Record, queueTitles map[string]string) string {
	_, hasRef := rec.RefField(FieldQueue)
	if !hasRef && strings.TrimSpace(rec.Text(FieldQueueName)) == "" {
		return ""
	}
	return QueueNameOf(rec, queueTitles)
}
