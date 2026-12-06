package main

import (
	"fmt"
	"os"
	"path/filepath"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/values"
)

func main() {
	dir, err := os.MkdirTemp("", "mtm-subsystems-prototype-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	store, err := data.Open(filepath.Join(dir, "mtm.db"))
	if err != nil {
		panic(err)
	}
	defer store.Close()

	proto := subsystems.NewPrototype(store, nil)

	// 1. Seed real SQLite records through RecordsFacade.Create + Record.Relate
	t1, _ := proto.Records.Create("task", values.Map{"title": "Auth token refresh", "workStatus": "active", "priority": "P1"})
	t2, _ := proto.Records.Create("task", values.Map{"title": "Build rendering pipeline", "workStatus": "open", "priority": "P2"})
	l1, _ := proto.Records.Create("lane", values.Map{"title": "Auth refactor lane", "laneStatus": "running"})
	l2, _ := proto.Records.Create("lane", values.Map{"title": "Render adapters lane", "laneStatus": "review"})
	p1, _ := proto.Records.Create("pane", values.Map{"title": "Retooling", "runStatus": "running"})
	_, _ = l1.Relate("track", t1.Ref())
	_, _ = l2.Relate("track", t2.Ref())
	_, _ = l1.Relate("claim", p1.Ref())

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 96, Height: 18}}

	// 2. Open Tasks Index page + Mount Screen (Z=0)
	indexPage, err := proto.UI.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		panic(err)
	}
	screen := proto.UI.Mount(indexPage)
	frame, _ := proto.Rendering.Paint(proto.UI.Project(screen), target)
	fmt.Println("=== FRAME 1: INITIAL INDEX:TASK ===")
	fmt.Println(frame.String())

	// 3. Press 'j' (Motion down -> right detail follows automatically!)
	screen, frame, _, _ = proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
	fmt.Println("\n=== FRAME 2: AFTER 'j' (DETAIL FOLLOWS CURSOR) ===")
	fmt.Println(frame.String())

	// 4. Press '?' (Pushes Binding Help modal at Z=1, trapping focus!)
	screen, frame, _, _ = proto.Step(screen, values.KeyEvent{Key: "?", Text: "?"}, target)
	fmt.Printf("\n=== FRAME 3: AFTER '?' (Z=%d MODAL TRAPPING FOCUS) ===\n", screen.Top().Z)
	fmt.Println(frame.String())

	// 5. Portal: cross from pane -> lane and inspect ResourceDiff
	portal, _ := proto.UI.Open(values.Route{View: "portal"})
	portalScreen := proto.UI.Mount(portal)
	portalScreen, frame, fx, _ := proto.Step(portalScreen, values.KeyEvent{Key: "j", Text: "j"}, target)
	fmt.Printf("\n=== FRAME 4: PORTAL PANE -> LANE (effects=%+v) ===\n", fx)
	fmt.Println(frame.String())

	// 6. Multi-surface output check (HTML & JSON)
	htmlFrame, _ := proto.Rendering.Paint(proto.UI.Project(portalScreen), values.RenderTarget{Surface: values.SurfaceHTML, Size: target.Size})
	jsonFrame, _ := proto.Rendering.Paint(proto.UI.Project(portalScreen), values.RenderTarget{Surface: values.SurfaceJSON, Size: target.Size})
	fmt.Printf("\n=== MULTI-SURFACE SIZES: text=%dB html=%dB json=%dB ===\n", len(frame.Bytes()), len(htmlFrame.Bytes()), len(jsonFrame.Bytes()))
}
