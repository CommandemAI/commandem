package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

const (
	matrixIndexSchema     = 3
	matrixTombstoneSchema = 1
	matrixTombstoneCap    = 4096
	// Materialized graphs must not retain the earlier available-as-delivered
	// file evidence semantics or pre-evidence topology annotations. The new
	// projection is reconstructed from the retained independent inventory.
	matrixProjectionEvidenceRevision = "delivered-files-final-topology-v2"
)

// MatrixIndex is a disposable, local inventory. Entries are keyed by the
// provider-owned identity, account, and source fingerprint. The source path is
// retained because the same provider ID can occur in two exported files.
type MatrixIndex struct {
	Schema          int                         `json:"schema"`
	TombstoneSchema int                         `json:"tombstone_schema"`
	Registry        string                      `json:"registry_identity"`
	UpdatedAt       time.Time                   `json:"updated_at"`
	Entries         map[string]matrixIndexEntry `json:"entries"`
	Tombstones      map[string]matrixTombstone  `json:"tombstones,omitempty"`
	Projection      *matrixGraphProjection      `json:"projection,omitempty"`
	// Roots and ProjectPaths record what the last refresh covered (additive).
	// Readers compare them with the current registry and profiles to report
	// roots the index has never scanned, instead of discarding the index.
	Roots        []matrixRootRecord `json:"roots,omitempty"`
	ProjectPaths []string           `json:"project_paths,omitempty"`
	present      bool
}

// matrixGraphProjection is the last complete read model. Keeping it beside the
// inventory lets the app render after relaunch without re-running the O(n^2)
// edge pass merely to show stale-while-revalidate content. IndexUpdatedAt ties
// it to the exact inventory that produced it, so the brief inventory->graph
// publication window cannot serve mismatched nodes.
type matrixGraphProjection struct {
	EvidenceRevision    string             `json:"evidence_revision"`
	IndexUpdatedAt      time.Time          `json:"index_updated_at"`
	Graph               sessiongraph.Graph `json:"graph"`
	ProjectsWithSession int                `json:"projects_with_sessions"`
	Truncated           bool               `json:"truncated"`
}

type matrixRootRecord struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Root     string `json:"account_root"`
	State    string `json:"root_state"`
}

type matrixIndexEntry struct {
	Provider  string                   `json:"provider"`
	Account   string                   `json:"account"`
	Root      string                   `json:"account_root"`
	Path      string                   `json:"source_path"`
	SourceKey string                   `json:"source_key"`
	CWD       string                   `json:"working_dir"`
	Parser    string                   `json:"parser_revision"`
	Size      int64                    `json:"size"`
	ModNS     int64                    `json:"mod_ns"`
	ChangeNS  int64                    `json:"change_ns"`
	Digest    string                   `json:"sha256"`
	Valid     bool                     `json:"valid"`
	Messages  int                      `json:"messages,omitempty"`
	Activity  time.Time                `json:"last_activity,omitempty"`
	Data      sessiongraph.SessionData `json:"data"`
}

// MarshalJSON omits Activity when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (e matrixIndexEntry) MarshalJSON() ([]byte, error) {
	type wire matrixIndexEntry
	return json.Marshal(struct {
		wire
		Activity *time.Time `json:"last_activity,omitempty"`
	}{
		wire:     wire(e),
		Activity: wiretime.Ptr(e.Activity),
	})
}

// matrixTombstone is deliberately content-free. SourceKey is a digest of the
// provider/account/path tuple; deleted transcript paths, titles, and content
// are not retained merely to prove that an indexed source disappeared.
type matrixTombstone struct {
	Provider    string    `json:"provider"`
	Account     string    `json:"account"`
	SourceKey   string    `json:"source_key"`
	Fingerprint string    `json:"deleted_fingerprint"`
	Reason      string    `json:"reason"`
	DeletedAt   time.Time `json:"deleted_at"`
}

func matrixEntryKey(e matrixIndexEntry) string {
	return strings.Join([]string{e.Provider, e.Account, e.Data.ID, e.SourceKey, e.Digest}, "\x00")
}

func matrixSourcePathKey(provider, account, path string) string {
	sum := sha256.Sum256([]byte(provider + "\x00" + account + "\x00" + path))
	return hex.EncodeToString(sum[:])
}

func matrixSourceKey(provider, account, path, digest string) string {
	sum := sha256.Sum256([]byte(matrixSourcePathKey(provider, account, path) + "\x00" + digest))
	return hex.EncodeToString(sum[:])
}

func capMatrixTombstones(tombstones map[string]matrixTombstone) {
	if len(tombstones) <= matrixTombstoneCap {
		return
	}
	type datedKey struct {
		key string
		at  time.Time
	}
	ordered := make([]datedKey, 0, len(tombstones))
	for key, tombstone := range tombstones {
		ordered = append(ordered, datedKey{key: key, at: tombstone.DeletedAt})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].at.Equal(ordered[j].at) {
			return ordered[i].key < ordered[j].key
		}
		return ordered[i].at.Before(ordered[j].at)
	})
	for _, item := range ordered[:len(ordered)-matrixTombstoneCap] {
		delete(tombstones, item.key)
	}
}

func loadMatrixIndex(path string) MatrixIndex {
	idx, _ := loadMatrixIndexStatus(path)
	return idx
}

// matrixIndexFile says why loadMatrixIndexStatus returned a non-present index.
// Readers need the difference: an absent file means "refresh once", while an
// unreadable or schema-mismatched file means a refresh must rebuild it.
type matrixIndexFile struct {
	State   string // absent | unreadable | schema_mismatch | ok
	ModTime time.Time
}

func loadMatrixIndexStatus(path string) (MatrixIndex, matrixIndexFile) {
	idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
		Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
	file := matrixIndexFile{State: "absent"}
	if path == "" {
		return idx, file
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			file.State = "unreadable"
			if info, statErr := os.Stat(path); statErr == nil {
				file.ModTime = info.ModTime()
			}
		}
		return idx, file
	}
	if info, statErr := os.Stat(path); statErr == nil {
		file.ModTime = info.ModTime()
	}
	file.State = "unreadable"
	var loaded MatrixIndex
	if json.Unmarshal(b, &loaded) != nil {
		return idx, file
	}
	file.State = "schema_mismatch"
	// Tombstones have an independent schema so an entry/parser schema rebuild
	// does not erase deletion evidence.
	if loaded.TombstoneSchema == matrixTombstoneSchema && loaded.Tombstones != nil {
		idx.Registry = loaded.Registry
		idx.Tombstones = loaded.Tombstones
	}
	if loaded.Schema != matrixIndexSchema || loaded.Entries == nil {
		return idx, file
	}
	file.State = "ok"
	// Entry and deletion-evidence schemas are independent. A valid entry
	// inventory must not smuggle tombstones from an incompatible schema back
	// through the early compatibility path above.
	loaded.TombstoneSchema = matrixTombstoneSchema
	loaded.Tombstones = idx.Tombstones
	// Direct projection consumers (including transition planning) must not
	// bypass evidence compatibility. Preserve the independent source inventory.
	if p := loaded.Projection; p != nil && p.EvidenceRevision != matrixProjectionEvidenceRevision {
		if p.EvidenceRevision == "delivered-files-v1" && p.IndexUpdatedAt.Equal(loaded.UpdatedAt) {
			// This exact revision already admitted only delivered file evidence.
			// Its sole compatibility difference is pre-evidence annotations.
			// Repair the decoded graph in memory so valid bridge previews survive
			// upgrade. No reattachment, rescoring, transcript I/O or disk write.
			sessiongraph.Annotate(&p.Graph)
			p.EvidenceRevision = matrixProjectionEvidenceRevision
		} else {
			loaded.Projection = nil
		}
	}
	loaded.present = true
	return loaded, file
}

func saveMatrixIndex(path string, idx MatrixIndex) error {
	if path == "" {
		return nil
	}
	b, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".matrix-index-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// saveMatrixProjection publishes only when the on-disk inventory is still the
// one used to build graph. A concurrent newer refresh wins; its own caller will
// publish the matching projection. Failure is intentionally best-effort because
// the inventory remains usable and a projection write must not fail a refresh.
func saveMatrixProjection(path, registryID string, indexUpdatedAt time.Time, graph sessiongraph.Graph, projects int, truncated bool) error {
	return saveMatrixProjectionObserved(path, registryID, indexUpdatedAt, graph, projects, truncated, nil)
}
func saveMatrixProjectionObserved(path, registryID string, indexUpdatedAt time.Time, graph sessiongraph.Graph, projects int, truncated bool, attempt *matrixRefreshAttempt) error {
	if path == "" {
		attempt.projectionResult("disabled", nil)
		return nil
	}
	release, ok, err := store.TryLock(path)
	if err != nil || !ok {
		state := "lock_not_acquired"
		if err != nil {
			state = "failed"
		}
		attempt.projectionResult(state, err)
		if err != nil {
			attempt.failure("projection_lock_unavailable", err)
		}
		return err
	}
	defer release()
	idx := loadMatrixIndex(path)
	if !idx.present || idx.Registry != registryID || !idx.UpdatedAt.Equal(indexUpdatedAt) {
		attempt.projectionResult("inventory_mismatch", nil)
		return nil
	}
	idx.Projection = &matrixGraphProjection{EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: indexUpdatedAt, Graph: graph,
		ProjectsWithSession: projects, Truncated: truncated}
	err = saveMatrixIndex(path, idx)
	state := "published"
	if err != nil {
		state = "failed"
	}
	attempt.projectionResult(state, err)
	return err
}

func cachedMatrixProjection(idx MatrixIndex) (sessiongraph.Graph, int, bool, bool) {
	if idx.Projection == nil || idx.Projection.EvidenceRevision != matrixProjectionEvidenceRevision || !idx.Projection.IndexUpdatedAt.Equal(idx.UpdatedAt) {
		return sessiongraph.Graph{}, 0, false, false
	}
	g := idx.Projection.Graph
	stats := sessiongraph.BuildStats{IndexState: "cached", IndexReason: "cached_only",
		IndexEntries: len(idx.Entries), IndexTombstones: len(idx.Tombstones), IndexUpdatedAt: idx.UpdatedAt,
		FeatureHits: len(g.Nodes), UniqueSessions: len(g.Nodes), SessionsFound: len(g.Nodes)}
	g.Stats = &stats
	return g, idx.Projection.ProjectsWithSession, idx.Projection.Truncated, true
}

func matrixCanonicalPath(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(real)
	}
	return path
}

type matrixProject struct {
	name string
	path string
	info os.FileInfo
	// previous are canonical earlier paths of the project (it was moved).
	previous []string
	// encodings are the Claude folder names this project (current or previous
	// path, raw or canonical) can appear under.
	encodings []string
}

func matrixProjects(configs []registry.ProjectConfig) ([]matrixProject, string) {
	canonical := canonicalMatrixProjects(configs)
	projects := make([]matrixProject, 0, len(configs))
	var identity []string
	for _, cfg := range configs {
		name := canonical[cfg.Name]
		if name == "" {
			continue
		}
		path := matrixCanonicalPath(cfg.WorkingDir)
		info, _ := os.Stat(path)
		var previous []string
		encodings := []string{claude.EncodePath(cfg.WorkingDir), claude.EncodePath(path)}
		for _, p := range cfg.PreviousPaths {
			previous = append(previous, matrixCanonicalPath(p))
			encodings = append(encodings, claude.EncodePath(p), claude.EncodePath(matrixCanonicalPath(p)))
		}
		projects = append(projects, matrixProject{name: name, path: path, info: info, previous: previous, encodings: encodings})
		identity = append(identity, cfg.Name+"\x00"+name+"\x00"+path)
		for _, p := range previous {
			identity = append(identity, cfg.Name+"\x00previous\x00"+p)
		}
	}
	sort.Strings(identity)
	sum := sha256.Sum256([]byte(strings.Join(identity, "\n")))
	return projects, hex.EncodeToString(sum[:])
}

func matrixClaudeCandidateDirs(configs []registry.ProjectConfig) map[string]bool {
	candidates := map[string]bool{}
	for _, cfg := range configs {
		if cfg.WorkingDir == "" {
			continue
		}
		candidates[claude.EncodePath(cfg.WorkingDir)] = true
		candidates[claude.EncodePath(matrixCanonicalPath(cfg.WorkingDir))] = true
		for _, p := range cfg.PreviousPaths {
			candidates[claude.EncodePath(p)] = true
			candidates[claude.EncodePath(matrixCanonicalPath(p))] = true
		}
	}
	return candidates
}

// matrixClaudeDirEvidence maps an encoded Claude projects folder name to a
// project path, only where exactly one project (current or previous path)
// encodes to that name. EncodePath is lossy, so an ambiguous name is dropped.
func matrixClaudeDirEvidence(projects []matrixProject) map[string]string {
	owners := map[string]map[string]string{}
	add := func(encoded, name, path string) {
		if owners[encoded] == nil {
			owners[encoded] = map[string]string{}
		}
		owners[encoded][name] = path
	}
	for _, p := range projects {
		for _, encoded := range p.encodings {
			add(encoded, p.name, p.path)
		}
	}
	out := map[string]string{}
	for encoded, byName := range owners {
		if len(byName) == 1 {
			for _, path := range byName {
				out[encoded] = path
			}
		}
	}
	return out
}

func matrixInventoryIdentity(projectIdentity string, profiles map[string][]agentaccount.Profile) string {
	parts := []string{projectIdentity}
	for provider, providerProfiles := range profiles {
		for _, profile := range providerProfiles {
			parts = append(parts, provider+"\x00"+profile.Name+"\x00"+matrixCanonicalPath(profile.Home))
		}
	}
	sort.Strings(parts[1:])
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

func matrixProjectFor(cwd string, projects []matrixProject) string {
	if cwd == "" {
		return ""
	}
	path := matrixCanonicalPath(cwd)
	var info os.FileInfo
	for _, p := range projects {
		if path == p.path {
			return p.name
		}
		for _, old := range p.previous {
			if path == old {
				return p.name
			}
		}
		if p.info == nil {
			continue
		}
		if info == nil {
			info, _ = os.Stat(path)
		}
		if info != nil && os.SameFile(info, p.info) {
			return p.name
		}
	}
	return ""
}

func matrixDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Content changes update ctime even when a writer restores mtime and size.
// If a platform cannot expose it, callers hash on every visit instead.
func matrixChangeNS(info os.FileInfo) int64 {
	v := reflect.ValueOf(info.Sys())
	if !v.IsValid() {
		return 0
	}
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	for _, field := range []string{"Ctimespec", "Ctim", "Ctimetimespec"} {
		t := v.FieldByName(field)
		if !t.IsValid() {
			continue
		}
		sec, nsec := t.FieldByName("Sec"), t.FieldByName("Nsec")
		if sec.IsValid() && nsec.IsValid() {
			return sec.Int()*int64(time.Second) + nsec.Int()
		}
	}
	return 0
}

type matrixParser func(string, os.FileInfo) (sessiongraph.SessionData, string, int, time.Time, bool)

func projectMatrixIndex(idx MatrixIndex, configs []registry.ProjectConfig, profiles map[string][]agentaccount.Profile,
	hitByPath map[string]bool, stats *sessiongraph.BuildStats) ([]sessiongraph.SessionData, int, int, int) {
	stats.IndexEntries = len(idx.Entries)
	stats.IndexTombstones = len(idx.Tombstones)
	stats.IndexUpdatedAt = idx.UpdatedAt
	projects, _ := matrixProjects(configs)
	var entries []matrixIndexEntry
	for _, e := range idx.Entries {
		if !e.Valid || matrixProjectFor(e.CWD, projects) == "" || !matrixEntryAdmitted(e, profiles) {
			continue
		}
		entries = append(entries, e)
	}
	order := map[string]int{}
	canonical := canonicalMatrixProjects(configs)
	for i, cfg := range configs {
		if _, ok := order[canonical[cfg.Name]]; !ok {
			order[canonical[cfg.Name]] = i
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		pa, pb := matrixProjectFor(a.CWD, projects), matrixProjectFor(b.CWD, projects)
		if order[pa] != order[pb] {
			return order[pa] < order[pb]
		}
		if a.Provider != b.Provider {
			return providerOrder(a.Provider) < providerOrder(b.Provider)
		}
		if a.Account != b.Account {
			return profileOrder(profiles[a.Provider], a.Account) < profileOrder(profiles[b.Provider], b.Account)
		}
		if a.Provider == "claude" && !a.Activity.Equal(b.Activity) {
			return a.Activity.After(b.Activity)
		}
		return a.Path < b.Path
	})
	var data []sessiongraph.SessionData
	seenSessions := map[string]bool{}
	skipped, featureHits, featureMisses := 0, 0, 0
	for _, e := range entries {
		if (e.Provider == "claude" && e.Messages < sessiongraph.MinGraphMessages) || sessiongraph.IsProbe(e.Data.Title) {
			skipped++
			continue
		}
		identity := e.Provider + "\x00" + e.Account + "\x00" + e.Data.ID
		if seenSessions[identity] {
			stats.DuplicateDiscoveries++
			continue
		}
		seenSessions[identity] = true
		sd := e.Data
		sd.Source, sd.Account, sd.Project = e.Provider, e.Account, matrixProjectFor(e.CWD, projects)
		cacheKey := e.Provider + "\x00" + e.Account + "\x00" + e.SourceKey
		sd.CacheHit = stats.IndexState != "fresh" || hitByPath[cacheKey]
		if sd.CacheHit {
			featureHits++
		} else {
			featureMisses++
		}
		data = append(data, sd)
		foundProfile := false
		for i := range stats.Profiles {
			if stats.Profiles[i].Provider == e.Provider && stats.Profiles[i].Account == e.Account {
				stats.Profiles[i].SessionsFound++
				foundProfile = true
				break
			}
		}
		if !foundProfile {
			stats.Profiles = append(stats.Profiles, sessiongraph.ProfileBuildStats{
				Provider: e.Provider, Account: e.Account, SessionsFound: 1,
			})
		}
	}
	return data, skipped, featureHits, featureMisses
}

// refreshMatrixIndex scans each physical provider/account root once. A ctime
// change triggers digest verification even if size and mtime were restored;
// platforms without ctime hash every file. Parse work happens only when the
// digest, source metadata, parser, account root, or registry identity changes.
// A failed traversal never replaces the last valid index on disk.
func refreshMatrixIndex(path string, configs []registry.ProjectConfig, profiles map[string][]agentaccount.Profile, stats *sessiongraph.BuildStats) ([]sessiongraph.SessionData, int, int, int, error) {
	return refreshMatrixIndexObserved(path, configs, profiles, stats, nil)
}
func refreshMatrixIndexObserved(path string, configs []registry.ProjectConfig, profiles map[string][]agentaccount.Profile, stats *sessiongraph.BuildStats, attempt *matrixRefreshAttempt) ([]sessiongraph.SessionData, int, int, int, error) {
	projects, projectIdentity := matrixProjects(configs)
	registryID := matrixInventoryIdentity(projectIdentity, profiles)
	claudeCandidates := matrixClaudeCandidateDirs(configs)
	dirEvidence := matrixClaudeDirEvidence(projects)
	indexStarted := time.Now()
	previous := loadMatrixIndex(path)
	stats.IndexLoadUS = time.Since(indexStarted).Microseconds()
	staleResult := func(reason string, cause error) ([]sessiongraph.SessionData, int, int, int, error) {
		retained := previous.present && previous.Registry == registryID
		attempt.inventoryFailure(reason, cause, retained)
		if retained {
			stats.IndexState = "stale"
			if reason == "refresh_in_progress" {
				stats.IndexState = "cached"
			}
			stats.IndexReason = reason
			for i := range stats.Profiles {
				stats.Profiles[i].SessionsFound = 0
			}
			data, skipped, hits, misses := projectMatrixIndex(previous, configs, profiles, nil, stats)
			return data, skipped, hits, misses, nil
		}
		return nil, 0, 0, 0, cause
	}
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return staleResult("lock_unavailable", err)
		}
		release, ok, err := store.TryLock(path)
		if err != nil {
			return staleResult("lock_unavailable", err)
		}
		if !ok {
			return staleResult("refresh_in_progress", errors.New("Matrix refresh is already in progress and no compatible cache is available"))
		}
		defer release()
		// Another process may have published a newer atomic index between our
		// optimistic read and lock acquisition. Refresh from that version.
		indexStarted = time.Now()
		previous = loadMatrixIndex(path)
		stats.IndexLoadUS += time.Since(indexStarted).Microseconds()
	}
	oldByPath := map[string]matrixIndexEntry{}
	// Registry/Profile identity controls whether a stale projection may be
	// served, not whether unchanged individual sources may be reused during a
	// successful refresh. Each entry still validates its own root, parser,
	// metadata, digest, and final registered CWD below.
	for _, e := range previous.Entries {
		oldByPath[e.Provider+"\x00"+e.Account+"\x00"+e.SourceKey] = e
	}
	next := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
		Registry: registryID,
		Entries:  map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
	for key, tombstone := range previous.Tombstones {
		next.Tombstones[key] = tombstone
	}
	for _, p := range projects {
		next.ProjectPaths = append(next.ProjectPaths, p.path)
	}
	sort.Strings(next.ProjectPaths)
	seenRoots := map[string]bool{}
	activeAccounts := map[string]bool{}
	availableAccounts := map[string]bool{}
	for provider, providerProfiles := range profiles {
		for _, profile := range providerProfiles {
			activeAccounts[provider+"\x00"+profile.Name] = true
		}
	}
	hitByPath := map[string]bool{}
	var featureHits, featureMisses int
	visit := func(provider, account, root, parser, source, cwd string, parse matrixParser) error {
		info, err := os.Stat(source)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		stats.FilesScanned++
		sourcePathKey := matrixSourcePathKey(provider, account, source)
		key := provider + "\x00" + account + "\x00" + sourcePathKey
		e, cached := oldByPath[key]
		metadataMatch := cached && e.Root == root && e.Parser == parser && e.Size == info.Size() && e.ModNS == info.ModTime().UnixNano()
		changeNS := matrixChangeNS(info)
		digest := e.Digest
		if !metadataMatch || changeNS == 0 || e.ChangeNS != changeNS || digest == "" {
			started := time.Now()
			digest, err = matrixDigest(source)
			if err != nil {
				return err
			}
			stats.FeaturesUS += time.Since(started).Microseconds()
		}
		hit := metadataMatch && e.Digest == digest
		hitByPath[key] = hit
		if hit {
			e.ChangeNS = changeNS
			stats.IndexHits++
		} else {
			started := time.Now()
			data, parsedCWD, messages, activity, ok := parse(source, info)
			stats.FeaturesUS += time.Since(started).Microseconds()
			stats.IndexMisses++
			stats.TranscriptParses++
			if provider == "claude" {
				stats.TranscriptParses++ // summary and feature parser each read the transcript
			}
			if parsedCWD != "" {
				cwd = parsedCWD
			}
			e = matrixIndexEntry{Provider: provider, Account: account, Root: root, Path: source, SourceKey: sourcePathKey,
				CWD: cwd, Parser: parser, Size: info.Size(), ModNS: info.ModTime().UnixNano(), ChangeNS: changeNS, Digest: digest,
				Valid: ok, Messages: messages, Activity: activity, Data: data}
		}
		// Persist registered-project sessions only. This post-parse check is
		// the privacy boundary even when a provider's cheap prefilter raced a
		// transcript rewrite.
		if matrixProjectFor(e.CWD, projects) == "" {
			return nil
		}
		delete(next.Tombstones, sourcePathKey)
		next.Entries[matrixEntryKey(e)] = e
		return nil
	}
	// A failing account root is isolated: its previous entries are carried
	// forward, it is marked in stats and the index, and every other root
	// still publishes.
	failedRoots := map[string]bool{}
	var firstFailReason string
	var firstFailCause error
	rootFailed := func(provider, account, root, state, reason string, cause error) {
		failedRoots[provider+"\x00"+account] = true
		if firstFailReason == "" {
			firstFailReason, firstFailCause = reason, cause
		}
		stats.Profiles = append(stats.Profiles, sessiongraph.ProfileBuildStats{Provider: provider, Account: account, RootState: state})
		next.Roots = append(next.Roots, matrixRootRecord{Provider: provider, Account: account, Root: root, State: state})
	}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		for _, profile := range profiles[provider] {
			var root string
			var ok bool
			switch provider {
			case "claude":
				root, _ = claude.MatrixProjectsRoot(profile.Home)
				_, err := os.Stat(root)
				ok = err == nil
			case "codex":
				root, ok = codex.MatrixSessionsRoot(profile.Home)
			case "gemini":
				root, ok = gemini.MatrixRoot(profile.Home)
			}
			if !ok {
				expected := matrixExpectedRoot(provider, profile.Home)
				if info, err := os.Stat(expected); errors.Is(err, fs.ErrNotExist) {
					continue // deleted account root: old entries are tombstoned below
				} else if err != nil || !info.IsDir() {
					rootFailed(provider, profile.Name, expected, "inaccessible", provider+"_root_inaccessible", fmt.Errorf("Matrix %s account %s root inaccessible", provider, profile.Name))
					continue
				}
				rootFailed(provider, profile.Name, expected, "unavailable", provider+"_root_unavailable", fmt.Errorf("Matrix %s account %s root could not be opened", provider, profile.Name))
				continue
			}
			availableAccounts[provider+"\x00"+profile.Name] = true
			root = matrixCanonicalPath(root)
			rootKey := provider + "\x00" + root
			if seenRoots[rootKey] {
				continue
			}
			seenRoots[rootKey] = true
			stats.RootsScanned++
			profileStarted := time.Now()
			filesBefore, featuresBefore := stats.FilesScanned, stats.FeaturesUS
			var scanErr error
			switch provider {
			case "claude":
				var dirs []os.DirEntry
				dirs, scanErr = os.ReadDir(root)
				if scanErr == nil {
					for _, dir := range dirs {
						// Candidate selection keeps the hot path bounded; the lossy
						// folder name is never trusted for identity. Every file still
						// has its provider-recorded cwd validated below.
						if !dir.IsDir() || !claudeCandidates[dir.Name()] {
							continue
						}
						var files []os.DirEntry
						files, scanErr = os.ReadDir(filepath.Join(root, dir.Name()))
						if scanErr != nil {
							break
						}
						for _, file := range files {
							if file.IsDir() || !strings.HasSuffix(file.Name(), ".jsonl") {
								continue
							}
							source := filepath.Join(root, dir.Name(), file.Name())
							cwd := claude.MatrixWorkingDir(source)
							if cwd == "" {
								// No recorded cwd: the lossy folder name is accepted as
								// evidence only when it names exactly one project.
								cwd = dirEvidence[dir.Name()]
							}
							if matrixProjectFor(cwd, projects) == "" {
								continue
							}
							scanErr = visit(provider, profile.Name, root, sessiongraph.ClaudeFeatureParserRevision, source, cwd, func(path string, info os.FileInfo) (sessiongraph.SessionData, string, int, time.Time, bool) {
								s := claude.MatrixSummaryFresh(path)
								if s.Messages == 0 {
									return sessiongraph.SessionData{}, cwd, 0, time.Time{}, false
								}
								id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
								sd, err := sessiongraph.ParseSession(path, id)
								return sd, claude.MatrixWorkingDir(path), s.Messages, s.LastActivity, err == nil
							})
							if scanErr != nil {
								break
							}
						}
						if scanErr != nil {
							break
						}
					}
				}
			case "codex":
				scanErr = filepath.WalkDir(root, func(source string, d fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
						return nil
					}
					cwd := codex.MatrixWorkingDir(source)
					if matrixProjectFor(cwd, projects) == "" {
						return nil
					}
					return visit(provider, profile.Name, root, "codex-v2", source, cwd, func(path string, _ os.FileInfo) (sessiongraph.SessionData, string, int, time.Time, bool) {
						sd, cwd, ok := codex.MatrixParseFile(path)
						return sd, cwd, 0, time.Time{}, ok
					})
				})
			case "gemini":
				scanErr = scanMatrixGemini(root, projects, func(source, cwd string) error {
					return visit(provider, profile.Name, root, "gemini-v2", source, cwd, func(path string, _ os.FileInfo) (sessiongraph.SessionData, string, int, time.Time, bool) {
						sd, ok := gemini.MatrixParseFile(path)
						return sd, cwd, 0, time.Time{}, ok
					})
				})
			}
			if scanErr != nil {
				rootFailed(provider, profile.Name, root, "scan_failed", provider+"_inventory_failed", fmt.Errorf("Matrix %s account %s inventory: %w", provider, profile.Name, scanErr))
				continue
			}
			next.Roots = append(next.Roots, matrixRootRecord{Provider: provider, Account: profile.Name, Root: root, State: "ok"})
			elapsed := time.Since(profileStarted).Microseconds()
			features := stats.FeaturesUS - featuresBefore
			if features > elapsed {
				features = elapsed
			}
			stats.InventoryUS += elapsed - features
			stats.Profiles = append(stats.Profiles, sessiongraph.ProfileBuildStats{Provider: provider, Account: profile.Name,
				InventoryUS: elapsed - features, FeaturesUS: features, RootsScanned: 1, FilesScanned: stats.FilesScanned - filesBefore, RootState: "ok"})
		}
	}
	if len(failedRoots) > 0 {
		have := map[string]bool{}
		for _, e := range next.Entries {
			have[e.Provider+"\x00"+e.Account+"\x00"+e.SourceKey] = true
		}
		for _, e := range previous.Entries {
			if !failedRoots[e.Provider+"\x00"+e.Account] || have[e.Provider+"\x00"+e.Account+"\x00"+e.SourceKey] ||
				!matrixEntryAdmitted(e, profiles) || matrixProjectFor(e.CWD, projects) == "" {
				continue
			}
			next.Entries[matrixEntryKey(e)] = e
		}
	}
	nextPaths := map[string]bool{}
	for _, e := range next.Entries {
		nextPaths[e.Provider+"\x00"+e.Account+"\x00"+e.SourceKey] = true
	}
	for _, e := range previous.Entries {
		if !nextPaths[e.Provider+"\x00"+e.Account+"\x00"+e.SourceKey] {
			stats.IndexDeletes++
			reason := "source_removed"
			accountKey := e.Provider + "\x00" + e.Account
			if !activeAccounts[accountKey] {
				reason = "account_removed"
			} else if !availableAccounts[accountKey] {
				reason = "root_removed"
			}
			next.Tombstones[e.SourceKey] = matrixTombstone{
				Provider: e.Provider, Account: e.Account, SourceKey: e.SourceKey,
				Fingerprint: matrixSourceKey(e.Provider, e.Account, e.Path, e.Digest),
				Reason:      reason, DeletedAt: time.Now().UTC(),
			}
		}
	}
	capMatrixTombstones(next.Tombstones)
	next.UpdatedAt = time.Now().UTC()
	indexStarted = time.Now()
	if err := saveMatrixIndex(path, next); err != nil {
		return staleResult("save_failed", fmt.Errorf("save Matrix inventory: %w", err))
	}
	stats.IndexSaveUS = time.Since(indexStarted).Microseconds()
	stats.IndexState = "fresh"
	attempt.inventoryPublished(path)
	data, skipped, featureHits, featureMisses := projectMatrixIndex(next, configs, profiles, hitByPath, stats)
	if firstFailReason != "" {
		// The inventory was published, but some roots served retained entries.
		stats.IndexState = "stale"
		stats.IndexReason = firstFailReason
		stats.IndexPublished = true
		attempt.rootFailure(firstFailReason, firstFailCause)
	}
	return data, skipped, featureHits, featureMisses, nil
}

func providerOrder(provider string) int {
	switch provider {
	case "claude":
		return 0
	case "codex":
		return 1
	default:
		return 2
	}
}

func profileOrder(profiles []agentaccount.Profile, name string) int {
	for i, p := range profiles {
		if p.Name == name {
			return i
		}
	}
	return len(profiles)
}

func matrixExpectedRoot(provider, home string) string {
	switch provider {
	case "claude":
		return filepath.Join(home, "projects")
	case "codex":
		return filepath.Join(home, "sessions")
	default:
		return filepath.Join(home, ".gemini")
	}
}

func scanMatrixGemini(root string, projects []matrixProject, visit func(string, string) error) error {
	// Match Gemini's history-before-tmp .project_root precedence.
	var projectRoots []struct{ name, cwd string }
	chosen := map[string]bool{}
	for _, base := range []string{"history", "tmp"} {
		dirs, err := os.ReadDir(filepath.Join(root, base))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, d := range dirs {
			if !d.IsDir() {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root, base, d.Name(), ".project_root"))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			cwd := strings.TrimSpace(string(b))
			canonical := matrixCanonicalPath(cwd)
			if chosen[canonical] || matrixProjectFor(cwd, projects) == "" {
				continue
			}
			chosen[canonical] = true
			projectRoots = append(projectRoots, struct{ name, cwd string }{d.Name(), cwd})
		}
	}
	for _, project := range projectRoots {
		chats := filepath.Join(root, "tmp", project.name, "chats")
		files, err := os.ReadDir(chats)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasPrefix(f.Name(), "session-") || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			if err := visit(filepath.Join(chats, f.Name()), project.cwd); err != nil {
				return err
			}
		}
	}
	return nil
}

func matrixIndexPath() string { return support.Path("matrix_index_v2.json") }
