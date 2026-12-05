package app

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

// database.open.store runs database open on the store the app runs on,
// from any page, with no path typed: a catalog row, no Go.
func TestDatabaseOpenStoreOpensTheOwnStore(t *testing.T) {
	a, d := demoLegacy(t)
	d.Send(core.CommandEvent{Command: core.Command{ID: "database.open.store", Source: "test", Actor: User}})
	if !lastRunHas(t, a, "database open "+a.Store.DBPath()) {
		t.Fatalf("no run opens the store %q: %v (status %q)", a.Store.DBPath(), shellRuns(t, a), a.Status())
	}
}
