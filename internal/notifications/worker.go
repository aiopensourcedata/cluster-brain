package notifications

import (
	"context"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"time"
)

// Run evaluates the informer cache, never polls the Kubernetes API. Incomplete
// initial inventory or historical watch errors suppress external notifications.
func (s *Service) Run(ctx context.Context, store *cluster.Store) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !s.Config().Enabled {
				continue
			}
			ready, states, warnings := store.SyncStatus()
			if !ready || len(warnings) > 0 {
				continue
			}
			s.Check(ctx, findings.Scan(store.Objects(), states, time.Now()))
		}
	}
}
