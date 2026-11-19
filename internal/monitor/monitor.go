// Package monitor provides HTTP health checking for deployed services.
// Each project in commandem's registry can optionally declare a
// health_url; this package performs GET requests against those URLs
// and tracks up/down state over time. Results feed into the status
// view (project.MonitorInfo) and the attention policy (rules.Bucket).
package monitor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/sources"
)

// Status is the outcome of a single health check.
type Status string

const (
	StatusUp      Status = "up"
	StatusDown    Status = "down"
	StatusUnknown Status = "unknown"
)

// CheckResult is the AGGREGATE outcome for one project: the rollup the
// attention rule + monitor.json record from (a project is down if ANY of
// its checks is down), plus the per-check breakdown in Checks.
type CheckResult struct {
	Project    string        `json:"project"`
	URL        string        `json:"url"` // the failing (or first) check's URL
	Status     Status        `json:"status"`
	StatusCode int           `json:"status_code,omitempty"`
	Latency    time.Duration `json:"latency_ns"`
	Error      string        `json:"error,omitempty"`
	CheckedAt  time.Time     `json:"checked_at"`
	// Per-check breakdown (status/body/SSL across each [[check]] + the
	// legacy health_url). One entry per synthetic check.
	Checks []SubResult `json:"checks,omitempty"`
}

// ResultJSON is the wire shape of a check result -- the SINGLE source of truth
// for both `commandem monitor --json` and the polaris_monitor MCP tool. They used
// to keep byte-identical private copies, so a field add/rename could silently
// diverge the two wire contracts with no test catching it. (Audit L2.)
type ResultJSON struct {
	Project    string `json:"project"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
	CheckedAt  string `json:"checked_at"`
}

// ResultsJSON maps check results to the wire shape (latency -> ms, time ->
// RFC3339). Used by both monitor --json and the MCP tool.
func ResultsJSON(results []CheckResult) []ResultJSON {
	out := make([]ResultJSON, len(results))
	for i, r := range results {
		out[i] = ResultJSON{
			Project:    r.Project,
			URL:        r.URL,
			Status:     string(r.Status),
			StatusCode: r.StatusCode,
			LatencyMS:  r.Latency.Milliseconds(),
			Error:      r.Error,
			CheckedAt:  r.CheckedAt.Format(time.RFC3339),
		}
	}
	return out
}

// SubResult is one synthetic check's outcome within a project.
type SubResult struct {
	URL        string `json:"url"`
	Name       string `json:"name,omitempty"`
	Status     Status `json:"status"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
}

// CheckSpec is one synthetic HTTP check: a GET against URL asserting the
// status code, optionally a body substring, and optionally that the TLS
// cert is not expiring within SSLExpiryDays. The zero value (URL only)
// reproduces the legacy health_url behaviour (any 2xx is up).
type CheckSpec struct {
	URL           string
	ExpectStatus  int    // 0 => accept any 2xx
	ExpectBody    string // optional: response body must contain this substring
	SSLExpiryDays int    // 0 => skip the cert-expiry assertion
	Name          string // optional label for reporting
}

// ProjectMonitor pairs a project name with its synthetic checks. HealthURL
// is the legacy single check (kept for back-compat); Checks are the richer
// [[check]] entries. A project is checked if it has either.
type ProjectMonitor struct {
	Name      string
	HealthURL string
	Checks    []CheckSpec
}

// specs returns the effective check list: the legacy health_url (if set)
// as a default check, followed by the explicit [[check]] entries.
func (pm ProjectMonitor) specs() []CheckSpec {
	var out []CheckSpec
	if pm.HealthURL != "" {
		out = append(out, CheckSpec{URL: pm.HealthURL})
	}
	return append(out, pm.Checks...)
}

// checkTimeout is the per-request deadline for health checks.
const checkTimeout = 10 * time.Second

// sharedClient is reused across health checks within a process.
// Follow at most one redirect; after that, stop. This avoids
// redirect loops while still tolerating a single HTTP->HTTPS hop.
var sharedClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 2 {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

// Check runs all of a project's synthetic checks and returns the
// aggregate result (down if ANY check fails). Back-compat shape:
// Check(ctx, name, url) still works via the HealthURL field.
func Check(ctx context.Context, project, url string) CheckResult {
	return CheckProject(ctx, ProjectMonitor{Name: project, HealthURL: url})
}

// CheckProject runs every synthetic check for one project and rolls them
// up. The aggregate Status/URL/Error reflect the first failing check (with
// a "N/M down" prefix when more than one check exists), so the existing
// attention rule + monitor.json keep working off a single per-project
// status while Checks carries the detail.
func CheckProject(ctx context.Context, pm ProjectMonitor) CheckResult {
	r := CheckResult{Project: pm.Name, CheckedAt: time.Now().UTC()}
	specs := pm.specs()
	if len(specs) == 0 {
		r.Status = StatusUnknown
		return r
	}
	start := time.Now()
	downCount := 0
	firstFail := -1
	for _, spec := range specs {
		sr := checkSpec(ctx, spec)
		r.Checks = append(r.Checks, sr)
		if sr.Status == StatusDown {
			downCount++
			if firstFail < 0 {
				firstFail = len(r.Checks) - 1
			}
		}
	}
	r.Latency = time.Since(start)
	if firstFail >= 0 {
		f := r.Checks[firstFail]
		r.Status = StatusDown
		r.URL = f.URL
		r.StatusCode = f.StatusCode
		r.Error = f.Error
		if len(specs) > 1 {
			r.Error = fmt.Sprintf("%d/%d checks down: %s", downCount, len(specs), f.Error)
		}
	} else {
		r.Status = StatusUp
		r.URL = specs[0].URL
		r.StatusCode = r.Checks[0].StatusCode
	}
	return r
}

// checkSpec runs one synthetic check: GET the URL, then assert the status
// code (exact ExpectStatus, else any 2xx), an optional body substring, and
// an optional TLS cert-expiry floor. The first failed assertion wins.
func checkSpec(ctx context.Context, spec CheckSpec) SubResult {
	sr := SubResult{URL: spec.URL, Name: spec.Name}

	reqCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, spec.URL, nil)
	if err != nil {
		sr.Status = StatusDown
		sr.Error = fmt.Sprintf("invalid url: %v", err)
		return sr
	}
	req.Header.Set("User-Agent", "polaris-monitor/1.0")

	resp, err := sharedClient.Do(req)
	if err != nil {
		sr.Status = StatusDown
		sr.Error = err.Error()
		return sr
	}
	defer resp.Body.Close()
	sr.StatusCode = resp.StatusCode

	// 1. Status code.
	if spec.ExpectStatus > 0 {
		if resp.StatusCode != spec.ExpectStatus {
			sr.Status = StatusDown
			sr.Error = fmt.Sprintf("status %d, want %d", resp.StatusCode, spec.ExpectStatus)
			return sr
		}
	} else if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		sr.Status = StatusDown
		sr.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return sr
	}

	// 2. Body substring (read capped; only when asserted).
	if spec.ExpectBody != "" {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if !strings.Contains(string(body), spec.ExpectBody) {
			sr.Status = StatusDown
			sr.Error = fmt.Sprintf("body does not contain %q", spec.ExpectBody)
			return sr
		}
	}

	// 3. TLS cert expiry floor.
	if spec.SSLExpiryDays > 0 && resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		notAfter := resp.TLS.PeerCertificates[0].NotAfter
		if left := time.Until(notAfter); left < time.Duration(spec.SSLExpiryDays)*24*time.Hour {
			sr.Status = StatusDown
			sr.Error = fmt.Sprintf("cert expires in %dd (< %dd)", int(left.Hours()/24), spec.SSLExpiryDays)
			return sr
		}
	}

	sr.Status = StatusUp
	return sr
}

// CheckAll runs each project's checks in parallel (cap 8). Results are
// sorted by project name.
func CheckAll(ctx context.Context, projects []ProjectMonitor) []CheckResult {
	if len(projects) == 0 {
		return nil
	}

	results := make([]CheckResult, len(projects))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)

	for i, pm := range projects {
		i, pm := i, pm
		g.Go(func() error {
			results[i] = CheckProject(gctx, pm)
			return nil
		})
	}
	_ = g.Wait()

	sort.Slice(results, func(a, b int) bool {
		return results[a].Project < results[b].Project
	})
	return results
}
