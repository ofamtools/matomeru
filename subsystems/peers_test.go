package subsystems_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

func messageSubjects(set values.RecordSet) []string {
	out := make([]string, 0, set.Len())
	for _, rec := range set.Items() {
		out = append(out, rec.Field("subject").DisplayText())
	}
	return out
}

// TestMessagingOverSQLite runs the messaging subsystem over the records
// subsystem's real SQLite store: messages are message records, an
// acknowledgement is a change set, and a reply keeps thread and lane.
func TestMessagingOverSQLite(t *testing.T) {
	store, proto := openPrototypeStore(t)
	_, lanes, pane := seedPrototypeGraph(t, proto)
	other, err := proto.Records().Create("pane", values.Map{"title": "reviewer"})
	if err != nil {
		t.Fatalf("create pane: %v", err)
	}
	worker, reviewer, lane := pane.Ref().ID, other.Ref().ID, lanes[0].Ref()
	m := proto.Messaging()

	first, err := m.Send(worker, reviewer, "review_request", "Diff is ready\nsha abc123", lane)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, err := m.Send(worker, reviewer, "note", "fyi", values.Ref{}); err != nil {
		t.Fatalf("Send note: %v", err)
	}
	if _, err := m.Send(reviewer, worker, "", "kind left to the noun", values.Ref{}); err != nil {
		t.Fatalf("Send default kind: %v", err)
	}
	if _, err := m.Send(worker, reviewer, "shout", "x", values.Ref{}); err == nil || !strings.Contains(err.Error(), "review_request") {
		t.Errorf("a kind outside the noun's enum = %v", err)
	}
	// Recorded first: an unknown pane is kept as a plain reference.
	if _, err := m.Send("", "ghost-pane", "note", "to nobody yet", values.Ref{}); err != nil {
		t.Errorf("Send to an unknown pane: %v", err)
	}

	stored, err := proto.Records().Load(first.Ref())
	if err != nil {
		t.Fatalf("load message: %v", err)
	}
	if to, _ := stored.Field("toPane").AsRef(); to.ID != reviewer {
		t.Errorf("toPane = %v", stored.Field("toPane").Value)
	}
	if got, _ := stored.Field("lane").AsRef(); got != lane {
		t.Errorf("lane = %v, want %v", stored.Field("lane").Value, lane)
	}
	if stored.Field("subject").DisplayText() != "Diff is ready" || stored.Field("msgKind").DisplayText() != "review_request" {
		t.Errorf("stored = %v", stored.Raw())
	}

	inbox, err := m.Inbox(reviewer, true)
	if err != nil || !slices.Equal(messageSubjects(inbox), []string{"Diff is ready", "fyi"}) {
		t.Fatalf("reviewer inbox = %v %v", messageSubjects(inbox), err)
	}
	if mine, _ := m.Inbox(worker, true); mine.Len() != 1 || mine.Items()[0].Field("msgKind").DisplayText() != "note" {
		t.Errorf("worker inbox = %v", messageSubjects(mine))
	}

	revBefore := proto.Records().Reader().Rev()
	res, err := m.Ack(first.Ref().ID)
	if err != nil {
		t.Fatalf("Ack: %v", err)
	}
	if res.Record().Field("readAt").IsZero() || res.Rev() <= revBefore {
		t.Errorf("ack readAt=%q rev %d (was %d)", res.Record().Field("readAt").DisplayText(), res.Rev(), revBefore)
	}
	if unread, _ := m.Inbox(reviewer, true); !slices.Equal(messageSubjects(unread), []string{"fyi"}) {
		t.Errorf("unread after ack = %v", messageSubjects(unread))
	}
	if all, _ := m.Inbox(reviewer, false); all.Len() != 2 {
		t.Errorf("all after ack = %v", messageSubjects(all))
	}
	// The ack is one change set of the store.
	if n, err := store.LatestChangeSetNumber(); err != nil || n != res.Rev() {
		t.Errorf("store rev = %d %v, ack rev %d", n, err, res.Rev())
	}

	reply, err := m.Reply(first.Ref().ID, reviewer, "Approved")
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if to, _ := reply.Field("toPane").AsRef(); to.ID != worker {
		t.Errorf("reply goes to %v, want the original sender", reply.Field("toPane").Value)
	}
	if got, _ := reply.Field("lane").AsRef(); got != lane {
		t.Errorf("reply lane = %v", reply.Field("lane").Value)
	}
	if reply.Field("thread").DisplayText() != first.Ref().ID || reply.Field("subject").DisplayText() != "Re: Diff is ready" {
		t.Errorf("reply = %v", reply.Raw())
	}
	thread, err := m.Thread(reply.Ref().ID)
	if err != nil || !slices.Equal(messageSubjects(thread), []string{"Diff is ready", "Re: Diff is ready"}) {
		t.Errorf("thread = %v %v", messageSubjects(thread), err)
	}
}

// TestPeerPagesOpenFromJSON proves the mailbox and files pages are JSON
// configs that open and paint through the same pipeline as every page: the
// inbox lists message records, and files lists the filesystem root, read
// as records of the file noun.
func TestPeerPagesOpenFromJSON(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("# notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	filesystem.Register("", filesystem.New(root))
	t.Cleanup(func() { filesystem.Remove(filesystem.DefaultKey) })

	names, err := fs.Glob(ui.PageFiles(), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	proto, _ := openConfiguredPrototype(t, "")
	if _, err := proto.Messaging().Send("a", "b", "note", "Hello mailbox", values.Ref{}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := map[string][]string{"inbox": {"Hello mailbox"}, "files": {"src", "notes.md"}}
	for id, rows := range want {
		if !slices.Contains(names, id+".json") {
			t.Errorf("no built-in page file %s.json", id)
		}
		rec := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: id})
		regions, _ := rec.Raw()["regions"].([]any)
		page, err := proto.UI().Open(values.Route{View: id})
		if err != nil {
			t.Fatalf("open %s: %v", id, err)
		}
		if len(page.Regions()) != len(regions) || len(regions) != 2 {
			t.Errorf("%s: %d regions, page record has %d", id, len(page.Regions()), len(regions))
		}
		if len(page.Warnings()) > 0 {
			t.Errorf("%s: warnings %v", id, page.Warnings())
		}
		frame, err := proto.Rendering().Paint(proto.UI().Project(proto.UI().Mount(page)), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}})
		if err != nil {
			t.Fatalf("%s: paint: %v", id, err)
		}
		text := strings.Join(frame.Lines(), "\n")
		for _, row := range rows {
			if !strings.Contains(text, row) {
				t.Errorf("%s: frame has no %q:\n%s", id, row, text)
			}
		}
	}
	if proto.Filesystem().Root() == "" {
		t.Error("the prototype has no filesystem root")
	}
}
