package main

import (
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/records"
)

func TestSmokeWalksAllPagesAndPalette(t *testing.T) {
	dir := t.TempDir()
	filesystem.Register(filesystem.DefaultKey, filesystem.New(dir))
	t.Cleanup(func() { filesystem.Remove(filesystem.DefaultKey) })

	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := runSmoke(m); err != nil {
		t.Fatalf("runSmoke: %v", err)
	}
}
