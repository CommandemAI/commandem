package lanecapacity

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestPoolObservationsAreConcurrentBoundedAndOrdered(t *testing.T) {
	configs := make([]registry.ProjectConfig, 12)
	for i := range configs {
		configs[i].WorkingDir = fmt.Sprint(i)
	}
	var active, peak atomic.Int32
	release := make(chan struct{})
	reached := make(chan struct{}, 1)
	done := make(chan []poolObservation, 1)
	go func() {
		done <- observePools(context.Background(), configs, func(_ context.Context, dir string) poolObservation {
			n := active.Add(1)
			for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
			}
			if n == poolObservers {
				select {
				case reached <- struct{}{}:
				default:
				}
			}
			<-release
			active.Add(-1)
			return poolObservation{primary: dir}
		})
	}()
	select {
	case <-reached:
	case <-time.After(time.Second):
		close(release)
		<-done
		t.Fatal("independent pool scans are serialized")
	}
	close(release)
	out := <-done
	if peak.Load() > poolObservers {
		t.Fatalf("unbounded scans: %d", peak.Load())
	}
	for i := range out {
		if out[i].primary != fmt.Sprint(i) {
			t.Fatal("scheduling changed registry order")
		}
	}
}
