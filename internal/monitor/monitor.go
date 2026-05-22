// Package monitor provides HTTP health checking for deployed services.
// Each project in polaris's registry can optionally declare a
// health_url; this package performs GET requests against those URLs
// and tracks up/down state over time. Results feed into the status
// view (project.MonitorInfo) and the attention policy (rules.Bucket).
package monitor

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"golang.org/x/sync/errgroup"
)

// Status is the outcome of a single health check.
type Status string

const (
	StatusUp      Status = "up"
	StatusDown    Status = "down"
	StatusUnknown Status = "unknown"
)

// CheckResult is the outcome of one HTTP health check against a
// project's health_url.
type CheckResult struct {
	Project    string        `json:"project"`
	URL        string        `json:"url"`
	Status     Status        `json:"status"`
	StatusCode int           `json:"status_code,omitempty"`
	Latency    time.Duration `json:"latency_ms"`
	Error      string        `json:"error,omitempty"`
	CheckedAt  time.Time     `json:"checked_at"`
}

// ProjectMonitor pairs a project name with its health URL for use
// with CheckAll.
type ProjectMonitor struct {
	Name      string
	HealthURL string
}

// checkTimeout is the per-request deadline for health checks.
const checkTimeout = 10 * time.Second

// Check performs an HTTP GET to url with a 10-second timeout and
// returns the result. A 2xx response is "up"; anything else
// (non-2xx, network error, timeout) is "down".
func Check(ctx context.Context, project, url string) CheckResult {
	r := CheckResult{
		Project:   project,
		URL:       url,
		CheckedAt: time.Now().UTC(),
	}

	reqCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	client := &http.Client{
		// Follow at most one redirect; after that, stop. This avoids
		// redirect loops while still tolerating a single HTTP->HTTPS hop.
		// When CheckRedirect fires, via contains all prior requests
		// (excluding the pending redirect). len(via) >= 2 means two
		// requests already made (original + first redirect), so the
		// second redirect is refused.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 2 {
				return http.ErrUseLastResponse
			}
			return nil
		},
		// No cookie jar.
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		r.Status = StatusDown
		r.Error = fmt.Sprintf("invalid url: %v", err)
		return r
	}
	req.Header.Set("User-Agent", "polaris-monitor/1.0")

	start := time.Now()
	resp, err := client.Do(req)
	r.Latency = time.Since(start)

	if err != nil {
		r.Status = StatusDown
		r.Error = err.Error()
		return r
	}
	defer resp.Body.Close()

	r.StatusCode = resp.StatusCode
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		r.Status = StatusUp
	} else {
		r.Status = StatusDown
		r.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return r
}

// CheckAll runs health checks in parallel for all projects with a
// health_url configured. Concurrency is capped at 8. Results are
// returned sorted by project name.
func CheckAll(ctx context.Context, projects []ProjectMonitor) []CheckResult {
	if len(projects) == 0 {
		return nil
	}

	results := make([]CheckResult, len(projects))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(8)

	for i, pm := range projects {
		i, pm := i, pm
		g.Go(func() error {
			results[i] = Check(gctx, pm.Name, pm.HealthURL)
			return nil
		})
	}
	_ = g.Wait()

	sort.Slice(results, func(a, b int) bool {
		return results[a].Project < results[b].Project
	})
	return results
}
