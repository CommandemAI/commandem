// Package fleet is the Mac-side registry of remote Outpost nodes plus the
// read-only HTTP aggregation of their agent runs (Outpost phase 3).
//
// Commandem's model is apex-and-spokes: the Mac is the command center, and a
// `commandem node` on a VPS / home server / closet box is an execution surface.
// v1 of the node was deliberately standalone -- it owned its runs and the Mac
// couldn't see them. Phase 3 closes that: the Mac registers each node
// (`commandem fleet add`) and folds the node's runs into `commandem queue`
// (and thus the menubar + iOS, which read the local CLI). It pulls the node's
// EXISTING `GET /api/queue` over the node's own bearer-authed web API -- no
// cloud relay, and no iCloud (nodes are Linux; iCloud sync is Mac-only).
//
// Design invariants:
//   - READ-ONLY aggregation + a targeted kill-through. Enqueueing work to a
//     remote node is a bigger surface, deliberately left out of v1.
//   - Offline-tolerant: an unreachable node is skipped with a note, never
//     blocks the local listing (the queue is disk-hot and must stay snappy).
//   - Run ids are namespaced `<node>:<run_id>` before they reach the Mac's
//     views, because a node-local id (unix+random) can collide across nodes
//     and the queue keys runs by id.
//   - nodes.json holds the node bearer tokens (needed to authenticate the
//     outbound pull), so it is a secret file (0600) and is deliberately kept
//     OUT of `sync-state`'s iCloud set.
package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/managedagents"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tlscert"
)

// Kind values for Node.Kind. KindOutpostNode (the zero value, "") is an
// Outpost node reached over its own web API (BaseURL + Token); KindManaged
// is Anthropic's hosted Managed Agents API (design-agent-builder.md section
// 5.2, M3), reached over internal/managedagents instead -- it has no
// BaseURL/Token of its own (CredentialRef resolves its API key the way a
// `commandem provider` profile does) and carries EnvironmentID/AgentID/
// MaxBudgetUSD instead. Kind is additive (nodeSchemaVersion 3): an empty
// on-disk value from a pre-M3 file decodes to KindOutpostNode, so every
// node registered before this unit keeps behaving exactly as it did.
const (
	KindOutpostNode = ""
	KindManaged     = "managed-agents"
)

// Node is a registered remote execution surface: either an Outpost node (a
// `commandem node` running headless on a box you own) or, since M3, a
// Managed Agents surface (`commandem fleet add <name> --kind managed-agents
// --credential-ref <ref> --environment <id>`, design-agent-builder.md
// section 5.2). Which fields apply is determined by Kind; see each field's
// own comment.
type Node struct {
	Name string `json:"name"`
	// Kind distinguishes an Outpost node (KindOutpostNode, the zero value)
	// from a Managed Agents surface (KindManaged). See the Kind consts.
	Kind    string `json:"kind,omitempty"`
	BaseURL string `json:"base_url,omitempty"` // Outpost: e.g. https://box.tailnet.ts.net:7375
	Token   string `json:"token,omitempty"`    // Outpost: bearer for the node's web API (a secret)
	Slots   int    `json:"slots,omitempty"`    // Outpost: optional operator-declared concurrent worker ceiling
	// Pin is the node's certificate key pin (sha256/<base64url>) for an
	// https:// BaseURL that presents the node's own self-signed certificate.
	// Additive; empty means ordinary certificate trust.
	Pin     string    `json:"pin,omitempty"`
	AddedAt time.Time `json:"added_at"`

	// CredentialRef is a Managed surface's API key reference, in the SAME
	// provider-registry form CLAUDE.md documents ("API provider registry"):
	// an environment variable name, or "keychain:<item>". Never a secret
	// value at rest -- resolved only at request time (internal/provider.
	// Credential, reused rather than reimplemented; see cmd/commandem's
	// providerCredential adapter).
	CredentialRef string `json:"credential_ref,omitempty"`
	// EnvironmentID is the Managed "environment" sessions run in. DECIDED
	// (design-agent-builder.md section 5.2 / M3's task description): the
	// owner creates the environment in the Console; Commandem stores its id
	// and does not manage environments in v1.
	EnvironmentID string `json:"environment_id,omitempty"`
	// AgentID is the default Managed Agent this surface creates sessions
	// against. Empty means deliberately undeployed: registration and agent
	// deployment are allowed, but the runner refuses to create a session.
	// fleet add --agent-id can link an existing agent; an explicit successful
	// agents --deploy --execute links its returned agent id to this surface.
	AgentID string `json:"agent_id,omitempty"`
	// MaxBudgetUSD is this surface's default per-session spend cap in whole
	// US dollars (M3 acceptance: "a REQUIRED budget... default from a
	// per-surface max_budget_usd with a conservative default like $2"). A
	// session is never created without a budget (managedagents.
	// ErrBudgetRequired is a hard client-side refusal); zero here means
	// "use the conservative default", not "no cap".
	MaxBudgetUSD float64 `json:"max_budget_usd,omitempty"`
}

// IsManaged reports whether n is a Managed Agents surface (as opposed to an
// Outpost node).
func (n Node) IsManaged() bool { return n.Kind == KindManaged }

type nodeStore struct {
	SchemaVersion int    `json:"schema_version"`
	Nodes         []Node `json:"nodes"`
}

// Sep is the namespace separator between a node name and a node-local run id.
const Sep = ":"

// Path is nodes.json under the support dir (alongside devices.json / agents.json).
func Path() string { return support.Path("nodes.json") }

func load() (*nodeStore, error) {
	var ns nodeStore
	data, err := os.ReadFile(Path())
	if err != nil {
		if os.IsNotExist(err) {
			return &nodeStore{SchemaVersion: 1}, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &ns); err != nil {
		// Quarantine-and-continue, never wipe recoverable bytes (state doctrine).
		_, _ = store.QuarantineCorrupt(Path())
		return &nodeStore{SchemaVersion: 1}, nil
	}
	if ns.SchemaVersion == 0 {
		ns.SchemaVersion = 1
	}
	return &ns, nil
}

// nodeSchemaVersion is this binary's nodes.json schema. Version 2 adds Slots;
// version 3 (M3) adds Kind/CredentialRef/EnvironmentID/AgentID/MaxBudgetUSD
// for a Managed Agents surface. This store is canonically re-encoded rather
// than surgically edited, so even an additive field needs a version bump: a
// v1/v2 binary must refuse to rewrite a v3 file instead of silently dropping
// a registered Managed surface's credential/environment/agent/budget fields.
const nodeSchemaVersion = 3

func save(ns *nodeStore) error {
	// Write-back ceiling (state-file evolution doctrine, matching state/monitor/
	// health.json): refuse to rewrite a file a NEWER binary wrote, so an older
	// binary's read-modify-write can't silently strip fields it doesn't know.
	if ns.SchemaVersion > nodeSchemaVersion {
		return fmt.Errorf("fleet: refusing to write nodes.json: on-disk schema v%d is newer than this binary (v%d)",
			ns.SchemaVersion, nodeSchemaVersion)
	}
	if ns.SchemaVersion < nodeSchemaVersion {
		ns.SchemaVersion = nodeSchemaVersion
	}
	data, err := json.MarshalIndent(ns, "", "  ")
	if err != nil {
		return err
	}
	// 0600: the file holds node bearer tokens.
	return store.WriteAtomic(Path(), append(data, '\n'), 0o600)
}

// List returns the registered nodes. A missing store yields an empty slice; an
// unreadable one yields the error (callers that just want "any nodes?" can use
// the empty result on error to skip aggregation).
func List() ([]Node, error) {
	ns, err := load()
	if err != nil {
		return nil, err
	}
	return ns.Nodes, nil
}

// FindNode returns the registered node by exact name.
func FindNode(name string) (Node, bool) {
	nodes, err := List()
	if err != nil {
		return Node{}, false
	}
	for _, n := range nodes {
		if n.Name == name {
			return n, true
		}
	}
	return Node{}, false
}

// ValidateName rejects an empty name or one containing the namespace separator
// or whitespace (which would break `<node>:<run_id>` parsing + kill routing).
func ValidateName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("node name is empty")
	}
	if strings.ContainsAny(name, Sep+" \t/") {
		return fmt.Errorf("node name %q may not contain %q, whitespace, or '/'", name, Sep)
	}
	return nil
}

// NormalizeURL trims a trailing slash and requires an http(s) URL with a host.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("url must be http(s), got %q", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("url has no host")
	}
	return raw, nil
}

// validateManagedNode checks registration prerequisites: a syntactically
// valid credential reference, an environment id, and a nonnegative budget.
// Registration may deliberately leave AgentID empty so the in-product deploy
// path can create and link the first agent. The runner separately requires a
// linked agent before it can create a session.
func validateManagedNode(n Node) error {
	if _, err := managedagents.ParseCredentialRef(n.CredentialRef, nil); err != nil {
		return fmt.Errorf("managed-agents credential_ref: %w", err)
	}
	if strings.TrimSpace(n.EnvironmentID) == "" {
		return errors.New("managed-agents surface needs --environment <environment_id> (the owner creates the environment in the Console; commandem stores only its id)")
	}
	if n.MaxBudgetUSD < 0 {
		return errors.New("managed-agents max-budget-usd cannot be negative")
	}
	return nil
}

// Add registers (or replaces, by name) a node or Managed surface. Validation
// branches on Kind: an Outpost node validates URL + token exactly as before;
// a Managed surface (KindManaged) validates CredentialRef/EnvironmentID
// instead and never touches BaseURL/Token (it has no web API of its
// own -- internal/managedagents reaches Anthropic's API directly). Replace-
// by-name makes re-adding to rotate a credential/URL/token idempotent.
func Add(n Node) error {
	if err := ValidateName(n.Name); err != nil {
		return err
	}
	if n.Kind == KindManaged {
		n.AgentID = strings.TrimSpace(n.AgentID)
		if err := validateManagedNode(n); err != nil {
			return err
		}
		n.BaseURL, n.Token = "", ""
	} else {
		n.Kind = KindOutpostNode // normalize any unrecognized Kind to the known default
		norm, err := NormalizeURL(n.BaseURL)
		if err != nil {
			return err
		}
		n.BaseURL = norm
		if strings.TrimSpace(n.Token) == "" {
			return errors.New("node token is empty (the node requires a bearer token)")
		}
		if n.Slots < 0 {
			return errors.New("node slots cannot be negative")
		}
		if n.Pin != "" {
			if u, err := url.Parse(norm); err != nil || u.Scheme != "https" {
				return errors.New("a certificate pin applies only to an https:// node URL")
			}
			if _, err := tlscert.ParsePin(n.Pin); err != nil {
				return err
			}
		}
	}
	if n.AddedAt.IsZero() {
		n.AddedAt = time.Now().UTC()
	}
	release, err := store.Lock(Path())
	if err != nil {
		return err
	}
	defer release()
	ns, err := load()
	if err != nil {
		return err
	}
	replaced := false
	for i := range ns.Nodes {
		if ns.Nodes[i].Name == n.Name {
			ns.Nodes[i] = n
			replaced = true
			break
		}
	}
	if !replaced {
		ns.Nodes = append(ns.Nodes, n)
	}
	return save(ns)
}

// LinkManagedAgent links a successful create response to an existing Managed
// surface. Reloading the store here preserves other surfaces and the target's
// current budget and registration timestamp. A removed or reconfigured target
// must not receive a response created for an earlier surface configuration.
// The existing save ceiling and atomic writer apply.
func LinkManagedAgent(target Node, agentID string) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("managed-agents create response has no agent id; fleet registration is unchanged")
	}
	release, err := store.Lock(Path())
	if err != nil {
		return err
	}
	defer release()
	ns, err := load()
	if err != nil {
		return err
	}
	for i := range ns.Nodes {
		if ns.Nodes[i].Name != target.Name {
			continue
		}
		current := ns.Nodes[i]
		if !current.IsManaged() {
			return fmt.Errorf("fleet surface %q is no longer a managed-agents surface", target.Name)
		}
		if current.CredentialRef != target.CredentialRef || current.EnvironmentID != target.EnvironmentID || current.AgentID != target.AgentID {
			return fmt.Errorf("managed-agents fleet surface %q changed while the agent was being created; registration is unchanged", target.Name)
		}
		ns.Nodes[i].AgentID = agentID
		return save(ns)
	}
	return fmt.Errorf("managed-agents fleet surface %q is no longer registered", target.Name)
}

// Remove unregisters a node by name; reports whether it existed.
func Remove(name string) (bool, error) {
	release, err := store.Lock(Path())
	if err != nil {
		return false, err
	}
	defer release()
	ns, err := load()
	if err != nil {
		return false, err
	}
	out := ns.Nodes[:0]
	found := false
	for _, n := range ns.Nodes {
		if n.Name == name {
			found = true
			continue
		}
		out = append(out, n)
	}
	if !found {
		return false, nil
	}
	ns.Nodes = out
	return true, save(ns)
}

// --- run-id namespacing ---

// NamespaceRunID prefixes a node-local run id with its node name.
func NamespaceRunID(node, runID string) string { return node + Sep + runID }

// SplitRunID splits "<node>:<run_id>" on the FIRST separator. ok is false for a
// bare (local) id with no separator. Node names can't contain Sep (ValidateName),
// so the first separator is always the boundary.
func SplitRunID(id string) (node, runID string, ok bool) {
	i := strings.Index(id, Sep)
	if i <= 0 || i == len(id)-1 {
		return "", "", false
	}
	return id[:i], id[i+1:], true
}

// --- HTTP aggregation ---

// wire types mirror the node's /api/queue response (cmd/commandem webQueueResponse
// / webRunJSON). Only the fields the Mac's queue needs are decoded; receipts are
// left opaque (not folded in v1).
type wireRun struct {
	RunID     string `json:"run_id"`
	Account   string `json:"account"`
	Project   string `json:"project"`
	Task      string `json:"task"`
	Phase     string `json:"phase"`
	Kind      string `json:"kind"`
	Err       string `json:"err"`
	OutTokens int64  `json:"out_tokens"`
	StartedAt string `json:"started_at"`
	Live      string `json:"live"`
	// SwarmID / SwarmWorker join a node-hosted worker to its swarm (S11).
	// Additive on the wire: an older node omits them and they decode empty.
	SwarmID     string `json:"swarm_id"`
	SwarmWorker string `json:"swarm_worker"`
}

// wireReceipt mirrors the node's /api/queue "receipts" entries (agents.Receipt
// on the node side). Only the fields the Mac's activity feed needs are decoded.
type wireReceipt struct {
	Account    string  `json:"account"`
	Project    string  `json:"project"`
	Task       string  `json:"task"`
	Kind       string  `json:"kind"`
	Reason     string  `json:"reason"`
	CostUSD    float64 `json:"cost_usd"`
	Branch     string  `json:"branch"`
	DiffStat   string  `json:"diff_stat"`
	FinishedAt string  `json:"finished_at"`
}

type wireQueue struct {
	Runs      []wireRun     `json:"runs"`
	Receipts  []wireReceipt `json:"receipts"`
	Readiness Readiness     `json:"readiness"`
}

// RemoteRun is one run pulled from a node, ready to fold into the Mac's queue.
type RemoteRun struct {
	Node      string
	RunID     string // node-local id (namespace with NamespaceRunID for display)
	Account   string
	Project   string
	Task      string
	Phase     string
	Kind      string
	Err       string
	Live      string
	OutTokens int64
	StartedAt time.Time
	// SwarmID / SwarmWorker are the node's raw stamp linking this run to a
	// swarm; the execsurface fold-in validates them before use.
	SwarmID     string
	SwarmWorker string
}

// RemoteReceipt is one FINISHED-run receipt pulled from a node, ready to fold
// into the Mac's activity feed (the read-only "one queue, one attention view"
// completion: the Mac sees a node's finished work, not just its live runs).
type RemoteReceipt struct {
	Node       string
	Account    string
	Project    string
	Task       string
	Kind       string
	Reason     string
	CostUSD    float64
	Branch     string
	DiffStat   string
	FinishedAt time.Time
}

// FanoutLimit bounds concurrent node pulls.
const FanoutLimit = 8

// nodeTimeout is the per-node HTTP deadline: a slow/dead node must not stall the
// local queue.
const nodeTimeout = 5 * time.Second

// maxQueueBytes caps a node's /api/queue response so a compromised or buggy
// node (still holding a valid token) can't drive unbounded allocation on the
// Mac / long-lived web server. A real queue payload is kilobytes; 4 MiB is
// generous headroom.
const maxQueueBytes = 4 << 20

// FetchRuns pulls `GET {node}/api/queue` from every node concurrently, bounded
// and per-node time-boxed. It is offline-tolerant: a node that errors is
// reported in the returned map and simply contributes no runs. The runs slice
// carries node-local ids in RunID (namespace at the display layer).
func FetchRuns(ctx context.Context, nodes []Node) ([]RemoteRun, map[string]error) {
	var (
		mu   sync.Mutex
		runs []RemoteRun
		errs = map[string]error{}
	)
	if len(nodes) == 0 {
		return nil, errs
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(FanoutLimit)
	for _, n := range nodes {
		n := n
		g.Go(func() error {
			got, err := fetchOne(gctx, n)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[n.Name] = err
				return nil // one bad node never fails the group
			}
			runs = append(runs, got...)
			return nil
		})
	}
	_ = g.Wait()
	return runs, errs
}

// FetchReadiness pulls each node's evidence-backed provider readiness. It is
// intentionally separate from HTTP reachability and never invokes a provider.
func FetchReadiness(ctx context.Context, nodes []Node) (map[string]Readiness, map[string]error) {
	ready := make(map[string]Readiness, len(nodes))
	errs := map[string]error{}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(FanoutLimit)
	for _, n := range nodes {
		n := n
		g.Go(func() error {
			q, err := fetchQueue(gctx, n)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[n.Name] = err
				return nil
			}
			if q.Readiness.Status == "" {
				q.Readiness.Status = ReadinessUnknown
			}
			ready[n.Name] = q.Readiness
			return nil
		})
	}
	_ = g.Wait()
	return ready, errs
}

var httpClient = &http.Client{Timeout: nodeTimeout}

var (
	pinnedMu      sync.Mutex
	pinnedClients = map[string]*http.Client{}
)

// clientFor returns the client for a node: the shared one, or, when the node
// carries a pin, one that accepts only the key with that pin. A malformed pin
// yields a client that fails every request rather than falling back to
// ordinary trust.
func clientFor(n Node) *http.Client {
	if n.Pin == "" {
		return httpClient
	}
	pinnedMu.Lock()
	defer pinnedMu.Unlock()
	if c, ok := pinnedClients[n.Pin]; ok {
		return c
	}
	cfg, err := tlscert.ClientConfig(n.Pin)
	var c *http.Client
	if err != nil {
		c = &http.Client{Transport: failingTransport{err}, Timeout: nodeTimeout}
	} else {
		c = &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: nodeTimeout}
	}
	pinnedClients[n.Pin] = c
	return c
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

// fetchQueue pulls + decodes a node's /api/queue once (runs AND receipts live in
// the SAME response), so FetchRuns and FetchReceipts share one round-trip each.
func fetchQueue(ctx context.Context, n Node) (wireQueue, error) {
	cctx, cancel := context.WithTimeout(ctx, nodeTimeout)
	defer cancel()
	var q wireQueue
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, n.BaseURL+"/api/queue", nil)
	if err != nil {
		return q, err
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	resp, err := clientFor(n).Do(req)
	if err != nil {
		return q, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return q, errors.New("unauthorized (check the node token)")
	}
	if resp.StatusCode != http.StatusOK {
		return q, fmt.Errorf("node returned %s", resp.Status)
	}
	// Cap the body: a node is a remote host we treat as offline-tolerant, so
	// treat an oversized response as a fault rather than buffering it whole.
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxQueueBytes)).Decode(&q); err != nil {
		return q, fmt.Errorf("decode /api/queue: %w", err)
	}
	return q, nil
}

func fetchOne(ctx context.Context, n Node) ([]RemoteRun, error) {
	q, err := fetchQueue(ctx, n)
	if err != nil {
		return nil, err
	}
	out := make([]RemoteRun, 0, len(q.Runs))
	for _, r := range q.Runs {
		rr := RemoteRun{
			Node: n.Name, RunID: r.RunID, Account: r.Account, Project: r.Project, Task: r.Task,
			Phase: r.Phase, Kind: r.Kind, Err: r.Err, Live: r.Live, OutTokens: r.OutTokens,
			SwarmID: r.SwarmID, SwarmWorker: r.SwarmWorker,
		}
		if r.StartedAt != "" {
			if t, e := time.Parse(time.RFC3339, r.StartedAt); e == nil {
				rr.StartedAt = t
			}
		}
		out = append(out, rr)
	}
	return out, nil
}

// FetchReceipts pulls each node's FINISHED-run receipts from `GET
// {node}/api/queue`, concurrently + per-node time-boxed, offline-tolerant (a bad
// node is reported in the map and contributes nothing) -- the SAME discipline as
// FetchRuns. The Node field is stamped so the activity fold-in can namespace the
// event; a receipt with no finished_at is dropped (an undated event can't sort).
func FetchReceipts(ctx context.Context, nodes []Node) ([]RemoteReceipt, map[string]error) {
	var (
		mu   sync.Mutex
		out  []RemoteReceipt
		errs = map[string]error{}
	)
	if len(nodes) == 0 {
		return nil, errs
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(FanoutLimit)
	for _, n := range nodes {
		n := n
		g.Go(func() error {
			q, err := fetchQueue(gctx, n)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[n.Name] = err
				return nil // one bad node never fails the group
			}
			for _, rc := range q.Receipts {
				if rc.FinishedAt == "" {
					continue
				}
				t, e := time.Parse(time.RFC3339, rc.FinishedAt)
				if e != nil {
					// RFC3339Nano is what receipts serialize with; try it too.
					if t, e = time.Parse(time.RFC3339Nano, rc.FinishedAt); e != nil {
						continue
					}
				}
				out = append(out, RemoteReceipt{
					Node: n.Name, Account: rc.Account, Project: rc.Project, Task: rc.Task, Kind: rc.Kind,
					Reason: rc.Reason, CostUSD: rc.CostUSD, Branch: rc.Branch,
					DiffStat: rc.DiffStat, FinishedAt: t,
				})
			}
			return nil
		})
	}
	_ = g.Wait()
	return out, errs
}

// KillRemote sends a targeted kill to a node's dispatch surface:
// POST {node}/api/dispatch {"action":"kill","flags":{"run":"<runID>"}}. runID
// is the NODE-LOCAL id (already un-namespaced by the caller). The node enforces
// its own run-id validation + --allow-dispatch gate.
func KillRemote(ctx context.Context, n Node, runID string) error {
	cctx, cancel := context.WithTimeout(ctx, nodeTimeout)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"action": "kill",
		"flags":  map[string]string{"run": runID},
	})
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, n.BaseURL+"/api/dispatch", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := clientFor(n).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("unauthorized (check the node token)")
	}
	if resp.StatusCode == http.StatusForbidden {
		return errors.New("node refused dispatch (start it with --allow-dispatch)")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("node returned %s", resp.Status)
	}
	return dispatchResult(resp.Body)
}

// EnqueueRemote STAGES an agent task on a node over its dispatch surface:
// POST {node}/api/dispatch {"action":"enqueue","project":P,"flags":{"task":T}}.
// It is the deliberate, bounded completion of fleet aggregation: the Mac already
// SEES (queue fold-in) and STOPS (KillRemote) a node's runs; this lets it PUSH
// new work too -- but ONLY the safest rung. enqueue STAGES a durable AgentRun
// (phase queued) and executes NOTHING; the node's own runner runs it later,
// under the node's guardrails (denylist floor, quota-gating, plan-only unless
// the node opted into --auto-execute). So this is NOT "a bearer token as a
// remote shell": no free-form command, no immediate execution, same gated
// endpoint the phone already uses. project + task are validated node-side (the
// node rejects a "-"-prefixed project/task as argument injection); we send them
// as-is. The node enforces its own --allow-dispatch gate + token.
func EnqueueRemote(ctx context.Context, n Node, project, task string) error {
	cctx, cancel := context.WithTimeout(ctx, nodeTimeout)
	defer cancel()
	q, err := fetchQueue(cctx, n)
	if err != nil {
		return fmt.Errorf("check node readiness: %w", err)
	}
	if q.Readiness.Status == ReadinessBlocked {
		provider := q.Readiness.Provider
		if provider == "" {
			provider = "provider"
		}
		return fmt.Errorf("node is reachable but %s is not runnable: %s; repair the node credential and complete one successful run to clear this evidence", provider, q.Readiness.Reason)
	}
	body, _ := json.Marshal(map[string]any{
		"action":  "enqueue",
		"project": project,
		"flags":   map[string]string{"task": task},
	})
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, n.BaseURL+"/api/dispatch", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := clientFor(n).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("unauthorized (check the node token)")
	}
	if resp.StatusCode == http.StatusForbidden {
		return errors.New("node refused dispatch (start it with --allow-dispatch)")
	}
	if resp.StatusCode == http.StatusBadRequest {
		return errors.New("node rejected the enqueue (empty or flag-like project/task)")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("node returned %s", resp.Status)
	}
	return dispatchResult(resp.Body)
}

// DispatchOpStart triggers authorize+dispatch of an ALREADY-STAGED operation
// on a node, over its own gated dispatch surface:
// POST {node}/api/dispatch {"action":"op-start","flags":{"op":"<opID>"}}.
//
// This is the Mac-triggered remote op-start synergy (theater synergy #6,
// "Operations on the Outpost", option B in
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 6;
// owner decision 2026-10-29). It deliberately moves the line this package's
// own header comment used to draw unqualified ("Enqueueing work to a remote
// node is a bigger surface, deliberately left out of v1" was about work in
// general; this is immediate remote EXECUTION, which CLAUDE.md's fleet-
// aggregation section separately and explicitly held out of scope until
// now). See CLAUDE.md's scope-evolution entry for the full record.
//
// Unlike EnqueueRemote (which stages a brand-new task from text the Mac
// supplies), this triggers dispatch of an operation that must ALREADY exist
// in the NODE's own operation store -- planned and staged there (e.g. via
// `op plan --theater X --stage` run directly on the node, per
// docs/node-deploy.md's runbook, or a node operator's own prior `op start`).
// The Mac never creates, edits, or resolves the operation record itself:
// opID travels opaque, and it is the node's own `op start <id> --execute
// --yes --detach` (forced server-side by the dispatch handler) that does the
// real resolution, authorization, and dispatch. This is what keeps the
// surface plan-bound like conduct/execute: there is no "goal" or "task"
// field on this request at all, so a bare goal has nothing to be refused
// FOR -- the only payload is a reference to a plan that was already
// reviewed and staged.
//
// Same readiness pre-check as EnqueueRemote (a node whose provider evidence
// shows it can't actually run anything refuses before the dispatch call,
// rather than triggering a dispatch doomed to fail on arrival), and the same
// --allow-dispatch + bearer-token gate the node already enforces for every
// dispatch action. The node's own RiskyToolDenylist floor, quota-gating, and
// `commandem kill` stop sentinel apply to the resulting dispatch exactly as
// they would to a locally-triggered `op start --execute` -- this call only
// reaches the SAME handler a node operator could already run by hand.
func DispatchOpStart(ctx context.Context, n Node, opID string) error {
	cctx, cancel := context.WithTimeout(ctx, nodeTimeout)
	defer cancel()
	q, err := fetchQueue(cctx, n)
	if err != nil {
		return fmt.Errorf("check node readiness: %w", err)
	}
	if q.Readiness.Status == ReadinessBlocked {
		provider := q.Readiness.Provider
		if provider == "" {
			provider = "provider"
		}
		return fmt.Errorf("node is reachable but %s is not runnable: %s; repair the node credential and complete one successful run to clear this evidence", provider, q.Readiness.Reason)
	}
	body, _ := json.Marshal(map[string]any{
		"action": "op-start",
		"flags":  map[string]string{"op": opID},
	})
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, n.BaseURL+"/api/dispatch", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := clientFor(n).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("unauthorized (check the node token)")
	}
	if resp.StatusCode == http.StatusForbidden {
		return errors.New("node refused dispatch (start it with --allow-dispatch)")
	}
	if resp.StatusCode == http.StatusBadRequest {
		return errors.New("node rejected the op-start (invalid or unknown operation id on the node)")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("node returned %s", resp.Status)
	}
	return dispatchResult(resp.Body)
}

// HTTP success only confirms transport delivery. The node's command may have
// failed and returned the historical HTTP 200 {ok:false,error:...} envelope.
func dispatchResult(body io.Reader) error {
	var result struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	decoder := json.NewDecoder(io.LimitReader(body, 1024*1024))
	if err := decoder.Decode(&result); err != nil {
		return fmt.Errorf("node dispatch outcome unreadable: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("node dispatch outcome has trailing or unreadable data")
	}
	if result.Error != "" {
		return fmt.Errorf("node dispatch failed: %s", result.Error)
	}
	if result.OK == nil || !*result.OK {
		return errors.New("node dispatch did not confirm success (ok:true missing)")
	}
	return nil
}
