package swarmmerge

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
)

// BranchRequest distinguishes a recorded claim from a fresh observation.
// Empty RecordedOID means unknown. It never becomes a recorded gate verdict.
type BranchRequest struct{ Ref, RecordedOID string }
type BranchObservationRequest struct {
	Repository RepositoryBinding
	Branches   []BranchRequest
}
type AdvertisedCheckout struct {
	Path, Head, Ref                  string
	Detached, Bare, Locked, Prunable bool
	LockedReason, PrunableReason     string
	PathState                        string
}
type BranchObservation struct {
	Ref, RecordedOID, ObservedOID, RefState, RecordedMatch, CheckoutState, Reason string
	Checkouts                                                                     []AdvertisedCheckout
}
type BranchObservationResult struct {
	Complete         bool
	Reason, TrunkOID string
	Branches         []BranchObservation
	Inventory        []AdvertisedCheckout
	MetadataBytes    int64
}

// ObserveBranches observes local immutable object names and Git's advertised
// checkouts. Complete is observation consistency, NEVER integration eligibility.
// It creates no checkout, executes no gate and reads no registry/run stores.
func ObserveBranches(ctx context.Context, request BranchObservationRequest) BranchObservationResult {
	return observeBranchesUsing(ctx, request, nil)
}

type branchObserver struct {
	request    BranchObservationRequest
	runner     branchReadRunner
	identities map[string]os.FileInfo
	left, read int64
}

func observeBranchesUsing(ctx context.Context, request BranchObservationRequest, injected branchReadRunner) (out BranchObservationResult) {
	out = BranchObservationResult{Reason: "invalid", Branches: []BranchObservation{}, Inventory: []AdvertisedCheckout{}}
	fail := func(reason string) BranchObservationResult {
		out.Complete = false
		out.Reason = reason
		for i := range out.Branches {
			out.Branches[i].ObservedOID = ""
			out.Branches[i].RefState = "unknown"
			out.Branches[i].RecordedMatch = "unknown"
			out.Branches[i].CheckoutState = "unknown"
			out.Branches[i].Reason = reason
		}
		return out
	}
	if !guardPlatformSupported() {
		return fail("unsupported_platform")
	}
	if ctx == nil {
		return fail("context_missing")
	}
	frozen, why := freezeBranchRequest(request)
	if why != "" {
		return fail(why)
	}
	for _, r := range frozen.Branches {
		out.Branches = append(out.Branches, BranchObservation{Ref: r.Ref, RecordedOID: r.RecordedOID, RefState: "unknown", RecordedMatch: "unknown", CheckoutState: "unknown", Checkouts: []AdvertisedCheckout{}})
	}
	ctx, cancel := context.WithTimeout(ctx, branchObserverLimits.total)
	defer cancel()
	git, why := newBranchGit(frozen.Repository.Primary)
	if why != "" {
		return fail(why)
	}
	var runner branchReadRunner = git
	if injected != nil {
		runner = injected
	}
	o := branchObserver{request: frozen, runner: runner, identities: map[string]os.FileInfo{}, left: branchObserverLimits.totalBytes}
	defer func() { out.MetadataBytes = o.read }()
	if why = o.primary(ctx); why != "" {
		return fail(why)
	}
	first, why := o.meta(ctx, "worktree", "list", "--porcelain", "-z")
	if why != "" {
		return fail(why)
	}
	inventory, why := parseBranchInventory(first, branchObserverLimits.records)
	if why != "" {
		return fail(why)
	}
	out.Inventory = inventory
	for i, r := range frozen.Branches {
		state, oid, why := o.reference(ctx, r.Ref)
		if why != "" {
			return fail(why)
		}
		row := &out.Branches[i]
		row.RefState = state
		row.ObservedOID = oid
		if r.RecordedOID != "" && state == "observed" {
			row.RecordedMatch = "mismatch"
			if oid == r.RecordedOID {
				row.RecordedMatch = "match"
			}
		}
		for _, entry := range inventory {
			if entry.Ref == r.Ref {
				row.Checkouts = append(row.Checkouts, entry)
			}
		}
		row.CheckoutState = branchCheckoutState(row.Checkouts)

	}
	second, why := o.meta(ctx, "worktree", "list", "--porcelain", "-z")
	if why != "" {
		return fail(why)
	}
	if !bytes.Equal(first, second) {
		return fail("inventory_changed")
	}
	for i, r := range frozen.Branches {
		state, oid, why := o.reference(ctx, r.Ref)
		if why != "" {
			return fail(why)
		}
		// Include missing→present and present→missing drift, not just nonempty OIDs.
		if out.Branches[i].ObservedOID != oid || out.Branches[i].RefState != state {
			return fail("ref_changed")
		}
	}
	if why = o.primary(ctx); why != "" {
		return fail(why)
	}
	out.Complete = true
	out.Reason = "observed"
	out.TrunkOID = frozen.Repository.TrunkOID
	return out
}
func freezeBranchRequest(r BranchObservationRequest) (BranchObservationRequest, string) {
	if len(r.Branches) > branchObserverLimits.refs {
		return r, "request_count_limit"
	}
	used := 0
	add := func(s string) bool {
		if len(s) > branchObserverLimits.requestBytes-used {
			return false
		}
		used += len(s)
		return true
	}
	for _, s := range []string{r.Repository.Project, r.Repository.Primary, r.Repository.CommonDir, r.Repository.TrunkRef, r.Repository.TrunkOID} {
		if !add(s) {
			return r, "request_size_limit"
		}
	}
	if r.Repository.Project == "" || !branchFullRef(r.Repository.TrunkRef) || !objectID(r.Repository.TrunkOID) {
		return r, "repository_binding_invalid"
	}
	for _, p := range []string{r.Repository.Primary, r.Repository.CommonDir} {
		if !branchDirectory(p) {
			return r, "repository_binding_invalid"
		}
	}
	f := BranchObservationRequest{Repository: r.Repository, Branches: []BranchRequest{}}
	f.Repository.TrunkOID = strings.ToLower(f.Repository.TrunkOID)
	seen := map[string]bool{}
	for _, v := range r.Branches {
		if !add(v.Ref) || !add(v.RecordedOID) {
			return r, "request_size_limit"
		}
		if !branchFullRef(v.Ref) || v.RecordedOID != "" && !objectID(v.RecordedOID) {
			return r, "branch_binding_invalid"
		}
		if seen[v.Ref] {
			return r, "duplicate_ref"
		}
		seen[v.Ref] = true
		v.RecordedOID = strings.ToLower(v.RecordedOID)
		f.Branches = append(f.Branches, v)
	}
	return f, ""
}
func branchFullRef(ref string) bool {
	if !strings.HasPrefix(ref, "refs/heads/") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".") || strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.Contains(ref, "//") {
		return false
	}
	for _, c := range []byte(ref) {
		if c <= 32 || c == 127 || strings.ContainsRune("~^:?*[\\", rune(c)) {
			return false
		}
	}
	for _, part := range strings.Split(ref, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
func branchDirectory(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "\x00\r\n") {
		return false
	}
	i, err := os.Lstat(path)
	if err != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved == path
}
func (o *branchObserver) identity(path string) string {
	i, err := os.Lstat(path)
	if err != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return "repository_identity_unknown"
	}
	if first, ok := o.identities[path]; ok {
		if !os.SameFile(first, i) {
			return "repository_identity_changed"
		}
	} else {
		o.identities[path] = i
	}
	return ""
}
func (o *branchObserver) readCommand(ctx context.Context, args ...string) branchReadReply {
	if ctx.Err() != nil {
		return branchReadReply{reason: "observation_canceled"}
	}
	cap := branchObserverLimits.commandBytes
	if o.left < cap {
		cap = o.left
	}
	if cap < 0 {
		return branchReadReply{reason: "metadata_total_limit"}
	}
	r := o.runner.run(ctx, cap, args...)
	o.left -= r.read
	o.read += r.read
	if r.reason == "" && (!r.started || !r.waited || !r.exitKnown) {
		r.reason = "observation_incomplete"
		r.data = nil
	}
	return r
}
func (o *branchObserver) meta(ctx context.Context, args ...string) ([]byte, string) {
	r := o.readCommand(ctx, args...)
	if r.reason != "" {
		return nil, r.reason
	}
	if r.exit != 0 {
		return nil, "git_observation_failed"
	}
	return r.data, ""
}
func (o *branchObserver) primary(ctx context.Context) string {
	r := o.request.Repository
	for _, p := range []string{r.Primary, r.CommonDir} {
		if why := o.identity(p); why != "" {
			return why
		}
	}
	for _, query := range []struct {
		args []string
		want string
	}{
		{[]string{"rev-parse", "--show-toplevel"}, r.Primary},
		{[]string{"rev-parse", "--path-format=absolute", "--git-common-dir"}, r.CommonDir},
		{[]string{"rev-parse", "--absolute-git-dir"}, r.CommonDir},
		{[]string{"symbolic-ref", "--quiet", "HEAD"}, r.TrunkRef},
		{[]string{"rev-parse", "--verify", "HEAD^{commit}"}, r.TrunkOID},
	} {
		b, why := o.meta(ctx, query.args...)
		if why != "" {
			return why
		}
		if string(b) != query.want+"\n" {
			return "repository_binding_drift"
		}
	}
	return ""
}
func (o *branchObserver) reference(ctx context.Context, ref string) (string, string, string) {
	// Resolving a ref pathname is insufficient on case-folding filesystems.
	// Enumerate the stored full name and compare EXACT bytes, never an alias.
	raw, why := o.meta(ctx, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(objecttype)%00", ref)
	if why != "" {
		return "unknown", "", why
	}
	oid, kind, why := parseObservedBranchRef(raw, ref, branchObserverLimits.records)
	if why != "" {
		return "unknown", "", why
	}
	if oid == "" {
		return "missing", "", ""
	}
	if kind != "commit" {
		return "invalid", oid, "ref_not_commit"
	}
	observed, why := o.meta(ctx, "cat-file", "-t", oid)
	if why != "" {
		return "unknown", "", why
	}
	if string(observed) != "commit\n" {
		return "invalid", oid, "ref_not_commit"
	}
	return "observed", strings.ToLower(oid), ""
}

func parseObservedBranchRef(raw []byte, requested string, maxRecords int) (string, string, string) {
	oid, kind := "", ""
	for records := 0; len(raw) > 0; records++ {
		if records >= maxRecords {
			return "", "", "ref_record_count_limit"
		}
		var fields [3][]byte
		for i := range fields {
			end := bytes.IndexByte(raw, 0)
			if end < 0 {
				return "", "", "ref_framing_invalid"
			}
			fields[i], raw = raw[:end], raw[end+1:]
		}
		if len(raw) == 0 || raw[0] != '\n' {
			return "", "", "ref_framing_invalid"
		}
		raw = raw[1:]
		name, object, objectKind := string(fields[0]), string(fields[1]), string(fields[2])
		if !branchFullRef(name) || !objectID(object) || objectKind != "commit" && objectKind != "tag" && objectKind != "blob" && objectKind != "tree" {
			return "", "", "ref_record_invalid"
		}
		if name == requested {
			if oid != "" {
				return "", "", "ref_record_duplicate"
			}
			oid, kind = object, objectKind
		}
	}
	return oid, kind, ""
}

func branchCheckoutState(entries []AdvertisedCheckout) string {
	if len(entries) == 0 {
		return "none_advertised"
	}
	if len(entries) > 1 {
		return "multiple_advertised"
	}
	e := entries[0]
	if e.Locked {
		return "one_advertised_locked"
	}
	if e.Prunable {
		return "one_advertised_prunable"
	}
	if e.PathState != "directory" {
		return "one_advertised_path_" + e.PathState
	}
	return "one_advertised"
}
func parseBranchInventory(raw []byte, limit int) ([]AdvertisedCheckout, string) {
	out := []AdvertisedCheckout{}
	if !bytes.HasSuffix(raw, []byte{0, 0}) {
		return nil, "inventory_framing_invalid"
	}
	fields := bytes.Split(raw, []byte{0})
	var current *AdvertisedCheckout
	seen := map[string]bool{}
	for index, field := range fields {
		if len(field) == 0 {
			if current == nil {
				if index == len(fields)-1 {
					continue
				}
				return nil, "inventory_empty_record"
			}
			if !seen["worktree"] || seen["bare"] && (seen["HEAD"] || seen["branch"] || seen["detached"]) || !seen["bare"] && (!seen["HEAD"] || seen["branch"] == seen["detached"]) {
				return nil, "inventory_record_invalid"
			}
			if len(out) >= limit {
				return nil, "inventory_count_limit"
			}
			i, err := os.Lstat(current.Path)
			switch {
			case os.IsNotExist(err):
				current.PathState = "missing"
			case err != nil:
				current.PathState = "unknown"
			case i.Mode()&os.ModeSymlink != 0:
				current.PathState = "symlink"
			case i.IsDir():
				current.PathState = "directory"
			default:
				current.PathState = "other"
			}
			out = append(out, *current)
			current = nil
			seen = map[string]bool{}
			continue
		}
		key, value, hasValue := strings.Cut(string(field), " ")
		if seen[key] {
			return nil, "inventory_duplicate_field"
		}
		seen[key] = true
		if current == nil {
			if key != "worktree" || !hasValue || !filepath.IsAbs(value) || strings.IndexByte(value, 0) >= 0 {
				return nil, "inventory_record_invalid"
			}
			current = &AdvertisedCheckout{Path: value}
			continue
		}
		switch key {
		case "HEAD":
			if !hasValue || !objectID(value) {
				return nil, "inventory_head_invalid"
			}
			current.Head = value
		case "branch":
			if !hasValue || !branchFullRef(value) {
				return nil, "inventory_branch_invalid"
			}
			current.Ref = value
		case "detached":
			if hasValue {
				return nil, "inventory_field_invalid"
			}
			current.Detached = true
		case "bare":
			if hasValue {
				return nil, "inventory_field_invalid"
			}
			current.Bare = true
		case "locked":
			current.Locked = true
			current.LockedReason = value
		case "prunable":
			current.Prunable = true
			current.PrunableReason = value
		default:
			return nil, "inventory_field_unknown"
		}
	}
	if current != nil || len(out) == 0 {
		return nil, "inventory_framing_invalid"
	}
	return out, ""
}
