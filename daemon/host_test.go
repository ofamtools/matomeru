package daemon

import (
	"path/filepath"
	"testing"
	"time"
)

// A daemon call that fails is not a vanished pane: SnapshotErr reports the
// error and keeps the cached frame, Snapshot and ExitStatus serve that frame,
// and only the daemon's own "no such pane" answer drops it. Resize never
// drops the cached frame either.
func TestHostAdapterTransientSnapshotErrorPreservesCacheAndDoesNotVanish(t *testing.T) {
	_, client := startTestServer(t, Config{})
	host := NewHostAdapter(client)
	host.MinInterval = time.Hour
	t.Cleanup(host.CloseAll)
	if err := host.Open("p1", "exec cat", "", 80, 24); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, ok, err := host.SnapshotErr("p1"); !ok || err != nil {
		t.Fatalf("SnapshotErr of a live pane = ok %v err %v", ok, err)
	}

	// Not subscribed: Resize leaves the frame in place, stale.
	if err := host.Resize("p1", 90, 30); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if c, ok := host.cached("p1"); !ok || host.fresh(c) {
		t.Fatalf("after Resize: cached=%v fresh=%v, want a stale entry kept", ok, ok && host.fresh(c))
	}

	// The daemon stops answering.
	dead := NewClient(filepath.Join(t.TempDir(), "gone.sock"))
	dead.Timeout = 200 * time.Millisecond
	host.client = dead
	if _, ok, err := host.SnapshotErr("p1"); ok || err == nil {
		t.Fatalf("SnapshotErr with the daemon unreachable = ok %v err %v, want an error", ok, err)
	}
	if _, ok := host.cached("p1"); !ok {
		t.Fatal("a failed daemon call dropped the cached frame")
	}
	if f, ok := host.Snapshot("p1"); !ok || f.ID != "p1" {
		t.Fatalf("Snapshot with the daemon unreachable = %q ok %v, want the cached frame", f.ID, ok)
	}
	if exited, _, ok := host.ExitStatus("p1"); !ok || exited {
		t.Fatalf("ExitStatus with the daemon unreachable = exited %v ok %v, want the cached state", exited, ok)
	}
	if _, _, _, err := host.ExitStatusErr("p1"); err == nil {
		t.Fatal("ExitStatusErr with the daemon unreachable reported no error")
	}
	if _, ok, err := host.SnapshotErr("never-seen"); ok || err == nil {
		t.Fatalf("SnapshotErr of an uncached pane with the daemon unreachable = ok %v err %v", ok, err)
	}

	// The daemon answers again: fresh frames, at the resized size.
	host.client = client
	if f, ok, err := host.SnapshotErr("p1"); !ok || err != nil || f.Cols != 90 || f.Rows != 30 {
		t.Fatalf("SnapshotErr after recovery = %dx%d ok %v err %v, want 90x30", f.Cols, f.Rows, ok, err)
	}

	// Subscribed: Resize keeps the cached frame, at the new size.
	host.Changes()
	for end := time.Now().Add(3 * time.Second); !host.subConnected.Load(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("subscribe stream did not connect")
		}
	}
	if _, ok := host.Snapshot("p1"); !ok {
		t.Fatal("Snapshot while subscribed lost the pane")
	}
	if err := host.Resize("p1", 100, 40); err != nil {
		t.Fatalf("Resize while subscribed: %v", err)
	}
	if c, ok := host.cached("p1"); !ok || c.frame.Cols != 100 || c.frame.Rows != 40 {
		t.Fatalf("Resize while subscribed: cached=%v %dx%d, want the frame kept at 100x40", ok, c.frame.Cols, c.frame.Rows)
	}

	// The daemon's own "no such pane" is the only answer that drops it.
	if err := client.Close(t.Context(), "p1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	host.expire("p1") // as the subscribe stream does on the pane's removal
	if _, ok, err := host.SnapshotErr("p1"); ok || err != nil {
		t.Fatalf("SnapshotErr of a closed pane = ok %v err %v, want not held and no error", ok, err)
	}
	if _, ok := host.cached("p1"); ok {
		t.Fatal("a pane the daemon no longer holds stayed cached")
	}
}
