package lanecapacity

import (
	"context"
	"sync"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// Bound independent Git observations; folding remains in registry order so
// worker scheduling cannot change JSON or which registered name owns a pool.
const poolObservers = 4

type poolObservation struct {
	primary string
	benches []workbench.State
	err     error
}

func observePools(ctx context.Context, configs []registry.ProjectConfig, probe func(context.Context, string) poolObservation) []poolObservation {
	out := make([]poolObservation, len(configs))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for n := 0; n < poolObservers; n++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				if ctx.Err() == nil {
					out[i] = probe(ctx, configs[i].WorkingDir)
				}
			}
		}()
	}
	for i, cfg := range configs {
		if !workbenchlane.IsTagged(cfg.Tags) {
			jobs <- i
		}
	}
	close(jobs)
	workers.Wait()
	return out
}

func probePool(ctx context.Context, dir string) poolObservation {
	primary, err := workbench.PrimaryDirContext(ctx, dir)
	if err != nil {
		return poolObservation{}
	} // document folders have no Git pool
	benches, err := workbench.List(primary)
	return poolObservation{primary: primary, benches: benches, err: err}
}
