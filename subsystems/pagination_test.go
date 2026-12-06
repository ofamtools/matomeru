package subsystems_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/values"
)

const (
	bigKind  = "context"
	bigCount = 10000
)

// bulkContextSQL copies the one context record the store's own Create
// wrote into 9,999 more rows, each with its own id, title and creation
// time, in a single statement: 10,000 Creates take minutes under the race
// detector, and the gate is about reading, not writing.
const bulkContextSQL = `
INSERT INTO records (kind, id, fields, read_only, archive_status, star_status, change_set, created_at, updated_at)
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
SELECT kind, id || '-' || i, json_set(fields, '$.title', printf('ctx %05d', i)),
       read_only, archive_status, star_status, change_set, created_at + i, updated_at
FROM records, n WHERE kind = ?`

// seedPagination stores 10,000 context records beside a few tasks and notes
// in a real SQLite store.
func seedPagination(t *testing.T) *subsystems.Prototype {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mtm.db")
	store, err := data.Open(path)
	if err != nil {
		t.Fatalf("data.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil)
	if _, err := proto.Records().Create(bigKind, values.Map{"title": "ctx 00000", "value": "https://example.test/"}); err != nil {
		t.Fatalf("create context: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer db.Close()
	if _, err := db.Exec(bulkContextSQL, bigCount-1, bigKind); err != nil {
		t.Fatalf("bulk insert: %v", err)
	}
	for i := range 3 {
		if _, err := proto.Records().Create("task", values.Map{"title": fmt.Sprintf("task %d", i)}); err != nil {
			t.Fatalf("create task %d: %v", i, err)
		}
	}
	for i := range 7 {
		if _, err := proto.Records().Create("note", values.Map{"title": fmt.Sprintf("note %d", i)}); err != nil {
			t.Fatalf("create note %d: %v", i, err)
		}
	}
	return proto
}

// fastest runs fn a few times and returns its quickest run, so one slow
// scheduling pause does not fail a time budget.
func fastest(t *testing.T, fn func()) time.Duration {
	t.Helper()
	best := time.Duration(0)
	for i := range 5 {
		start := time.Now()
		fn()
		if d := time.Since(start); i == 0 || d < best {
			best = d
		}
	}
	return best
}

// wantPage checks the page a RecordSet holds.
func wantPage(t *testing.T, label string, set values.RecordSet, number, size, length, pages int) {
	t.Helper()
	if !set.IsPaged() || set.PageNumber() != number || set.PageSize() != size || set.Len() != length ||
		set.TotalItems() != bigCount || set.TotalPages() != pages {
		t.Errorf("%s: paged=%v page=%d size=%d len=%d total=%d pages=%d; want page=%d size=%d len=%d total=%d pages=%d",
			label, set.IsPaged(), set.PageNumber(), set.PageSize(), set.Len(), set.TotalItems(), set.TotalPages(),
			number, size, length, bigCount, pages)
	}
}

// TestNoUnboundedUIQueries is the pagination gate: over 10,000 records, a
// query answers one page cut in SQLite, every way of turning a page asks
// for just that page, and the explorer never loads a noun's records while
// the cursor moves nor builds a row that is not on screen.
func TestNoUnboundedUIQueries(t *testing.T) {
	proto := seedPagination(t)

	t.Run("a query with no Page is unpaged", func(t *testing.T) {
		set, err := proto.Records().Query(values.QuerySpec{Kind: bigKind})
		if err != nil {
			t.Fatal(err)
		}
		if _, has := set.Pagination(); has || set.IsPaged() || set.Len() != bigCount || set.TotalItems() != bigCount ||
			set.DefaultPageSize() != values.DefaultPageSize || set.HasNext() || set.HasPrev() {
			t.Fatalf("unpaged: paged=%v len=%d total=%d", set.IsPaged(), set.Len(), set.TotalItems())
		}
		first, err := set.Page(1)
		if err != nil {
			t.Fatal(err)
		}
		wantPage(t, "Page(1) of unpaged", first, 1, 50, 50, 200)
		// A Limit with no Page cuts the unpaged result, as before.
		set, err = proto.Records().Query(values.QuerySpec{Kind: bigKind, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if set.IsPaged() || set.Len() != 10 {
			t.Errorf("limit 10: paged=%v len=%d", set.IsPaged(), set.Len())
		}
	})

	t.Run("a Page is cut in SQLite", func(t *testing.T) {
		var set values.RecordSet
		var err error
		took := fastest(t, func() { set, err = proto.Records().Query(values.QuerySpec{Kind: bigKind, Page: &values.Pagination{}}) })
		if err != nil {
			t.Fatal(err)
		}
		wantPage(t, "default page", set, 1, 50, 50, 200)
		pager, has := set.Pagination()
		if !has || pager.PageNumber() != 1 || pager.MaxSize() != 50 || pager.ItemCount() != 50 || pager.TotalItems() != bigCount ||
			pager.TotalPages() != 200 || pager.DefaultSize() != 50 || pager.Offset() != 0 || !pager.HasNext() || pager.HasPrev() {
			t.Errorf("Pagination() = page %d of %d, %d/%d items, %v", pager.PageNumber(), pager.TotalPages(), pager.ItemCount(), pager.MaxSize(), has)
		}
		// The pager's DataPage is the same page, over the same rows.
		page := pager.Page()
		if page.Number() != 1 || page.MaxSize() != 50 || page.ItemCount() != 50 || page.Records() == nil || page.Records() != pager.Records() {
			t.Errorf("Page() = number %d, max %d, items %d", page.Number(), page.MaxSize(), page.ItemCount())
		}
		if got, _ := page.Records().First(); got.Title() != "ctx 00000" || page.Records().Len() != set.Len() {
			t.Errorf("Page().Records() is not the set: %d rows from %q", page.Records().Len(), got.Title())
		}
		if set.DefaultPageSize() != 50 || !set.HasNext() || set.HasPrev() {
			t.Errorf("default page: defaultPageSize=%d hasNext=%v hasPrev=%v", set.DefaultPageSize(), set.HasNext(), set.HasPrev())
		}
		if took > queryBudget {
			t.Errorf("default page took %v, over %v: the page is not cut in SQLite", took, queryBudget)
		}
	})

	t.Run("a Page names its number and size", func(t *testing.T) {
		set, err := proto.Records().Query(values.QuerySpec{Kind: bigKind, Page: values.NewPagination(4, 25)})
		if err != nil {
			t.Fatal(err)
		}
		wantPage(t, "page 4 of 25", set, 4, 25, 25, 400)
		if first, _ := set.First(); first.Title() != "ctx 00075" {
			t.Errorf("page 4 of 25 starts at %q, want ctx 00075", first.Title())
		}
		set, err = proto.Records().Query(values.QuerySpec{Kind: bigKind, Page: values.NewPagination(0, 25)})
		if err != nil {
			t.Fatal(err)
		}
		wantPage(t, "size 25", set, 1, 25, 25, 400)
		set, err = proto.Records().Query(values.QuerySpec{Kind: bigKind, Page: values.NewPagination(4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		wantPage(t, "page 4", set, 4, 50, 50, 200)
		// Sorting and filtering in Go still answer one page of the true total.
		set, err = proto.Records().Query(values.QuerySpec{Kind: bigKind, SortBy: "title", Desc: true, Page: values.NewPagination(2, 10)})
		if err != nil {
			t.Fatal(err)
		}
		wantPage(t, "sorted", set, 2, 10, 10, 1000)
		if first, _ := set.First(); first.Title() != "ctx 09989" {
			t.Errorf("sorted page 2 starts at %q, want ctx 09989", first.Title())
		}
	})

	t.Run("the last page holds fewer than its size", func(t *testing.T) {
		set, err := proto.Records().Query(values.QuerySpec{Kind: bigKind, Page: values.NewPagination(334, 30)})
		if err != nil {
			t.Fatal(err)
		}
		pager, _ := set.Pagination()
		if pager.TotalPages() != 334 || pager.MaxSize() != 30 || pager.ItemCount() != 10 || pager.Offset() != 9990 || pager.HasNext() || !pager.HasPrev() {
			t.Errorf("last page: pages=%d max=%d items=%d offset=%d", pager.TotalPages(), pager.MaxSize(), pager.ItemCount(), pager.Offset())
		}
		if page := pager.Page(); page.Number() != 334 || page.MaxSize() != 30 || page.ItemCount() != 10 {
			t.Errorf("last DataPage: number=%d max=%d items=%d", page.Number(), page.MaxSize(), page.ItemCount())
		}
		// A request is page 1 of the default size until told otherwise.
		if zero := (values.Pagination{}); zero.PageNumber() != 1 || zero.MaxSize() != values.DefaultPageSize || zero.TotalPages() != 0 || zero.Records() != nil {
			t.Errorf("zero Pagination = page %d, max %d", zero.PageNumber(), zero.MaxSize())
		}
	})

	t.Run("Page turns any record set", func(t *testing.T) {
		paged, err := proto.Records().Query(values.QuerySpec{Kind: bigKind, Page: &values.Pagination{}})
		if err != nil {
			t.Fatal(err)
		}
		unpaged, err := proto.Records().Query(values.QuerySpec{Kind: bigKind})
		if err != nil {
			t.Fatal(err)
		}
		memory := values.NewRecordSet(unpaged.Items(), nil)
		for label, set := range map[string]values.RecordSet{"paged": paged, "unpaged": unpaged, "in memory": memory} {
			seven, err := set.Page(7)
			if err != nil {
				t.Fatalf("%s Page(7): %v", label, err)
			}
			wantPage(t, label+" Page(7)", seven, 7, 50, 50, 200)
			if first, _ := seven.First(); first.Title() != "ctx 00300" {
				t.Errorf("%s Page(7) starts at %q, want ctx 00300", label, first.Title())
			}
			sized, err := set.Page(7, 20)
			if err != nil {
				t.Fatalf("%s Page(7, 20): %v", label, err)
			}
			wantPage(t, label+" Page(7, 20)", sized, 7, 20, 20, 500)
			if first, _ := sized.First(); first.Title() != "ctx 00120" {
				t.Errorf("%s Page(7, 20) starts at %q, want ctx 00120", label, first.Title())
			}
			// The page size sticks to the pages turned from it.
			next, err := sized.NextPage()
			if err != nil {
				t.Fatalf("%s NextPage: %v", label, err)
			}
			wantPage(t, label+" NextPage", next, 8, 20, 20, 500)
			prev, err := next.PrevPage()
			if err != nil {
				t.Fatalf("%s PrevPage: %v", label, err)
			}
			wantPage(t, label+" PrevPage", prev, 7, 20, 20, 500)
			first, err := sized.FirstPage()
			if err != nil {
				t.Fatalf("%s FirstPage: %v", label, err)
			}
			wantPage(t, label+" FirstPage", first, 1, 20, 20, 500)
			if _, err := first.PrevPage(); err == nil {
				t.Errorf("%s: PrevPage on page 1 gave no error", label)
			}
			last, err := sized.LastPage()
			if err != nil {
				t.Fatalf("%s LastPage: %v", label, err)
			}
			wantPage(t, label+" LastPage", last, 500, 20, 20, 500)
			if _, err := last.NextPage(); err == nil {
				t.Errorf("%s: NextPage on the last page gave no error", label)
			}
			if _, err := set.Page(0); err == nil {
				t.Errorf("%s: Page(0) gave no error", label)
			}
		}
	})

	t.Run("the registry pages in SQLite", func(t *testing.T) {
		var page values.PagedSet
		var err error
		took := fastest(t, func() { page, err = proto.Registry().PageForKind(bigKind, 25) })
		if err != nil {
			t.Fatal(err)
		}
		if pager := page.Pagination(); !page.IsPaged() || len(page.Items()) != 25 || page.TotalPages() != 400 ||
			pager.PageNumber() != 1 || pager.MaxSize() != 25 || pager.TotalItems() != bigCount {
			t.Errorf("PageForKind: len=%d total=%d pages=%d", len(page.Items()), page.TotalItems(), page.TotalPages())
		}
		if took > queryBudget {
			t.Errorf("PageForKind took %v, over %v: it reads more than one page", took, queryBudget)
		}
		var third values.PagedSet
		took = fastest(t, func() { third, err = page.Page(3, 40) })
		if err != nil {
			t.Fatal(err)
		}
		if third.PageNumber() != 3 || third.PageSize() != 40 || len(third.Items()) != 40 || third.TotalPages() != 250 {
			t.Errorf("Page(3, 40): page=%d size=%d len=%d pages=%d", third.PageNumber(), third.PageSize(), len(third.Items()), third.TotalPages())
		}
		if got := third.Items()[0].Title(); got != "ctx 00080" {
			t.Errorf("Page(3, 40) starts at %q, want ctx 00080", got)
		}
		if took > queryBudget {
			t.Errorf("Page(3, 40) took %v, over %v", took, queryBudget)
		}
		for _, kc := range proto.Registry().Counts() {
			if kc.Kind == bigKind && kc.Count != bigCount {
				t.Errorf("Counts: %s = %d", kc.Kind, kc.Count)
			}
		}
	})

	t.Run("the index draws only the viewport", func(t *testing.T) {
		page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": bigKind}})
		if err != nil {
			t.Fatal(err)
		}
		screen := proto.UI().Mount(page)
		target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}
		table := tableNode(t, proto, screen, "index:context/noun.table")
		wantRows(t, table, 20)
		for fact, want := range map[string]any{"paged": true, "pageNumber": 1, "totalPages": 200, "totalItems": bigCount, "hasNext": true, "hasPrev": false} {
			if table.facts[fact] != want {
				t.Errorf("fact %s = %v, want %v", fact, table.facts[fact], want)
			}
		}
		if table.props["subtitle"] != "Page 1/200 · 10,000 total" {
			t.Errorf("subtitle = %v", table.props["subtitle"])
		}
		// list.prevPage is not offered on page 1; "]" turns the page.
		if proto.Actions().Evaluate(values.KeyEvent{Key: "[", Text: "["}, screen).Ready() {
			t.Error("list.prevPage is offered on page 1")
		}
		screen, frame, _, err := proto.Step(screen, values.KeyEvent{Key: "]", Text: "]"}, target)
		if err != nil {
			t.Fatal(err)
		}
		region, _ := screen.Top().Page().FocusedRegion()
		if set := region.Nav().Items(); set.PageNumber() != 2 || set.Len() != 50 {
			t.Errorf("after ]: page=%d len=%d", set.PageNumber(), set.Len())
		}
		if !strings.Contains(frame.String(), "ctx 00050") || !strings.Contains(frame.String(), "Page 2/200") {
			t.Errorf("page 2 is not drawn:\n%s", frame.String())
		}
	})

	t.Run("the explorer preview is debounced", func(t *testing.T) {
		page, err := proto.UI().Open(values.Route{View: "explorer", Params: values.Map{"kinds": []string{"task", bigKind, "note"}}})
		if err != nil {
			t.Fatal(err)
		}
		screen := proto.UI().Mount(page)
		target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}
		const previewID = "explorer/preview"

		// Rapid moves: j onto context, j onto note, k back onto context.
		var tokens []uint64
		var frame values.Frame
		for _, key := range []string{"j", "j", "k"} {
			var fx []values.Effect
			start := time.Now()
			screen, frame, fx, err = proto.Step(screen, values.KeyEvent{Key: key, Text: key}, target)
			took := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			if took > moveBudget {
				t.Errorf("%s took %v, over %v: the move reads records", key, took, moveBudget)
			}
			var settles []values.Effect
			for _, e := range fx {
				if e.Kind == values.EffectPreviewSettle {
					settles = append(settles, e)
				}
			}
			if len(settles) != 1 || settles[0].NodeID != previewID || settles[0].Delay != 100*time.Millisecond {
				t.Fatalf("%s: previewSettle effects = %+v", key, settles)
			}
			tokens = append(tokens, settles[0].Token)
		}
		if !(tokens[0] < tokens[1] && tokens[1] < tokens[2]) {
			t.Errorf("tokens are not monotonic: %v", tokens)
		}
		pendingOn := func(kind string) {
			t.Helper()
			region, _ := screen.Top().Page().RegionByID(previewID)
			got, count, _, ok := region.PendingPreview()
			if !ok || got != kind || region.Nav().Items().Len() != 0 {
				t.Fatalf("preview pending = %q (%d) %v with %d rows loaded; want %q pending and nothing loaded", got, count, ok, region.Nav().Items().Len(), kind)
			}
		}
		pendingOn(bigKind)
		if !strings.Contains(frame.String(), "Loading context (10,000 records)...") {
			t.Fatalf("no loading line:\n%s", frame.String())
		}

		// Stale settles (an old token; another noun) are dropped unread.
		for _, stale := range []values.SettleEvent{
			{RegionID: previewID, Kind: bigKind, Token: tokens[0]},
			{RegionID: previewID, Kind: "note", Token: tokens[1]},
		} {
			if screen, _, _, err = proto.Step(screen, stale, target); err != nil {
				t.Fatal(err)
			}
			pendingOn(bigKind)
		}

		// The matching settle loads page 1 alone, and only the viewport is built.
		screen, frame, _, err = proto.Step(screen, values.SettleEvent{RegionID: previewID, Kind: bigKind, Token: tokens[2]}, target)
		if err != nil {
			t.Fatal(err)
		}
		region, _ := screen.Top().Page().RegionByID(previewID)
		set := region.Nav().Items()
		if _, _, _, pending := region.PendingPreview(); pending || set.Len() == 0 || set.Len() > 50 || set.TotalItems() != bigCount {
			t.Fatalf("settled preview: pending=%v len=%d total=%d", pending, set.Len(), set.TotalItems())
		}
		table := tableNode(t, proto, screen, previewID)
		wantRows(t, table, region.Nav().Window().Height)
		if !strings.Contains(frame.String(), "Page 1/200 · 10,000 total") || strings.Contains(frame.String(), "Loading") {
			t.Errorf("settled preview is not drawn:\n%s", frame.String())
		}

		// Away and back: the warm page shows at once, with no new effect.
		if screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target); err != nil {
			t.Fatal(err)
		}
		pendingOn("note")
		var fx []values.Effect
		screen, frame, fx, err = proto.Step(screen, values.KeyEvent{Key: "k", Text: "k"}, target)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range fx {
			if e.Kind == values.EffectPreviewSettle {
				t.Errorf("a cached preview asked to settle again: %+v", e)
			}
		}
		region, _ = screen.Top().Page().RegionByID(previewID)
		if region.PreviewKind() != bigKind || !strings.Contains(frame.String(), "Page 1/200 · 10,000 total") {
			t.Errorf("cached preview (%q) is not drawn:\n%s", region.PreviewKind(), frame.String())
		}

		// Enter opens the noun's paged index.
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "enter"}, target)
		if err != nil {
			t.Fatal(err)
		}
		if key := screen.ActiveRoute().Key(); key != "index:context" {
			t.Fatalf("enter opened %q, want index:context", key)
		}
		region, _ = screen.Top().Page().FocusedRegion()
		wantPage(t, "opened index", region.Nav().Items(), 1, 50, 50, 200)
	})
}

// tableView is what a projected table node carries.
type tableView struct {
	id    string
	facts map[string]any
	props map[string]any
}

// tableNode projects screen and returns the table drawn inside regionID.
func tableNode(t *testing.T, proto *subsystems.Prototype, screen values.Screen, regionID string) tableView {
	t.Helper()
	for _, n := range proto.UI().Project(screen).Nodes() {
		if n.Kind == "table" && strings.HasSuffix(n.ID, regionID+"/view") {
			return tableView{id: n.ID, facts: n.Facts, props: n.Props}
		}
	}
	t.Fatalf("no table in region %s", regionID)
	return tableView{}
}

// wantRows fails when the table built more rows than the viewport shows.
func wantRows(t *testing.T, table tableView, viewport int) {
	t.Helper()
	rows := reflect.ValueOf(table.props["rows"])
	if rows.Kind() != reflect.Slice || rows.Len() == 0 || rows.Len() > viewport {
		t.Errorf("table %s built %v rows for a viewport of %d", table.id, rows, viewport)
	}
}
