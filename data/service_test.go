package data

import (
	"net"
	"os"
	"testing"
	"time"
)

func TestCheckServicesFollowsAListener(t *testing.T) {
	s := openTest(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	svc := create(t, s, KindService, map[string]any{"name": "docs dev server", "port": port, "serviceStatus": ServiceStatusStopped})
	bare := create(t, s, KindService, map[string]any{"name": "no port, no pid"})

	res, err := CheckServices(s, "", time.Second, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("checked %d services, want 2: %+v", len(res), res)
	}
	for _, r := range res {
		switch r.ID {
		case svc.ID:
			if !r.Probeable || !r.Changed || r.Status != ServiceStatusRunning {
				t.Fatalf("listening service = %+v", r)
			}
		case bare.ID:
			if r.Probeable || r.Changed || r.Status != ServiceStatusRunning {
				t.Fatalf("unprobeable service = %+v", r)
			}
		}
	}
	got, _ := s.Get(svc.Ref())
	if got.Text(FieldServiceStatus) != ServiceStatusRunning || got.Text(FieldServiceCheckedAt) == "" {
		t.Fatalf("stored after first check: status %q checkedAt %q", got.Text(FieldServiceStatus), got.Text(FieldServiceCheckedAt))
	}
	if b, _ := s.Get(bare.Ref()); b.Text(FieldServiceCheckedAt) != "" {
		t.Fatalf("unprobeable service was stamped: %q", b.Text(FieldServiceCheckedAt))
	}
	firstStamp := got.Text(FieldServiceCheckedAt)

	// Nothing changed: a sweep writes nothing.
	if _, err := CheckServices(s, "", time.Second, owner); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Get(svc.Ref()); again.ChangeSetNumber != got.ChangeSetNumber {
		t.Fatalf("an unchanged sweep wrote change set %d", again.ChangeSetNumber)
	}

	ln.Close()
	time.Sleep(2 * time.Millisecond)
	res, err = CheckServices(s, svc.ID, time.Second, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Status != ServiceStatusStopped || res[0].Previous != ServiceStatusRunning || !res[0].Changed {
		t.Fatalf("after close = %+v", res)
	}
	got, _ = s.Get(svc.Ref())
	if got.Text(FieldServiceStatus) != ServiceStatusStopped || got.Text(FieldServiceCheckedAt) == firstStamp {
		t.Fatalf("stored after close: status %q checkedAt %q (first %q)", got.Text(FieldServiceStatus), got.Text(FieldServiceCheckedAt), firstStamp)
	}
}

func TestProbeServiceLiveness(t *testing.T) {
	if status, ok := ProbeServiceLiveness("", 0, 0, 0); ok || status != "" {
		t.Fatalf("no port, no pid = %q, %v", status, ok)
	}
	if status, ok := ProbeServiceLiveness("", 0, os.Getpid(), 0); !ok || status != ServiceStatusRunning {
		t.Fatalf("own pid = %q, %v", status, ok)
	}
}

func TestCheckServicesKeepsErroredUntilItAnswers(t *testing.T) {
	s := openTest(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	svc := create(t, s, KindService, map[string]any{"name": "crashed", "port": port, "serviceStatus": ServiceStatusErrored})
	res, err := CheckServices(s, "", time.Second, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Changed || res[0].Status != ServiceStatusErrored {
		t.Fatalf("errored and silent = %+v", res)
	}
	if got, _ := s.Get(svc.Ref()); got.Text(FieldServiceStatus) != ServiceStatusErrored {
		t.Fatalf("status = %q", got.Text(FieldServiceStatus))
	}
}

func TestServiceAndRemoteLinkFromTheirRefFields(t *testing.T) {
	s := openTest(t)
	repo := create(t, s, KindRepo, map[string]any{"name": "matomeru", "path": "/src/matomeru"})
	task := create(t, s, KindTask, map[string]any{"title": "Docs"})

	remote := create(t, s, KindRemote, map[string]any{"name": "origin", "url": "git@example.com:o/matomeru.git", "repo": repo.Ref()})
	if got := relatedOne(t, s, remote.Ref(), RelRepo); got.ID != repo.ID {
		t.Fatalf("remote linked repo %s, want %s", got.ID, repo.ID)
	}
	back, err := s.RelatedRecords(repo.Ref(), RelRepo, Incoming)
	if err != nil || len(back) != 1 || back[0].ID != remote.ID {
		t.Fatalf("repo's incoming repo relations = %+v, %v", back, err)
	}

	svc := create(t, s, KindService, map[string]any{"name": "docs", "repo": RefText(repo.Ref()), "task": task.Ref()})
	if got := relatedOne(t, s, svc.Ref(), RelRepo); got.ID != repo.ID {
		t.Fatalf("service linked repo %s, want %s", got.ID, repo.ID)
	}
	if got := relatedOne(t, s, svc.Ref(), KindTask); got.ID != task.ID {
		t.Fatalf("service linked task %s, want %s", got.ID, task.ID)
	}
}
