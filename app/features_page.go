package app

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/tree"
)

// Space, widget, task-root, and command constants for the self-hosted Features page.
const (
	SpaceFeatures = "features"

	featuresCaptureTree  = "features.capture.tree"
	featuresCapturePanel = "features.capture.panel"
	featuresCaptureTitle = "Quick Capture (Features Wishlist) · n/o add · b clean-slate · tab indent"

	FeaturesWishlistTitle = "Features Wishlist"
	FeaturesGroupsTitle   = "Organized Feature Groups"

	CmdFeaturesNavSelect      = "features.nav.select"
	CmdFeaturesNavGroupToggle = "features.nav.group.toggle"
	CmdFeaturesQuickCapture   = "features.capture.add"
	CmdFeaturesCaptureFocus   = "features.capture.focus"
	CmdFeaturesCaptureToggle  = "features.capture.expand"
	CmdFeaturesItemOpen       = "features.item.open"
	CmdFeaturesSuggestProp    = "features.suggest.prop"
	CmdFeaturesSuggestView    = "features.suggest.view"
	CmdFeaturesSuggestConcept = "features.suggest.concept"
)

// FeaturesController owns cached local-checkout detection, the left-nav tree
// (selection, folds and filter live on the tree model), inline raw note
// editing, and Quick Capture expansion for the Features page.
type FeaturesController struct {
	activeKey        string
	navTree          *tree.Model
	navAdoptActive   bool // next sync selects activeKey's row instead of reading the selection
	captureExpanded  bool
	noteInput        *input.Model
	noteEditing      bool
	noteGen          int
	detectCached     bool
	detectEnabledKey string
	detectRepoPath   string
	detectActive     bool
	detectResolved   string
	domainScanCached bool
	domainScanRepo   string
	domainScanItems  []views.DomainOccurrence
}

func newFeaturesController() *FeaturesController {
	return &FeaturesController{}
}

// navModel returns the left-nav tree model, creating it on first use.
func (fc *FeaturesController) navModel() *tree.Model {
	if fc.navTree == nil {
		fc.navTree = tree.New(nil)
		views.ConfigureFeaturesNavTree(fc.navTree)
	}
	return fc.navTree
}

// inFeaturesNavTree reports whether the Features left-nav tree has focus.
func (a *App) inFeaturesNavTree(s *core.State) bool {
	return a != nil && s != nil && s.ActivePage == SpaceFeatures && s.ActiveFrame().FocusID == views.FeaturesNavTreeID && !a.hasOpenModal()
}

// groupCollapsed reports whether nav group key is folded in the nav tree.
func (fc *FeaturesController) groupCollapsed(key string) bool {
	return fc != nil && fc.navTree != nil && fc.navTree.Folded[views.FeaturesGroupPrefix+key]
}

// navViewKey is the nav tree's part of the Features view memo key.
func (fc *FeaturesController) navViewKey() string {
	tm := fc.navModel()
	return fmt.Sprintf("%s:%d:%s:%q:%s", tm.SelectedID, tm.Offset, sortedTrueKeys(tm.Folded), tm.FilterQuery(), tm.FilterMode())
}

func (a *App) featuresCtrl() *FeaturesController {
	if a.features == nil {
		a.features = newFeaturesController()
	}
	return a.features
}

func (fc *FeaturesController) invalidateDetection() {
	if fc == nil {
		return
	}
	fc.detectCached = false
	fc.detectEnabledKey = ""
	fc.detectRepoPath = ""
	fc.detectActive = false
	fc.detectResolved = ""
	fc.domainScanCached = false
	fc.domainScanRepo = ""
	fc.domainScanItems = nil
}

func (fc *FeaturesController) activeItemKey() string {
	if fc != nil && strings.TrimSpace(fc.activeKey) != "" {
		return fc.activeKey
	}
	return featurePageKey(SpacePanes).String()
}

func (a *App) featuresViewKey(s core.State) string {
	active, repoPath := a.detectMatomeruCheckout()
	if !active && s.ActivePage != SpaceFeatures {
		return "0"
	}
	if s.ActivePage != SpaceFeatures {
		return "1:" + repoPath
	}
	fc := a.featuresCtrl()
	return fmt.Sprintf("1:%s:%s:%t:%t:%t:%t:%t:%t:%d:%s:%s",
		repoPath, fc.activeItemKey(), fc.captureExpanded,
		a.featuresCaptureDockedEnabled(), a.featuresOutlineEnabled(), a.featuresDomainNavEnabled(), fc.noteEditing,
		a.isCleanSlateActive(data.KindTask, featuresCaptureTree),
		fc.noteGen,
		a.featuresOutlineViewKeySuffix(),
		fc.navViewKey(),
	)
}

// --- Nav & Detail Projection ----------------------------------------------------

func (a *App) countFeaturesPageMatches(snap featuresSnapshot, pk string, keywords []string) int {
	count := 0
	for _, g := range snap.featureGroups {
		if a.recordMatchesTarget(g, "targetPages", pk, keywords, true) {
			count++
		}
	}
	for _, rt := range snap.rawThoughts {
		if a.recordMatchesTarget(rt, "targetPages", pk, keywords, false) {
			count++
		}
	}
	return count
}

func (a *App) buildFeaturesPageNavItems(snap featuresSnapshot, activeKey string, validKeys map[string]bool) []views.FeaturesNavItem {
	var pageKeys []string
	addPage := func(k string) {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(pageKeys, k) {
			pageKeys = append(pageKeys, k)
		}
	}
	for _, sp := range spaces {
		addPage(sp.id)
	}
	if a.projectsTopNavTabEnabled() {
		addPage(SpaceProjects)
	}
	addPage(SpaceFeatures)
	for _, cat := range defaultFeaturesPageCatalog() {
		addPage(cat.Key)
	}

	pageItems := make([]views.FeaturesNavItem, 0, len(pageKeys))
	for _, pk := range pageKeys {
		cat, hasCat := lookupFeaturesPageCatalog(pk)
		itemKey := featurePageKey(pk).String()
		validKeys[itemKey] = true
		tone := ""
		if !hasCat {
			tone = "muted"
		}
		pageItems = append(pageItems, views.FeaturesNavItem{
			Key:     itemKey,
			Section: "pages",
			Label:   firstNonEmpty(cat.Title, views.Label(pk)),
			Icon:    firstNonEmpty(cat.Icon, "◫"),
			Tone:    tone,
			Count:   a.countFeaturesPageMatches(snap, pk, cat.Keywords),
			Active:  activeKey == itemKey,
		})
	}
	if a.featuresItemizationEnabled() {
		for _, component := range featuresComponentCatalog {
			itemKey := featureComponentKey(component.Key).String()
			validKeys[itemKey] = true
			pageItems = append(pageItems, views.FeaturesNavItem{
				Key: itemKey, Section: "pages", Label: component.View.Name,
				Icon: "·", Active: activeKey == itemKey,
			})
		}
	}
	return pageItems
}

// featuresNounStatus resolves a noun's catalog status: a registered schema is
// always live, and an unregistered noun is planned unless cataloged existing.
func featuresNounStatus(isLive bool, cat featuresNounCatalogEntry) string {
	if isLive {
		return NounStatusLive
	}
	if cat.Status == NounStatusExisting {
		return NounStatusExisting
	}
	return NounStatusPlanned
}

func (a *App) featuresNounNavItem(kind string, liveByKind map[string]data.Schema, snap featuresSnapshot, activeKey string) views.FeaturesNavItem {
	sc, isLive := liveByKind[kind]
	cat, _ := lookupFeaturesNounCatalog(kind)
	status := featuresNounStatus(isLive, cat)
	label := cat.Title
	if isLive {
		label = firstNonEmpty(sc.Plural, sc.Title, label)
	}
	impl, _ := domainVerbsForNoun(kind, snap.specs, snap.keysByID)
	badge, tone := "", ""
	switch {
	case status == NounStatusExisting:
		badge, tone = "existing", "success"
	case status == NounStatusPlanned:
		badge, tone = "planned", "warning"
	case a.isExternalKind(kind):
		badge, tone = a.recordSourceLabel(kind), "info"
	}
	itemKey := featureNounKey(kind).String()
	return views.FeaturesNavItem{
		Key:     itemKey,
		Section: "nouns",
		Label:   firstNonEmpty(label, views.Label(kind)),
		Icon:    firstNonEmpty(cat.Icon, "◆"),
		Badge:   badge,
		Tone:    tone,
		Count:   len(impl),
		Status:  status,
		Planned: status == NounStatusPlanned,
		Active:  activeKey == itemKey,
	}
}

func (a *App) buildFeaturesNounNavItems(snap featuresSnapshot, activeKey string, validKeys map[string]bool) []views.FeaturesNavItem {
	liveByKind := map[string]data.Schema{}
	var liveSchemas []data.Schema
	if a.Store != nil {
		liveSchemas = a.Store.Registry().List()
		for _, sc := range liveSchemas {
			liveByKind[sc.Kind] = sc
		}
	}
	addedKinds := map[string]bool{}
	var nounItems []views.FeaturesNavItem
	appendNoun := func(kind string) {
		if kind == "" || addedKinds[kind] {
			return
		}
		addedKinds[kind] = true
		item := a.featuresNounNavItem(kind, liveByKind, snap, activeKey)
		validKeys[item.Key] = true
		nounItems = append(nounItems, item)
	}
	// Live nouns first (catalog order, then any other registered schema),
	// then existing in-app nouns, then planned nouns.
	catalog := defaultFeaturesNounCatalog()
	for _, cat := range catalog {
		if _, isLive := liveByKind[cat.Kind]; isLive {
			appendNoun(cat.Kind)
		}
	}
	slices.SortFunc(liveSchemas, func(x, y data.Schema) int { return strings.Compare(x.Kind, y.Kind) })
	for _, sc := range liveSchemas {
		appendNoun(sc.Kind)
	}
	for _, status := range []string{NounStatusExisting, NounStatusPlanned} {
		for _, cat := range catalog {
			if featuresNounStatus(false, cat) == status {
				appendNoun(cat.Kind)
			}
		}
	}
	return nounItems
}

func (a *App) buildFeaturesGroupNavItems(snap featuresSnapshot, activeKey string, validKeys map[string]bool) []views.FeaturesNavItem {
	taskSchema := a.schema(data.KindTask)
	groupItems := make([]views.FeaturesNavItem, 0, len(snap.featureGroups))
	for _, g := range snap.featureGroups {
		itemKey := featureGroupKey(g.ID).String()
		status := g.Text("workStatus")
		validKeys[itemKey] = true
		groupItems = append(groupItems, views.FeaturesNavItem{
			Key:     itemKey,
			Section: "groups",
			Label:   views.Title(taskSchema, g),
			Icon:    "◈",
			Badge:   status,
			Tone:    statusToneFor(status),
			Count:   len(a.groupLinkedLanes(g, snap.lanes)) + len(a.groupProvenanceRawThoughts(g)),
			Active:  activeKey == itemKey,
		})
	}
	return groupItems
}

func (a *App) buildFeaturesNav(snap featuresSnapshot, activeKey string) ([]views.FeaturesNavGroup, map[string]bool) {
	fc := a.featuresCtrl()
	validKeys := map[string]bool{}
	groups := []views.FeaturesNavGroup{
		{Key: "pages", Title: "By Page", Collapsed: fc.groupCollapsed("pages"), Items: a.buildFeaturesPageNavItems(snap, activeKey, validKeys)},
		{Key: "nouns", Title: "By Noun", Collapsed: fc.groupCollapsed("nouns"), Items: a.buildFeaturesNounNavItems(snap, activeKey, validKeys)},
	}
	if a.featuresDomainNavEnabled() {
		groups = append(groups, views.FeaturesNavGroup{
			Key:       featuresDomainNavGroup,
			Title:     "Domain",
			Collapsed: fc.groupCollapsed(featuresDomainNavGroup),
			Items:     a.buildFeaturesDomainNavItems(snap, activeKey, validKeys),
		})
	}
	groups = append(groups,
		views.FeaturesNavGroup{Key: "groups", Title: "Organized Groups", Collapsed: fc.groupCollapsed("groups"), Items: a.buildFeaturesGroupNavItems(snap, activeKey, validKeys)},
		a.featuresConceptNav(snap.concepts, activeKey, validKeys),
	)
	return groups, validKeys
}

func (a *App) buildFeaturesDetail(snap featuresSnapshot, activeKey string) views.FeaturesDetailSpec {
	detail := a.buildFeaturesDetailBody(snap, activeKey)
	detail.NoteBox = a.featuresNoteBoxSpec(activeKey, detail.Title)
	return detail
}

func (a *App) buildFeaturesPageDetail(snap featuresSnapshot, fk featureKey, itemized bool) views.FeaturesDetailSpec {
	pk, activeKey := fk.Name, fk.String()
	cat, _ := lookupFeaturesPageCatalog(pk)
	var linkedGroups, thoughts []views.FeaturesLinkedItem
	nounKinds := slices.Clone(featuresPageNouns(pk))
	for _, g := range snap.featureGroups {
		if a.recordMatchesTarget(g, "targetPages", pk, cat.Keywords, true) {
			linkedGroups = append(linkedGroups, a.linkedItemFromRecord(g))
			if containsFold(stringListField(g, "targetPages"), pk) {
				nounKinds = append(nounKinds, stringListField(g, "targetNouns")...)
			}
		}
	}
	for _, rt := range snap.rawThoughts {
		if a.recordMatchesTarget(rt, "targetPages", pk, cat.Keywords, false) {
			thoughts = append(thoughts, a.linkedItemFromRecord(rt))
		}
	}
	detail := views.FeaturesDetailSpec{
		Kind:          string(featureKeyPage),
		Key:           activeKey,
		Title:         firstNonEmpty(cat.Title, views.Label(pk)),
		Subtitle:      "Page · " + pk,
		Summary:       firstNonEmpty(cat.Summary, fmt.Sprintf("Registered Matomeru space %q.", pk)),
		Badges:        []ui.Badge{{Text: "page", Tone: "info"}},
		Highlights:    slices.Clone(cat.Highlights),
		LinkedGroups:  linkedGroups,
		RawThoughts:   thoughts,
		ItemizedNouns: a.featuresItemizedNouns(nounKinds, snap.concepts),
		Concepts: a.featuresConceptItems(snap.concepts, func(rec data.Record) bool {
			return featuresConceptTargets(rec, pk, activeKey)
		}),
		CanSuggestView: itemized,
	}
	if itemized {
		detail.Props = featuresPagePropRows(pk)
		detail.Views = featuresViewsWithSuggestions(featuresPageViews(pk, detail), snap.concepts, pk, activeKey)
	}
	if a.featuresDomainNavEnabled() {
		detail.DomainGroups = relatedDomainGroupsForTarget(snap.domainGroups, pk, nounKinds...)
	}
	return detail
}

func (a *App) buildFeaturesComponentDetail(snap featuresSnapshot, fk featureKey, itemized bool) (views.FeaturesDetailSpec, bool) {
	key, activeKey := fk.Name, fk.String()
	component, ok := lookupFeaturesComponent(key)
	if !itemized || !ok {
		return views.FeaturesDetailSpec{}, false
	}
	page, _ := lookupFeaturesPageCatalog(component.Page)
	var thoughts []views.FeaturesLinkedItem
	for _, rt := range snap.rawThoughts {
		if a.recordMatchesTarget(rt, "targetComponents", key, nil, false) {
			thoughts = append(thoughts, a.linkedItemFromRecord(rt))
		}
	}
	var domainGroups []views.DomainGroup
	if a.featuresDomainNavEnabled() {
		domainGroups = relatedDomainGroupsForTarget(snap.domainGroups, "", key)
	}
	return views.FeaturesDetailSpec{
		Kind: string(featureKeyComponent), Key: activeKey, Title: component.View.Name, Subtitle: "Component · " + page.Title,
		RawThoughts:   thoughts,
		Props:         featuresComponentPropRows(key),
		ItemizedNouns: a.featuresItemizedNouns(component.Nouns, snap.concepts),
		Views:         featuresViewsWithSuggestions([]views.FeaturesViewRow{component.View}, snap.concepts, key, activeKey),
		DomainGroups:  domainGroups,
		Concepts: a.featuresConceptItems(snap.concepts, func(rec data.Record) bool {
			return featuresConceptTargets(rec, key, activeKey)
		}),
		CanSuggestView: true,
	}, true
}

func (a *App) featuresNounDetailBadges(kind string, isLive bool, implCount, plannedCount int) []ui.Badge {
	var badges []ui.Badge
	cat, _ := lookupFeaturesNounCatalog(kind)
	switch featuresNounStatus(isLive, cat) {
	case NounStatusExisting:
		badges = append(badges, ui.Badge{Text: "existing · needs schema", Tone: "success"})
	case NounStatusPlanned:
		badges = append(badges, ui.Badge{Text: "planned", Tone: "warning"})
	default:
		badges = append(badges, ui.Badge{Text: "live schema", Tone: "success"})
		if label := a.recordSourceLabel(kind); label != "" {
			badges = append(badges, ui.Badge{Text: label, Tone: "info"})
		}
		badges = append(badges, ui.Badge{Text: fmt.Sprintf("%d records", a.schemaCount(kind)), Tone: "muted"})
	}
	badges = append(badges, ui.Badge{Text: fmt.Sprintf("%d verbs", implCount), Tone: "accent"})
	if plannedCount > 0 {
		badges = append(badges, ui.Badge{Text: fmt.Sprintf("%d planned", plannedCount), Tone: "warning"})
	}
	return badges
}

func featuresNounDetailHighlights(cat featuresNounCatalogEntry, sc data.Schema, isLive bool) []string {
	highlights := slices.Clone(cat.Highlights)
	if len(highlights) == 0 && isLive && len(sc.Fields) > 0 {
		names := make([]string, 0, min(len(sc.Fields), 8))
		for i := 0; i < len(sc.Fields) && i < 8; i++ {
			names = append(names, sc.Fields[i].Name)
		}
		highlights = append(highlights, "Schema fields: "+strings.Join(names, ", "))
	}
	return highlights
}

func (a *App) buildFeaturesNounDetail(snap featuresSnapshot, fk featureKey, itemized bool) views.FeaturesDetailSpec {
	kind, activeKey := fk.Name, fk.String()
	sc, isLive := data.Schema{}, false
	if a.Store != nil {
		sc, isLive = a.Store.Registry().Get(kind)
	}
	cat, _ := lookupFeaturesNounCatalog(kind)
	title := cat.Title
	if isLive {
		title = firstNonEmpty(sc.Plural, sc.Title, title)
	}
	summary := cat.Summary
	if summary == "" && isLive {
		summary = fmt.Sprintf("Live registered noun schema %q with %d fields.", sc.Kind, len(sc.Fields))
	}
	impl, plannedVerbs := domainVerbsForNoun(kind, snap.specs, snap.keysByID)
	var linkedGroups, thoughts []views.FeaturesLinkedItem
	for _, g := range snap.featureGroups {
		if a.recordMatchesTarget(g, "targetNouns", kind, cat.Keywords, false) {
			linkedGroups = append(linkedGroups, a.linkedItemFromRecord(g))
		}
	}
	for _, rt := range snap.rawThoughts {
		if a.recordMatchesTarget(rt, "targetNouns", kind, cat.Keywords, false) {
			thoughts = append(thoughts, a.linkedItemFromRecord(rt))
		}
	}
	var props []views.FeaturesPropRow
	if itemized {
		props = featuresNounPropRows(sc, isLive, kind, snap.concepts, true)
	}
	var domainGroups []views.DomainGroup
	if a.featuresDomainNavEnabled() {
		domainGroups = relatedDomainGroupsForTarget(snap.domainGroups, "", kind)
	}
	return views.FeaturesDetailSpec{
		Kind:             string(featureKeyNoun),
		Key:              activeKey,
		Title:            firstNonEmpty(title, views.Label(kind)),
		Subtitle:         "Noun · " + kind,
		Summary:          summary,
		Badges:           a.featuresNounDetailBadges(kind, isLive, len(impl), len(plannedVerbs)),
		Highlights:       featuresNounDetailHighlights(cat, sc, isLive),
		ImplementedVerbs: impl,
		PlannedVerbs:     plannedVerbs,
		LinkedGroups:     linkedGroups,
		RawThoughts:      thoughts,
		Props:            props,
		DomainGroups:     domainGroups,
		Concepts: a.featuresConceptItems(snap.concepts, func(rec data.Record) bool {
			return featuresConceptTargets(rec, kind, activeKey)
		}),
		CanSuggestProp: itemized,
	}
}

func (a *App) buildFeaturesGroupDetail(snap featuresSnapshot, fk featureKey) (views.FeaturesDetailSpec, bool) {
	gid, activeKey := fk.Name, fk.String()
	for _, g := range snap.featureGroups {
		if g.ID != gid {
			continue
		}
		taskSchema := a.schema(data.KindTask)
		var props []views.FeaturesPropRow
		if a.featuresItemizationEnabled() {
			props = featuresRecordPropRows(taskSchema, g)
		}
		var tags []string
		for _, p := range stringListField(g, "targetPages") {
			tags = append(tags, featurePageKey(p).String())
		}
		for _, n := range stringListField(g, "targetNouns") {
			tags = append(tags, featureNounKey(n).String())
		}
		return views.FeaturesDetailSpec{
			Kind:               string(featureKeyGroup),
			Key:                activeKey,
			Title:              views.Title(taskSchema, g),
			Subtitle:           "Organized Feature Group · " + data.RefText(g.Ref()),
			Summary:            firstNonEmpty(strings.TrimSpace(g.Text("description")), "Organized Feature Group tracking acceptance criteria, provenance thoughts, and execution lanes."),
			Badges:             views.StatusBadges(taskSchema, g),
			AcceptanceCriteria: groupAcceptanceCriteria(g),
			TargetTags:         tags,
			LinkedLanes:        a.groupLinkedLanes(g, snap.lanes),
			RawThoughts:        a.groupProvenanceRawThoughts(g),
			Props:              props,
			ItemizedNouns:      a.featuresItemizedNouns(stringListField(g, "targetNouns"), snap.concepts),
			Concepts:           a.featuresGroupConcepts(snap.concepts, g),
		}, true
	}
	return views.FeaturesDetailSpec{}, false
}

func (a *App) buildFeaturesConceptDetail(snap featuresSnapshot, fk featureKey) views.FeaturesDetailSpec {
	kind, activeKey := fk.Name, fk.String()
	var thoughts []views.FeaturesLinkedItem
	for _, rt := range snap.rawThoughts {
		if a.recordMatchesTarget(rt, "targetConcepts", kind, nil, false) {
			thoughts = append(thoughts, a.linkedItemFromRecord(rt))
		}
	}
	var props []views.FeaturesPropRow
	if a.featuresItemizationEnabled() {
		props = append(featuresSchemaPropRows(a.schema(data.KindConcept)), featuresUniversalRecordProps...)
	}
	return views.FeaturesDetailSpec{
		Kind: string(featureKeyConcept), Key: activeKey, Title: views.Label(kind) + " concepts",
		RawThoughts: thoughts,
		Props:       props,
		Concepts: a.featuresConceptItems(snap.concepts, func(rec data.Record) bool {
			return rec.Text(data.FieldConceptKind) == kind
		}),
	}
}

func (a *App) buildFeaturesDetailBody(snap featuresSnapshot, activeKey string) views.FeaturesDetailSpec {
	itemized := a.featuresItemizationEnabled()
	if fk, ok := parseFeatureKey(activeKey); ok {
		switch fk.Kind {
		case featureKeyPage:
			return a.buildFeaturesPageDetail(snap, fk, itemized)
		case featureKeyComponent:
			if detail, found := a.buildFeaturesComponentDetail(snap, fk, itemized); found {
				return detail
			}
		case featureKeyNoun:
			return a.buildFeaturesNounDetail(snap, fk, itemized)
		case featureKeyDomain:
			return a.buildFeaturesDomainDetail(snap, fk)
		case featureKeyGroup:
			if detail, found := a.buildFeaturesGroupDetail(snap, fk); found {
				return detail
			}
		case featureKeyConcept:
			return a.buildFeaturesConceptDetail(snap, fk)
		}
	}
	return views.FeaturesDetailSpec{
		Kind:     string(featureKeyPage),
		Key:      activeKey,
		Title:    "Features",
		Subtitle: "Select an item from the left rail.",
	}
}

func (a *App) featuresSuggestProp(s core.State, _ core.Command) core.StepResult {
	return a.featuresSuggestItem(s, data.ConceptKindProp, "Suggest prop")
}

func (a *App) featuresSuggestView(s core.State, _ core.Command) core.StepResult {
	return a.featuresSuggestItem(s, data.ConceptKindView, "Suggest view")
}

func (a *App) featuresSuggestItem(s core.State, kind, title string) core.StepResult {
	if !a.featuresPageActive() || !a.featuresItemizationEnabled() || s.ActivePage != SpaceFeatures {
		a.say("open Features with itemization enabled to suggest a %s", kind)
		return core.Next(s)
	}
	fk, ok := parseFeatureKey(a.featuresCtrl().activeItemKey())
	if !ok || (kind == data.ConceptKindProp && fk.Kind != featureKeyNoun) ||
		(kind == data.ConceptKindView && fk.Kind != featureKeyPage && fk.Kind != featureKeyComponent) {
		a.say("select a Features target for this %s", kind)
		return core.Next(s)
	}
	return a.create(s, core.Command{ID: views.CmdNew, Args: map[string]any{
		"kind": data.KindConcept, "title": title + " for " + fk.Name,
		"fields": []string{"title", "summary", "body"},
		"defaults": map[string]any{
			data.FieldConceptKind:       kind,
			data.FieldConceptTargetKind: fk.Name,
			data.FieldConceptStatus:     data.ConceptStatusProposed,
		},
	}})
}

func (a *App) featuresSuggestConcept(s core.State, _ core.Command) core.StepResult {
	if !a.featuresPageActive() {
		a.say("Features is inactive")
		return core.Next(s)
	}
	defaults := map[string]any{}
	if s.ActivePage == SpaceFeatures {
		if fk, ok := parseFeatureKey(a.featuresCtrl().activeItemKey()); ok {
			switch fk.Kind {
			case featureKeyPage, featureKeyNoun:
				defaults[data.FieldConceptKind] = string(fk.Kind)
				defaults[data.FieldConceptTargetKind] = fk.Name
			case featureKeyComponent:
				defaults[data.FieldConceptKind] = data.ConceptKindView
				defaults[data.FieldConceptTargetKind] = fk.Name
			case featureKeyGroup, featureKeyDomain:
				defaults[data.FieldConceptTargetKind] = fk.Name
			case featureKeyConcept:
				defaults[data.FieldConceptKind] = fk.Name
			}
		}
	}
	return a.create(s, core.Command{ID: views.CmdNew, Args: map[string]any{
		"kind": data.KindConcept, "title": "Track concept", "defaults": defaults,
		"fields": []string{"title", data.FieldConceptKind, data.FieldConceptTargetKind, data.FieldConceptStatus, "summary", "body"},
	}})
}

// resolveFeaturesNavSelection syncs the nav tree with the current catalog and
// returns the active item: the tree's selected item row (live preview), or the
// last active item while a group row is selected.
func (a *App) resolveFeaturesNavSelection(snap featuresSnapshot) (string, []views.FeaturesNavGroup) {
	fc := a.featuresCtrl()
	tm := fc.navModel()
	adopt := fc.navAdoptActive || len(tm.Nodes) == 0
	fc.navAdoptActive = false
	activeKey := fc.activeItemKey()
	if k, ok := featuresNavItemKey(tm.SelectedID); ok && !adopt {
		activeKey = k
	}
	navGroups, validKeys := a.buildFeaturesNav(snap, activeKey)
	if !validKeys[activeKey] {
		activeKey = firstValidFeaturesNavKey(navGroups, validKeys)
		navGroups, _ = a.buildFeaturesNav(snap, activeKey)
	}
	fc.activeKey = activeKey
	tm.ScrollOff, tm.PageSize = a.viewportConfigFor(views.FeaturesNavTreeID), a.treeViewportHeight(views.FeaturesNavTreeID)
	tm.SetNodes(views.FeaturesNavTreeNodes(navGroups, activeKey))
	if adopt {
		tm.Reveal(views.FeaturesNavPrefix + activeKey)
	}
	return activeKey, navGroups
}

// featuresNavItemKey returns the item key of a nav tree row id; group rows and
// foreign ids report false.
func featuresNavItemKey(rowID string) (string, bool) {
	if strings.HasPrefix(rowID, views.FeaturesGroupPrefix) {
		return "", false
	}
	k, ok := strings.CutPrefix(rowID, views.FeaturesNavPrefix)
	return k, ok && k != ""
}

func firstValidFeaturesNavKey(navGroups []views.FeaturesNavGroup, validKeys map[string]bool) string {
	if def := featurePageKey(SpacePanes).String(); validKeys[def] {
		return def
	}
	for _, g := range navGroups {
		if len(g.Items) > 0 {
			return g.Items[0].Key
		}
	}
	return featurePageKey(SpacePanes).String()
}

// featuresSpace projects the complete self-hosted Features page view tree.
func (a *App) featuresSpace(_ core.State) ui.ViewNode {
	_, repoPath := a.detectMatomeruCheckout()
	fc := a.featuresCtrl()
	snap := a.collectFeaturesSnapshot()

	activeKey, navGroups := a.resolveFeaturesNavSelection(snap)
	a.registerTreeFilterable(views.FeaturesNavFilterID, fc.navModel())

	docked := a.featuresCaptureDockedEnabled()
	outlineOn := !docked && a.featuresOutlineEnabled()
	var captureNode ui.ViewNode
	if docked {
		captureNode = a.featuresCaptureNode(snap.wishlistRoot)
	}
	detail := a.buildFeaturesDetail(snap, activeKey)
	if outlineOn {
		detail.OutlineNode = a.featuresOutlineNode(snap, activeKey, detail)
	}

	return views.FeaturesPageView(views.FeaturesPageSpec{
		RepoPath:        repoPath,
		ActiveKey:       activeKey,
		NavRatio:        0.24,
		NavGroups:       navGroups,
		NavTree:         fc.navModel(),
		Detail:          detail,
		CaptureNode:     captureNode,
		ShowCapture:     docked,
		CaptureExpanded: docked && fc.captureExpanded,
		Facts: map[string]any{
			"featuresPageActive":    true,
			"featuresActiveKey":     activeKey,
			"captureExpanded":       docked && fc.captureExpanded,
			"featuresCaptureDocked": docked,
			"featuresOutline":       outlineOn,
		},
	})
}
