package main

// mcp_remote.go is the remote MCP endpoint: Streamable HTTP, request/response
// only, serving exactly three read-only tool families (status, recall, board)
// and two resources (status, memory) to the holder of a scoped bearer token.
// The design and threat model are the remote mcp endpoint design note (internal); every
// choice the document left open is recorded in the "Build notes" section at
// the end of that file. In short, and always in the MORE RESTRICTIVE direction:
//
//   - Off by default. Nothing listens until `commandem mcp remote serve
//     --allow-dispatch` is run, and it binds 127.0.0.1 unless --listen names
//     another host AND --allow-external is given.
//   - Every request is authenticated (no unauthenticated mode). A token is
//     minted once, stored hash-only (0600), never logged, never in a URL.
//   - A token is always scoped to a named, non-empty project set. "*" is
//     refused at mint and ignored on read; a token with no scope record is
//     refused (fail closed), the inverse of stdio's open default.
//   - The tool set is a separate, narrower constant than stdio's, and the same
//     hard floor (mcpHardExcludedTools, plugin_* prefix) is applied on top.
//   - The per-token allowlist is installed for the duration of one request
//     under a mutex, never shared with another request, because the tool
//     bodies read the package-level activeMCPAllowlist. A server process never
//     also runs the stdio server, so nothing else writes that variable.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/mcp"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	remoteMCPDefaultListen = "127.0.0.1:7376"
	remoteMCPPath          = "/mcp"
	remoteMCPMaxBody       = 64 << 10 // one JSON-RPC request; real ones are a few hundred bytes
	remoteMCPRatePerMin    = 120      // per token id, applied after authentication
	remoteMCPFailPerMin    = 30       // failed authentications per source IP
	remoteMCPTokenPrefix   = "cmdmcp_"
	remoteMCPSchema        = 1
)

// remoteMCPDisclosure is printed wherever the endpoint is enabled or a token
// is minted, so the exposure is never silent.
const remoteMCPDisclosure = "remote MCP endpoint: serves commandem_status, commandem_recall and commandem_board " +
	"(read only) and the status and memory resources, limited to each token's projects, to any holder of a valid " +
	"token. Status, memory and board text leave this machine. It binds loopback unless you opt out; any other " +
	"bind needs TLS (--tls-cert/--tls-key) or an explicit --insecure-http. Revoke with `commandem mcp remote revoke <name>`."

// mcpRemoteDefaultTools is the ONLY tool set the remote endpoint can ever
// serve. It is deliberately a separate constant from the stdio default so the
// two can diverge, and diverge by default (design doc 2.1, 5.1).
var mcpRemoteDefaultTools = map[string]bool{
	"commandem_status": true,
	"commandem_recall": true,
	"commandem_board":  true,
}

// mcpRemoteDefaultResources are the only resources listed or readable.
var mcpRemoteDefaultResources = map[string]bool{
	mcpURIStatus: true,
	mcpURIMemory: true,
}

// ----- token store -----------------------------------------------------

// RemoteMCPToken is one minted credential. Only the hash of the secret is
// persisted. Projects must be a non-empty set of concrete project names.
type RemoteMCPToken struct {
	Name      string     `json:"name"`
	TokenHash string     `json:"token_hash"`
	Projects  []string   `json:"projects"`
	Tools     []string   `json:"tools,omitempty"` // subset of mcpRemoteDefaultTools; empty = all three
	Created   time.Time  `json:"created"`
	Expires   *time.Time `json:"expires,omitempty"` // optional --ttl
}

type remoteMCPStore struct {
	SchemaVersion int              `json:"schema_version"`
	Tokens        []RemoteMCPToken `json:"tokens"`
}

func remoteMCPTokensPath() string { return support.Path("mcp_remote_tokens.json") }

func loadRemoteMCPTokens() (*remoteMCPStore, error) {
	path := remoteMCPTokensPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &remoteMCPStore{SchemaVersion: remoteMCPSchema}, nil
		}
		return nil, err
	}
	var st remoteMCPStore
	if err := json.Unmarshal(data, &st); err != nil {
		// Quarantine, read as empty: an empty store authenticates nobody.
		_, _ = store.QuarantineCorrupt(path)
		return &remoteMCPStore{SchemaVersion: remoteMCPSchema}, nil
	}
	if st.SchemaVersion == 0 {
		st.SchemaVersion = remoteMCPSchema
	}
	return &st, nil
}

func saveRemoteMCPTokens(st *remoteMCPStore) error {
	if st.SchemaVersion > remoteMCPSchema {
		return fmt.Errorf("mcp_remote_tokens.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
			st.SchemaVersion, remoteMCPSchema)
	}
	st.SchemaVersion = remoteMCPSchema
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(remoteMCPTokensPath(), append(data, '\n'), 0o600)
}

var remoteMCPNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// normalizeRemoteTools lowercases and prefixes names, keeping only tools in
// the remote default set that are not hard-excluded. unknown reports names
// dropped so mint can refuse loudly instead of silently narrowing.
func normalizeRemoteTools(in []string) (kept, unknown []string) {
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "commandem_") && !strings.HasPrefix(t, mcpPluginToolPrefix) {
			t = "commandem_" + t
		}
		if !mcpRemoteDefaultTools[t] || mcpToolHardExcluded(t) {
			unknown = append(unknown, t)
			continue
		}
		if !seen[t] {
			seen[t] = true
			kept = append(kept, t)
		}
	}
	sort.Strings(kept)
	return kept, unknown
}

// allowlist builds the per-token policy, or nil when the token carries no
// usable project scope (the caller must then refuse: fail closed).
func (t RemoteMCPToken) allowlist() *mcpAllowlist {
	al := &mcpAllowlist{tools: map[string]bool{}, projects: map[string]bool{}, remote: true}
	tools, _ := normalizeRemoteTools(t.Tools)
	if len(tools) == 0 {
		if len(t.Tools) > 0 {
			// A hand-edited record that names tools but none survive
			// normalization must not widen to the full default set: fail closed.
			return nil
		}
		for name := range mcpRemoteDefaultTools {
			tools = append(tools, name)
		}
	}
	for _, name := range tools {
		al.tools[name] = true
	}
	for _, p := range t.Projects {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" || p == mcpAllowAllProjects {
			continue
		}
		al.projects[p] = true
	}
	if len(al.projects) == 0 {
		return nil
	}
	return al
}

func newRemoteMCPSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return remoteMCPTokenPrefix + hex.EncodeToString(b[:]), nil
}

// mintRemoteMCPToken validates and persists a new token, returning the secret
// exactly once. Duplicate names are refused (no silent suffixing: the name is
// what the owner revokes by).
func mintRemoteMCPToken(name string, projects, tools []string, ttl time.Duration, persist bool) (secret string, rec RemoteMCPToken, err error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !remoteMCPNameRE.MatchString(name) {
		return "", rec, fmt.Errorf("token name %q must be 1-64 chars of a-z 0-9 . _ - and start with a letter or digit", name)
	}
	var scope []string
	for _, p := range projects {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == mcpAllowAllProjects {
			return "", rec, errors.New(`a remote token cannot be fleet-wide ("*"): mint one token per project set`)
		}
		scope = append(scope, p)
	}
	if len(scope) == 0 {
		return "", rec, errors.New("--projects is required: a remote token is always scoped to named projects")
	}
	configs, lerr := registry.Load()
	if lerr != nil {
		return "", rec, lerr
	}
	registered := map[string]string{}
	for _, c := range configs {
		registered[strings.ToLower(c.Name)] = c.Name
	}
	var canon []string
	for _, p := range scope {
		real, ok := registered[strings.ToLower(p)]
		if !ok {
			return "", rec, fmt.Errorf("project %q is not registered (exact names only; see `commandem projects`)", p)
		}
		canon = append(canon, strings.ToLower(real))
	}
	sort.Strings(canon)
	kept, unknown := normalizeRemoteTools(tools)
	if len(unknown) > 0 {
		return "", rec, fmt.Errorf("tool(s) %s not allowed remotely; the remote set is status, recall, board", strings.Join(unknown, ", "))
	}
	if ttl < 0 {
		return "", rec, errors.New("--ttl must be positive")
	}
	rec = RemoteMCPToken{Name: name, Projects: dedupeStrings(canon), Tools: kept, Created: time.Now().UTC()}
	if ttl > 0 {
		exp := rec.Created.Add(ttl)
		rec.Expires = &exp
	}
	if !persist {
		return "", rec, nil
	}
	secret, err = newRemoteMCPSecret()
	if err != nil {
		return "", rec, err
	}
	rec.TokenHash = hashToken(secret)
	err = store.WithLock(remoteMCPTokensPath(), func() error {
		st, e := loadRemoteMCPTokens()
		if e != nil {
			return e
		}
		for _, t := range st.Tokens {
			if t.Name == name {
				return fmt.Errorf("a remote token named %q already exists (revoke it first)", name)
			}
		}
		st.Tokens = append(st.Tokens, rec)
		return saveRemoteMCPTokens(st)
	})
	if err != nil {
		return "", RemoteMCPToken{}, err
	}
	return secret, rec, nil
}

func dedupeStrings(in []string) []string {
	var out []string
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func revokeRemoteMCPToken(name string) (found bool, err error) {
	name = strings.ToLower(strings.TrimSpace(name))
	err = store.WithLock(remoteMCPTokensPath(), func() error {
		st, e := loadRemoteMCPTokens()
		if e != nil {
			return e
		}
		kept := st.Tokens[:0]
		for _, t := range st.Tokens {
			if t.Name == name {
				found = true
				continue
			}
			kept = append(kept, t)
		}
		if !found {
			return nil
		}
		st.Tokens = kept
		return saveRemoteMCPTokens(st)
	})
	return
}

// authenticateRemoteMCP finds the token whose hash matches raw. It reads the
// store on every call (small file, behind the rate limiter), so a revoke takes
// effect on the very next request with no restart. It compares against every
// entry in constant time, skips expired entries, and refuses a token with no
// usable scope.
func authenticateRemoteMCP(raw string, now time.Time) (RemoteMCPToken, bool) {
	if raw == "" {
		return RemoteMCPToken{}, false
	}
	st, err := loadRemoteMCPTokens()
	if err != nil {
		return RemoteMCPToken{}, false
	}
	want := hashToken(raw)
	var hit RemoteMCPToken
	found := false
	for _, t := range st.Tokens {
		if subtle.ConstantTimeCompare([]byte(t.TokenHash), []byte(want)) == 1 {
			hit, found = t, true
		}
	}
	if !found {
		return RemoteMCPToken{}, false
	}
	if hit.Expires != nil && !now.Before(*hit.Expires) {
		return RemoteMCPToken{}, false
	}
	if hit.allowlist() == nil {
		return RemoteMCPToken{}, false
	}
	return hit, true
}

// ----- HTTP handler ----------------------------------------------------

type remoteMCPServer struct {
	allowDispatch bool
	origin        string       // the one Origin value allowed; "" means any Origin header is refused
	limiter       *rateLimiter // authenticated traffic, keyed by token name
	failLimiter   *rateLimiter // failed authentications, keyed by source IP
	now           func() time.Time
	callMu        sync.Mutex // serializes the process-global allowlist swap
}

func newRemoteMCPServer(allowDispatch bool, origin string) *remoteMCPServer {
	return &remoteMCPServer{
		allowDispatch: allowDispatch,
		origin:        strings.TrimSpace(origin),
		limiter:       newRateLimiter(remoteMCPRatePerMin),
		failLimiter:   newRateLimiter(remoteMCPFailPerMin),
		now:           time.Now,
	}
}

func remoteMCPError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *remoteMCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != remoteMCPPath {
		remoteMCPError(w, http.StatusNotFound, "not found")
		return
	}
	// Authenticate first: an unauthenticated caller learns nothing from the
	// disabled or Origin gates. Failures are charged to the source IP only
	// (behind a tunnel every client shares one address, so a flood without a
	// valid token must never spend a real token's budget); a valid token is
	// limited by its own id.
	tok, ok := authenticateRemoteMCP(bearerToken(r), s.now())
	if !ok {
		if !s.failLimiter.allow(webRemoteIP(r), s.now()) {
			w.Header().Set("Retry-After", "60")
			remoteMCPError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="commandem-mcp"`)
		remoteMCPError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !s.limiter.allow("token:"+tok.Name, s.now()) {
		w.Header().Set("Retry-After", "60")
		remoteMCPError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	if !s.allowDispatch {
		remoteMCPError(w, http.StatusForbidden, "remote MCP is disabled: start with `commandem mcp remote serve --allow-dispatch`")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && (s.origin == "" || !strings.EqualFold(o, s.origin)) {
		remoteMCPError(w, http.StatusForbidden, "origin not allowed")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		remoteMCPError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !mcp.IsSupportedProtocol(v) {
		remoteMCPError(w, http.StatusBadRequest, "unsupported MCP-Protocol-Version")
		return
	}
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		remoteMCPError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}
	if r.ContentLength > remoteMCPMaxBody {
		remoteMCPError(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, remoteMCPMaxBody))
	if err != nil {
		remoteMCPError(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	resp := s.dispatch(r.Context(), tok, body)
	if resp == nil { // notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(resp)
}

// dispatch runs one JSON-RPC message under tok's allowlist. The tool bodies
// read activeMCPAllowlist, so it is installed for exactly this call under a
// mutex and restored after, making cross-request scope bleed impossible.
func (s *remoteMCPServer) dispatch(ctx context.Context, tok RemoteMCPToken, body []byte) *mcp.Response {
	al := tok.allowlist()
	if al == nil {
		return &mcp.Response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &mcp.RPCError{Code: -32600, Message: "token has no scope"}}
	}
	s.callMu.Lock()
	defer s.callMu.Unlock()
	prev := activeMCPAllowlist
	activeMCPAllowlist = al
	defer func() { activeMCPAllowlist = prev }()
	return mcp.HandleRequest(ctx, body, remoteMCPHandlers(al))
}

func remoteMCPHandlers(al *mcpAllowlist) mcp.Handlers {
	allow := func(name string) bool { return mcpRemoteDefaultTools[name] && mcpToolAllowed(al, name) }
	return mcp.Handlers{
		Name:    "commandem",
		Version: resolveVersion(),
		ListTools: func() []mcpToolDef {
			var out []mcpToolDef
			for _, d := range mcpToolDefinitions() {
				if allow(d.Name) {
					out = append(out, d)
				}
			}
			return out
		},
		ListPrompts: func() []mcp.PromptDef { return []mcp.PromptDef{} },
		CallTool:    mcpDispatchTool,
		AllowTool:   allow,
		GetPrompt: func(name string, _ map[string]string) (mcp.PromptGetResult, *mcp.RPCError) {
			return mcp.PromptGetResult{}, &mcp.RPCError{Code: -32601, Message: "method not found: prompts/get"}
		},
		ListResources: func() []mcpResourceDef {
			var out []mcpResourceDef
			for _, d := range mcpFilterResourceDefs(al, mcpResourceDefinitions()) {
				if mcpRemoteDefaultResources[d.URI] {
					out = append(out, d)
				}
			}
			return out
		},
		ReadResource: func(uri string) (mcpResourceRead, *rpcError) {
			if !mcpRemoteDefaultResources[uri] {
				// Identical to an unknown URI: no "forbidden" oracle.
				return mcpResourceRead{}, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown resource: %s", uri)}
			}
			return mcpReadResource(uri)
		},
	}
}

// ----- CLI: commandem mcp remote add|ls|revoke|serve --------------------

func remoteMCPSelfGateRefused(action string) bool {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintf(os.Stderr, "commandem: `mcp remote %s` is refused inside an unattended agent run or a plugin-invoked commandem -- a run must not mint or open its own remote access. Run it yourself.\n", action)
		return true
	}
	return false
}

// remoteMCPExposureError decides whether a bind is acceptable. The bearer
// token travels in every request, so a non-loopback bind needs TLS
// (--tls-cert and --tls-key) or the explicit, loudly disclosed
// --insecure-http opt-out.
func remoteMCPExposureError(loopback, allowExternal, insecureHTTP, haveTLS bool) error {
	if loopback {
		return nil
	}
	if !allowExternal {
		return errors.New("refusing a non-loopback --listen: pass --allow-external to accept connections from other hosts")
	}
	if !haveTLS && !insecureHTTP {
		return errors.New("refusing --allow-external over plain HTTP: the bearer token would cross the network in the clear. " +
			"Serve TLS with --tls-cert and --tls-key, or pass --insecure-http to accept that risk (only behind a TLS-terminating tunnel you control)")
	}
	return nil
}

func remoteMCPLoopback(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func cmdMCPRemote(cmd *cobra.Command, args []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 1
	}
	if len(args) == 0 {
		return fail("`mcp remote` needs add, ls, revoke or serve")
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	dry, _ := cmd.Flags().GetBool("dry-run")
	emit := func(v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
	}
	switch args[0] {
	case "ls", "list":
		st, err := loadRemoteMCPTokens()
		if err != nil {
			return fail("%v", err)
		}
		type row struct {
			Name     string     `json:"name"`
			Projects []string   `json:"projects"`
			Tools    []string   `json:"tools"`
			Created  time.Time  `json:"created"`
			Expires  *time.Time `json:"expires,omitempty"`
			Expired  bool       `json:"expired"`
		}
		rows := []row{}
		now := time.Now()
		for _, t := range st.Tokens {
			tools, _ := normalizeRemoteTools(t.Tools)
			if len(tools) == 0 {
				for n := range mcpRemoteDefaultTools {
					tools = append(tools, n)
				}
				sort.Strings(tools)
			}
			rows = append(rows, row{t.Name, t.Projects, tools, t.Created, t.Expires, t.Expires != nil && !now.Before(*t.Expires)})
		}
		if jsonOut {
			emit(map[string]any{"tokens": rows, "disclosure": remoteMCPDisclosure})
			return 0
		}
		if len(rows) == 0 {
			fmt.Println("no remote MCP tokens")
		}
		for _, r := range rows {
			exp := "never expires"
			if r.Expires != nil {
				exp = "expires " + r.Expires.Format(time.RFC3339)
				if r.Expired {
					exp = "EXPIRED"
				}
			}
			fmt.Printf("%s  projects=%s  tools=%s  %s\n", r.Name, strings.Join(r.Projects, ","), strings.Join(r.Tools, ","), exp)
		}
		return 0
	case "add":
		if remoteMCPSelfGateRefused("add") {
			return 1
		}
		if len(args) != 2 {
			return fail("usage: commandem mcp remote add <name> --projects p1,p2 [--tools status,recall,board] [--ttl 720h] [--dry-run]")
		}
		projects, _ := cmd.Flags().GetString("projects")
		tools, _ := cmd.Flags().GetString("tools")
		ttlStr, _ := cmd.Flags().GetString("ttl")
		var ttl time.Duration
		if ttlStr != "" {
			d, err := time.ParseDuration(ttlStr)
			if err != nil || d <= 0 {
				return fail("--ttl must be a positive duration such as 720h")
			}
			ttl = d
		}
		secret, rec, err := mintRemoteMCPToken(args[1], strings.Split(projects, ","), strings.Split(tools, ","), ttl, !dry)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Fprintln(os.Stderr, "commandem: "+remoteMCPDisclosure)
		if jsonOut {
			out := map[string]any{"remote_token": map[string]any{
				"name": rec.Name, "projects": rec.Projects, "tools": rec.Tools, "expires": rec.Expires, "dry_run": dry,
			}, "disclosure": remoteMCPDisclosure}
			if !dry {
				out["remote_token"].(map[string]any)["token"] = secret
			}
			emit(out)
			return 0
		}
		if dry {
			fmt.Printf("dry run: would mint remote MCP token %q for projects %s (nothing written)\n", rec.Name, strings.Join(rec.Projects, ","))
			return 0
		}
		fmt.Fprintln(os.Stderr, "commandem: this token is shown once and is not stored; paste it into the client's secret store now.")
		fmt.Println(secret)
		return 0
	case "revoke":
		if remoteMCPSelfGateRefused("revoke") {
			return 1
		}
		if len(args) != 2 {
			return fail("usage: commandem mcp remote revoke <name> [--yes]")
		}
		if yes, _ := cmd.Flags().GetBool("yes"); !yes && !dry {
			fmt.Fprintf(os.Stderr, "Revoke remote MCP token %q? [y/N] ", args[1])
			if !confirmYes() {
				return fail("not revoked")
			}
		}
		if dry {
			fmt.Printf("dry run: would revoke %q\n", args[1])
			return 0
		}
		found, err := revokeRemoteMCPToken(args[1])
		if err != nil {
			return fail("%v", err)
		}
		if !found {
			return fail("no remote token named %q", args[1])
		}
		if jsonOut {
			emit(map[string]any{"revoked": args[1]})
		} else {
			fmt.Printf("revoked %s\n", args[1])
		}
		return 0
	case "serve":
		return cmdMCPRemoteServe(cmd, jsonOut, dry)
	}
	return fail("unknown `mcp remote` action %q (add, ls, revoke, serve)", args[0])
}

func cmdMCPRemoteServe(cmd *cobra.Command, jsonOut, dry bool) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 1
	}
	if remoteMCPSelfGateRefused("serve") {
		return 1
	}
	listen, _ := cmd.Flags().GetString("listen")
	if listen == "" {
		listen = remoteMCPDefaultListen
	}
	allowDispatch, _ := cmd.Flags().GetBool("allow-dispatch")
	allowExternal, _ := cmd.Flags().GetBool("allow-external")
	origin, _ := cmd.Flags().GetString("origin")
	tlsCert, _ := cmd.Flags().GetString("tls-cert")
	tlsKey, _ := cmd.Flags().GetString("tls-key")
	insecureHTTP, _ := cmd.Flags().GetBool("insecure-http")
	if (tlsCert == "") != (tlsKey == "") {
		return fail("--tls-cert and --tls-key must be given together")
	}
	loopback := remoteMCPLoopback(listen)
	if !allowDispatch {
		return fail("the remote MCP endpoint is off unless started with --allow-dispatch (it exposes fleet status, memory and board text beyond this process)")
	}
	if err := remoteMCPExposureError(loopback, allowExternal, insecureHTTP, tlsCert != ""); err != nil {
		return fail("%v (listen %s)", err, listen)
	}
	if !loopback && tlsCert == "" {
		fmt.Fprintln(os.Stderr, "commandem: WARNING --insecure-http: the bearer token is sent over plain HTTP; anyone on the path can read and reuse it.")
	}
	st, err := loadRemoteMCPTokens()
	if err != nil {
		return fail("%v", err)
	}
	tools := []string{}
	for n := range mcpRemoteDefaultTools {
		tools = append(tools, n)
	}
	sort.Strings(tools)
	if dry {
		if jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"remote_mcp_server": map[string]any{
				"listen": listen, "loopback": loopback, "allow_external": allowExternal, "tls": tlsCert != "", "insecure_http": insecureHTTP, "tokens": len(st.Tokens),
				"tools": tools, "origin": origin, "dry_run": true,
			}, "disclosure": remoteMCPDisclosure}, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("dry run: would serve %s on %s (loopback=%v, tokens=%d)\n", remoteMCPPath, listen, loopback, len(st.Tokens))
			fmt.Fprintln(os.Stderr, "commandem: "+remoteMCPDisclosure)
		}
		return 0
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fail("%v", err)
	}
	srv := &http.Server{
		Handler:           newRemoteMCPServer(allowDispatch, origin),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	fmt.Fprintln(os.Stderr, "commandem: "+remoteMCPDisclosure)
	scheme := "http"
	if tlsCert != "" {
		scheme = "https"
	}
	fmt.Fprintf(os.Stderr, "commandem: remote MCP listening on %s://%s%s (%d token(s))\n", scheme, ln.Addr().String(), remoteMCPPath, len(st.Tokens))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	var serveErr error
	if tlsCert != "" {
		serveErr = srv.ServeTLS(ln, tlsCert, tlsKey)
	} else {
		serveErr = srv.Serve(ln)
	}
	if err := serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fail("%v", err)
	}
	return 0
}
