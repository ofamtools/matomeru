package daemon

import (
	"context"
	"sync"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// DefaultServiceProbeInterval is how often the daemon checks whether the
// recorded services still answer.
const DefaultServiceProbeInterval = 15 * time.Second

// serviceProbeActor signs the status changes the probe writes.
var serviceProbeActor = core.Actor{Kind: "system", ID: "service.probe", Label: "service liveness probe"}

// serviceProbe keeps each service record's serviceStatus in step with
// whether the service answers (data.CheckServices). With no service records a
// sweep is one empty query.
type serviceProbe struct {
	store    *data.Store
	interval time.Duration
	timeout  time.Duration
}

func newServiceProbe(store *data.Store) *serviceProbe {
	return &serviceProbe{store: store, interval: DefaultServiceProbeInterval, timeout: data.DefaultServiceProbeTimeout}
}

// start sweeps every interval until ctx is cancelled. A probe with no store
// does nothing.
func (p *serviceProbe) start(ctx context.Context, wg *sync.WaitGroup) {
	if p == nil || p.store == nil || p.interval <= 0 {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(p.interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_, _ = data.CheckServices(p.store, "", p.timeout, serviceProbeActor)
			}
		}
	}()
}
