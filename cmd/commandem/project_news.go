package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
)

const (
	projectNewsDefaultLimit = 5
	projectNewsMaxLimit     = 50
	projectNewsResponseCap  = 1 << 20
	projectNewsCoverage     = "recent_retained_snapshot"
	projectNewsOlder        = "not_supported"
)

// Pure process-local allocation only: authenticated reads do not happen during
// initialization. All default server instances share this admission ceiling.
var defaultProjectNewsAdmission = projectNewsAdmission{active: map[string]bool{}}

type projectNewsAdmission struct {
	mu     sync.Mutex
	active map[string]bool
}

func (a *projectNewsAdmission) acquire(canonicalProject string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.active) >= 4 || a.active[canonicalProject] {
		return false
	}
	if a.active == nil {
		a.active = map[string]bool{}
	}
	a.active[canonicalProject] = true
	return true
}

func (a *projectNewsAdmission) release(canonicalProject string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.active, canonicalProject)
}

// Private test seams have no HTTP/configuration bypass. Nil values always use
// the process-wide guard and the actual bounded activity reader.
type projectNewsRuntime struct {
	admission *projectNewsAdmission
	gather    func(context.Context, registry.ProjectConfig, int) ([]activity.Event, error)
}

func projectNewsFailureTo(emit projectNewsOutput, status int, project, code string) {
	message := "Project news is unavailable; no partial activity was returned."
	switch code {
	case "invalid_request":
		message = "Use one exact project name and an optional limit from 1 to 50; older paging is not supported."
	case "project_not_found":
		message = "The exact registered project was not found."
	case "busy":
		message = "A project-news read is already active or the server read limit is reached; try again later."
	case "request_cancelled":
		message = "The project-news request was cancelled; no partial activity was returned."
	}
	// Canonical names have no registry length ceiling. Reserve ample fixed
	// framing before worst-case JSON escaping; conservatively omit an oversized
	// identity, not an error code or a fragment of the response.
	if len(project) > (projectNewsResponseCap-1024)/6 {
		project = ""
	}
	envelope := contract.ProjectNewsUnavailable{Project: project, CheckedAt: time.Now().UTC(), ReasonCode: code, Error: message}
	encoded, err := json.Marshal(envelope)
	if err != nil || len(encoded)+1 > projectNewsResponseCap {
		// No prefix has been sent. This branch cannot expose a source error.
		emit(http.StatusServiceUnavailable, "text/plain; charset=utf-8", []byte("Project news is unavailable.\n"))
		return
	}
	emit(status, "application/json", append(encoded, '\n'))
}

func projectNewsProjection(project string, limit int, source []activity.Event, from, at time.Time, staleRunsDropped int) contract.ProjectNewsResponse {
	rows := make([]contract.ProjectNewsEvent, 0, len(source))
	for _, row := range source {
		groupOldestTS := ""
		if row.GroupCount > 0 {
			groupOldestTS = row.GroupOldestTS.UTC().Format(time.RFC3339)
		}
		rows = append(rows, contract.ProjectNewsEvent{ID: row.ID, Kind: row.Kind, Project: row.Project, TS: row.TS, Title: row.Title, OK: row.OK, URL: row.URL, Significance: row.Significance, GroupCount: row.GroupCount, GroupOldestTS: groupOldestTS})
	}
	// Observation timestamps are excluded. The token expresses snapshot equality,
	// not source identity, history completeness, a cursor or authorization.
	identity, _ := json.Marshal(struct {
		Project, Coverage, Older string
		Limit, GitCommitLimit    int
		StaleRunsDropped         int
		Events                   []contract.ProjectNewsEvent
	}{project, projectNewsCoverage, projectNewsOlder, limit, 10, staleRunsDropped, rows})
	digest := sha256.Sum256(identity)
	return contract.ProjectNewsResponse{Project: project, SnapshotID: hex.EncodeToString(digest[:]), ObservedFrom: from, ObservedAt: at, RefreshMS: 15000, Coverage: projectNewsCoverage, Older: projectNewsOlder, Limit: limit, GitCommitLimit: 10, Count: len(rows), Events: rows, StaleRunsDropped: staleRunsDropped}
}

// projectNewsOutput runs synchronously while the read lease is still held.
// A CLI invocation is a separate process; this guard is not app-global.
type projectNewsOutput func(status int, contentType string, body []byte)

// projectNewsFilter narrows the events serveProjectNews projects, by the
// SAME shared significance/kind vocabulary (internal/activity.FilterByKind/
// FilterBySignificance) the cross-project `activity` feed uses -- so the two
// surfaces can never classify an event differently. Zero-value (both nil)
// is a no-op: existing callers (CLI/HTTP with neither filter flag/query
// param set) keep today's unfiltered response byte-for-byte. There is
// deliberately NO exclude-tag field here: `--news-json`/`/api/project/news`
// always name exactly one project, which is precisely the "<pattern> naming
// a project always shows it" exemption the cross-project feed's own
// exclude-tag already carves out, so a tag filter would be a no-op by
// construction -- omitted rather than added as dead weight.
type projectNewsFilter struct {
	Significance []string
	Kind         []string
}

func serveProjectNews(ctx context.Context, name string, limit int, filter projectNewsFilter, runtime projectNewsRuntime, emit projectNewsOutput) {
	if name == "" || limit < 1 || limit > projectNewsMaxLimit {
		projectNewsFailureTo(emit, http.StatusBadRequest, "", "invalid_request")
		return
	}
	configs, err := registry.Load()
	if err != nil {
		projectNewsFailureTo(emit, http.StatusServiceUnavailable, "", "registry_unavailable")
		return
	}
	var selected *registry.ProjectConfig
	for i := range configs {
		if configs[i].Name == name {
			if selected != nil { // Refuse ambiguous canonical identities.
				projectNewsFailureTo(emit, http.StatusServiceUnavailable, "", "registry_unavailable")
				return
			}
			selected = &configs[i]
		}
	}
	if selected == nil {
		projectNewsFailureTo(emit, http.StatusNotFound, "", "project_not_found")
		return
	}
	if ctx.Err() != nil {
		projectNewsFailureTo(emit, http.StatusServiceUnavailable, selected.Name, "request_cancelled")
		return
	}
	admission := runtime.admission
	if admission == nil {
		admission = &defaultProjectNewsAdmission
	}
	// Resolve first: raw user strings, aliases and directory paths are not keys.
	// Distinct registered names retain their distinct project-store identities.
	if !admission.acquire(selected.Name) {
		projectNewsFailureTo(emit, http.StatusServiceUnavailable, selected.Name, "busy")
		return
	}
	// Synchronous ownership is intentional. Cancellation must not release this
	// slot while a filesystem read is still running. It spans the handler write.
	defer admission.release(selected.Name)
	gather := runtime.gather
	if gather == nil {
		gather = activity.GatherProject
	}
	started := time.Now().UTC()
	events, err := gather(ctx, *selected, limit)
	if ctx.Err() != nil {
		projectNewsFailureTo(emit, http.StatusServiceUnavailable, selected.Name, "request_cancelled")
		return
	}
	if err != nil {
		projectNewsFailureTo(emit, http.StatusServiceUnavailable, selected.Name, "source_unavailable")
		return
	}
	for _, event := range events {
		if event.Project != selected.Name || event.TS.IsZero() {
			projectNewsFailureTo(emit, http.StatusServiceUnavailable, selected.Name, "source_unavailable")
			return
		}
	}
	// Project News DEFAULTS applied after validating source shape (so a bad
	// event from the source still fails loudly, never silently dropped) and
	// before the user's own kind/significance filter, so a stale run can
	// never masquerade as "nothing to drop" under a narrowing filter and a
	// grouped row carries the filter's own kind/significance (the newest
	// member's) rather than a pre-group one (committee audit,
	// Mission: m-6719091c -- see activity.DropStaleRuns/GroupEvents):
	//  1. Drop finished-run events older than the 7-day staleness window,
	//     disclosed via StaleRunsDropped rather than silently shrinking the
	//     count.
	//  2. Fold the noise classes GroupEvents targets (repeated same-title
	//     runs; routine same-day maintenance commits) into fewer rows.
	events, staleRunsDropped := activity.DropStaleRuns(events, started.Add(-activity.StaleRunWindow))
	events = activity.GroupEvents(events)
	// Filter AFTER the defaults above, so a bad event from the source still
	// fails loudly rather than being silently dropped by a filter, and a
	// filtered response's SnapshotID is hashed from the events actually
	// returned below (its own stable identity, same as before).
	events = activity.FilterByKind(events, filter.Kind)
	events = activity.FilterBySignificance(events, filter.Significance)
	response := projectNewsProjection(selected.Name, limit, events, started, time.Now().UTC(), staleRunsDropped)
	encoded, err := json.Marshal(response)
	if err != nil || len(encoded)+1 > projectNewsResponseCap {
		projectNewsFailureTo(emit, http.StatusServiceUnavailable, selected.Name, "response_refused")
		return
	}
	emit(http.StatusOK, "application/json", append(encoded, '\n'))
}
