package daemon

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func TestServiceProbeFollowsAListenerAndStops(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "probe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	svc, _, err := store.Create(data.CreateInput{Kind: data.KindService, Fields: map[string]any{
		"name": "dev server", "port": ln.Addr().(*net.TCPAddr).Port, "serviceStatus": data.ServiceStatusStopped,
	}}, core.Actor{Kind: "user", ID: "owner"})
	if err != nil {
		t.Fatal(err)
	}

	p := newServiceProbe(store)
	p.interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	p.start(ctx, &wg)

	waitStatus := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			rec, err := store.Get(svc.Ref())
			if err != nil {
				t.Fatal(err)
			}
			if rec.Text(data.FieldServiceStatus) == want && rec.Text(data.FieldServiceCheckedAt) != "" {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("serviceStatus = %q, want %q", rec.Text(data.FieldServiceStatus), want)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waitStatus(data.ServiceStatusRunning)
	ln.Close()
	waitStatus(data.ServiceStatusStopped)

	cancel()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("probe did not stop when its context was cancelled")
	}
}
