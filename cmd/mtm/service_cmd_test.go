package main

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

func TestServiceCheckAndRemoteCLI(t *testing.T) {
	c := cli{t: t, db: filepath.Join(t.TempDir(), "mtm.db")}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	svc := decode[record](t, c.json("service", "create", "--title", "docs dev server",
		"--field", fmt.Sprintf("port=%d", port), "--field", "serviceStatus=stopped"))
	if svc.Kind != data.KindService || svc.Fields["name"] != "docs dev server" {
		t.Fatalf("service create = %+v", svc)
	}
	res := decode[[]data.ServiceCheckResult](t, c.json("service", "check"))
	if len(res) != 1 || res[0].Status != data.ServiceStatusRunning || !res[0].Changed || res[0].CheckedAt == "" {
		t.Fatalf("service check = %+v", res)
	}
	ln.Close()
	if out := c.ok("service", "check", svc.ID); !strings.Contains(out, data.ServiceStatusStopped) {
		t.Fatalf("service check table after close:\n%s", out)
	}
	if got := decode[record](t, c.json("service", "get", svc.ID)); got.Fields[data.FieldServiceStatus] != data.ServiceStatusStopped {
		t.Fatalf("stored status = %v", got.Fields[data.FieldServiceStatus])
	}

	repo := decode[record](t, c.json("repo", "create", "--title", "matomeru"))
	remote := decode[record](t, c.json("remote", "create", "--title", "origin", "--field", "repo=repo:"+repo.ID))
	if out := c.json("remote", "related", remote.ID, "--rel", data.RelRepo); !strings.Contains(out, repo.ID) {
		t.Fatalf("remote related = %s", out)
	}
}
