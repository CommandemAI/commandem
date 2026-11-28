package registry

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/credentialroute"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// ManifestName is the in-repo project manifest filename. A project
// "adopts the commandem format" by committing this file at its root;
// it is the authoritative self-description, versioned with the code.
// The central registry (Dir()) is a materialized index of added
// projects, re-synced by `commandem add`.
const ManifestName = "commandem.toml"

// LegacyManifestName is the RETIRED pre-rename manifest filename. As of
// 2026-09-16 every registered project was migrated to ManifestName (verified:
// zero commandem.toml remained on disk fleet-wide), so it is no longer READ as a
// manifest. It survives only so a repo that still carries one -- an old clone,
// another machine, a repo never registered here -- gets the explicit rename
// instruction from LegacyManifestNotice instead of silently looking unmanaged.
const LegacyManifestName = "polaris.toml"

// LegacyManifestNotice reports whether repoPath carries ONLY a retired legacy
// manifest, so callers can tell the user exactly what to do about it.
func LegacyManifestNotice(repoPath string) bool {
	if fi, err := os.Stat(filepath.Join(repoPath, ManifestName)); err == nil && !fi.IsDir() {
		return false
	}
	fi, err := os.Stat(filepath.Join(repoPath, LegacyManifestName))
	return err == nil && !fi.IsDir()
}

// ManifestTemplate is what `commandem init` scaffolds. Required fields
// are uncommented; mode-specific fields are commented with guidance so
// a new project fills in only what applies.
const ManifestTemplate = `# commandem project manifest - see SPEC.md for the full contract.
# Committed at the project root; this is the authoritative
# self-description. Re-run ` + "`commandem add .`" + ` after editing.

manifest_schema = 1 # layout version; an older commandem refuses to rewrite a newer one
name = "%s"
# working_dir defaults to this manifest's directory, so it is deliberately
# NOT scaffolded: hardcoding an absolute path pins the file to one machine
# and makes it uncommittable (which is why 37 of 47 manifests were once
# gitignored or left untracked). Set it ONLY to point somewhere else.
# icon_emoji = "🛰️"

# --- Privacy -----------------------------------------------------
# Project data classification controls which provider Profile may receive
# context. commandem privacy scan <project> is a local, no-egress preview.
# [privacy]
# classification = "internal" # public | internal | confidential | restricted
# restricted_paths = ["private/**"]
# categories = ["customer_data"]

# --- Mode A: periodic checks -------------------------------------
# Provide check_command to run a health check on an interval. It must
# print a JSON array [{ "name": str, "ok": bool, "msg": str }] and
# exit 0 iff every check passed (non-JSON output falls back to one
# synthesized result keyed on exit code). See SPEC.md "Check output".
# check_command = "./scripts/commandem_check.sh"
# check_interval_minutes = 15

# --- Mode B: long-running job ------------------------------------
# Provide process_pattern to track a long-running job by pgrep. Add
# log_glob (relative to working_dir) to surface the latest log;
# completion_marker marks "done"; progress_regex needs exactly one
# capture group around the progress count.
# process_pattern = "train.py"
# log_glob = "results/*.log"
# completion_marker = "RECOMMENDATION"
# progress_regex = "window (\\d+) done"
# progress_total = 140
# queue_file = "results/queue.txt"
`

// ManifestPath returns the project's manifest path. The legacy polaris.toml is
// retired and never resolved here; see LegacyManifestName.
func ManifestPath(repoPath string) string {
	return filepath.Join(repoPath, ManifestName)
}

// HasManifest reports whether repoPath has an in-repo manifest. Only the
// canonical ManifestName counts; the legacy name is retired.
func HasManifest(repoPath string) bool {
	fi, err := os.Stat(filepath.Join(repoPath, ManifestName))
	return err == nil && !fi.IsDir()
}

// missingManifestError preserves the longstanding owner-facing message while
// retaining absence identity for readers that distinguish missing from failed.
type missingManifestError struct{ repoPath string }

func (e *missingManifestError) Error() string {
	return fmt.Sprintf("%s: no %s (run `commandem init` there)", e.repoPath, ManifestName)
}
func (e *missingManifestError) Unwrap() error { return os.ErrNotExist }

// LoadManifest reads and validates a project's in-repo commandem.toml.
// working_dir defaults to repoPath when omitted (the common case —
// the manifest lives at the working dir). Returns a ProjectConfig
// with ConfigPath pointing at the manifest.
func LoadManifest(repoPath string) (ProjectConfig, error) {
	return loadManifest(repoPath, 1)
}

// LoadManifestForFleet uses the same decoder with a small fan-out for split
// roadmap records. Callers should bound their outer per-project concurrency.
func LoadManifestForFleet(repoPath string) (ProjectConfig, error) {
	return loadManifest(repoPath, 4)
}

func loadManifest(repoPath string, roadmapWorkers int) (ProjectConfig, error) {
	mp := ManifestPath(repoPath)
	var tp tomlProject
	if _, err := toml.DecodeFile(mp, &tp); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if LegacyManifestNotice(repoPath) {
				return ProjectConfig{}, fmt.Errorf("%s: %s is retired, rename it to %s (git mv %s %s)",
					repoPath, LegacyManifestName, ManifestName, LegacyManifestName, ManifestName)
			}
			return ProjectConfig{}, &missingManifestError{repoPath: repoPath}
		}
		return ProjectConfig{}, fmt.Errorf("decode %s: %w", mp, err)
	}
	// working_dir in the manifest is RELATIVE TO THE PROJECT (the manifest lives
	// at <repoPath>/commandem.toml). Empty AND "." both mean "this directory" --
	// crucially, the scaffolded template default is ".". Resolve any non-absolute
	// value against repoPath so the registry NEVER stores a relative dir like
	// "." (which would dedup the agent lock under "." -> phantom "already
	// running", and never resolve to a real project in the sidebar). Previously
	// only "" was resolved, so every project added from the default template got
	// working_dir = "." and showed up broken.
	// Expand a home-collapsed value FIRST. The registry stores working_dir
	// home-collapsed ("~/Code/x") for privacy, and that form has leaked into
	// some in-repo manifests too -- but filepath.IsAbs("~/Code/x") is false
	// (a tilde is not a slash), so the old code fell into the Join branch and
	// produced "<repoPath>/~/Code/x": a doubled garbage path with a literal
	// "~" component. That is the "repointing keeps messing up the path and
	// adding it twice" bug. Expanding here makes a "~/..." value absolute.
	wd := support.ExpandHome(strings.TrimSpace(tp.WorkingDir))
	wasAbsolute := false
	switch {
	case wd == "" || wd == ".":
		wd = repoPath
	case filepath.IsAbs(wd):
		wasAbsolute = true
	default:
		// A genuine RELATIVE subpath ("src") resolves under the repo, and is
		// intentional even if that subdir doesn't exist yet -- so it is never
		// self-healed below.
		wd = filepath.Join(repoPath, wd)
	}
	abs, err := filepath.Abs(wd)
	if err != nil {
		return ProjectConfig{}, fmt.Errorf("resolve working_dir %q for %s: %w", tp.WorkingDir, repoPath, err)
	}
	abs = filepath.Clean(abs)
	// Self-healing repoint: a manifest's working_dir is almost always an
	// absolute SELF-reference (== where the manifest lives), which goes STALE
	// the moment the folder is moved or renamed. When that absolute dir no
	// longer exists but the folder we were pointed at (repoPath) does, the
	// folder is authoritative -- this is what makes the app's Repoint
	// (`commandem add <new-location>`) actually update the path instead of
	// re-registering the dead one. Scoped to an absolute value so a relative
	// subpath is untouched; a live cross-pointer passes the stat and is kept.
	if wasAbsolute && abs != filepath.Clean(repoPath) {
		if _, statErr := os.Stat(abs); statErr != nil {
			if fi, rerr := os.Stat(repoPath); rerr == nil && fi.IsDir() {
				abs = filepath.Clean(repoPath)
			}
		}
	}
	tp.WorkingDir = abs
	// Canonical fields win when a partially migrated manifest contains both
	// spellings. Legacy fields are fallbacks, not a second roadmap to merge.
	campaigns := append([]Campaign{}, tp.Campaign...)
	if len(campaigns) == 0 {
		campaigns = append(campaigns, tp.LegacyCampaign...)
	}
	missions := append([]Mission{}, tp.Missions...)
	if len(missions) == 0 {
		missions = append(missions, tp.LegacyMissions...)
	}
	for i := range missions {
		if missions[i].Campaign == "" {
			missions[i].Campaign = missions[i].LegacyCampaign
		}
		missions[i].LegacyCampaign = ""
	}
	cfg := ProjectConfig{
		Name:                 tp.Name,
		WorkingDir:           tp.WorkingDir,
		PreviousPaths:        expandAllHome(tp.PreviousPaths),
		IconEmoji:            tp.IconEmoji,
		CheckCommand:         tp.CheckCommand,
		CheckIntervalMinutes: tp.CheckIntervalMinutes,
		ProcessPattern:       tp.ProcessPattern,
		LogGlob:              tp.LogGlob,
		CompletionMarker:     tp.CompletionMarker,
		ProgressRegex:        tp.ProgressRegex,
		ProgressTotal:        tp.ProgressTotal,
		QueueFile:            tp.QueueFile,
		RunCommand:           tp.RunCommand,
		// DeployCommand was missing here (a pre-existing bug, convicted
		// 2026-10-28 while adding [[environment]]): LoadManifest backs
		// `commandem add`'s re-sync via Register(cfg), so dropping it meant
		// every re-add silently wiped a project's deploy_command from the
		// registry's materialized copy. Environments would have shipped
		// with the identical bug had this not been fixed alongside it.
		DeployCommand:     tp.DeployCommand,
		HealthURL:         tp.HealthURL,
		Checks:            tp.Checks,
		Scripts:           tp.Scripts,
		Environments:      tp.Environments,
		LinksCheckCommand: tp.LinksCheckCommand,
		MemLimitMB:        tp.MemLimitMB,
		Tags:              tp.Tags,
		Attention:         tp.Attention,
		Campaigns:         campaigns,
		Missions:          missions,
		RoadmapDoc:        tp.RoadmapDoc,
		Roadmap:           tp.Roadmap,
		Roles:             tp.Roles,
		RolesSuperFloor:   tp.RolesSuperFloor,
		RolesEnforceEdits: tp.RolesEnforceEdits,
		RolesReadCapLines: tp.RolesReadCapLines,
		RolesTasks:        tp.RolesTasks,
		Forge:             tp.Forge,
		Hooks:             tp.Hooks,
		Memory:            tp.Memory,
		Limits:            tp.Limits,
		Privacy:           tp.Privacy,
		Credentials:       tp.Credentials,
		ConfigPath:        mp,
	}
	if err := Validate(cfg); err != nil {
		return ProjectConfig{}, fmt.Errorf("%s: %w", mp, err)
	}
	if split, selected, roadmapErr := loadSplitRoadmapWithWorkers(repoPath, roadmapWorkers); selected {
		if len(cfg.Missions) != 0 || len(cfg.Campaigns) != 0 {
			roadmapErr = errors.Join(roadmapErr, errors.New("inline roadmap tables are present alongside the split roadmap"))
		}
		cfg.Missions, cfg.Campaigns = split.Missions, split.Campaigns
		cfg.RoadmapErr = roadmapErr
	}
	return cfg, nil
}

const (
	missionBlockStart = "# >>> commandem roadmap (managed: edit missions in the Commandem app or `commandem roadmap`) >>>"
	missionBlockEnd   = "# <<< commandem roadmap <<<"
	// missionBlockStartPrefix is the STABLE part of the start marker. Detection
	// (strip/locate) keys on the prefix, not the full line, so the descriptive
	// parenthetical can change (e.g. "Commandem app" -> "Commandem app") without
	// orphaning a block already written to a repo's manifest -- it's still found
	// and rewritten with the current full marker.
	missionBlockStartPrefix = "# >>> commandem roadmap"
	// Legacy (pre-rename) markers. A manifest written by an older Polaris-
	// branded binary carries these. WriteMissions MUST strip them too: otherwise
	// it can't find "its" block, appends a NEW commandem-marked block instead of
	// replacing, and LoadManifest then reads [[phase]] from BOTH blocks --
	// runaway duplication that grows the roadmap on every single edit. Stripping
	// the legacy block migrates the manifest to the current marker on first write.
	legacyMissionBlockStartPrefix = "# >>> polaris roadmap"
	legacyMissionBlockEnd         = "# <<< polaris roadmap <<<"
)

// WriteMissions replaces ONLY the missions in the managed roadmap block, preserving
// any campaigns already there. It's the back-compat entry point for callers
// that mutate missions alone (promote/pull/adopt/health-scaffold). The manifest
// must already exist.
func WriteMissions(repoPath string, missions []Mission) error {
	return WriteRoadmap(repoPath, Roadmap{Campaigns: loadCampaigns(repoPath), Missions: missions})
}

// loadCampaigns reads just the campaigns currently in a manifest,
// side-effect-free (no validation / working_dir resolution), so WriteMissions can
// preserve them when it rewrites only the missions. Best-effort: a missing or
// malformed manifest yields nil (WriteRoadmap then writes what it was given).
func loadCampaigns(repoPath string) []Campaign {
	var tp tomlProject
	_, _ = toml.DecodeFile(ManifestPath(repoPath), &tp)
	if len(tp.Campaign) > 0 {
		return dedupeCampaigns(tp.Campaign)
	}
	return dedupeCampaigns(tp.LegacyCampaign)
}

// WriteRoadmap replaces the managed roadmap block at the end of
// <repoPath>/commandem.toml with the given campaigns + missions, preserving
// everything else byte-for-byte (the brief->CLAUDE.md managed-block pattern).
// LoadManifest reads it back. The block content is commandem-managed: don't
// hand-write roadmap arrays outside it or they'll be read twice. The
// manifest must already exist.
func WriteRoadmap(repoPath string, r Roadmap) error {
	// Data-level de-dup backstop against the managed-block duplication class.
	// stripManagedBlock removes duplicate BLOCKS, but the historical
	// legacy-marker bug also left files with ONE block holding N copies of each
	// mission (LoadManifest read two blocks -> duplicate slice -> a later write
	// consolidated to one block but kept the duplicated data, which then can't
	// shrink). Collapsing exact-duplicate missions/campaigns here means the next
	// write self-heals such a file to one copy each, and no read/write path can
	// ever grow the roadmap again. See dedupeMissions / missionKey.
	r.Missions = dedupeMissions(r.Missions)
	r.Campaigns = dedupeCampaigns(r.Campaigns)
	mp := ManifestPath(repoPath)
	raw, err := os.ReadFile(mp)
	if err != nil {
		return fmt.Errorf("read %s: %w", mp, err)
	}
	if err := checkManifestWritable(mp, raw); err != nil {
		return err
	}
	before, split, err := loadSplitRoadmap(repoPath)
	if err != nil {
		return fmt.Errorf("validate split roadmap (original preserved): %w", err)
	}
	if !split && ManifestSchemaVersion(raw) == 2 {
		return errors.New("manifest_schema = 2 requires the split roadmap marker")
	}
	if split {
		inline, err := roadmapForRewriteGuard(raw)
		if err != nil || len(inline.Missions) != 0 || len(inline.Campaigns) != 0 || ManifestSchemaVersion(raw) != 2 {
			return errors.New("split roadmap requires manifest_schema = 2 and no inline roadmap tables")
		}
	} else {
		before, err = roadmapForRewriteGuard(raw)
		if err != nil {
			return fmt.Errorf("validate existing roadmap (original preserved): %w", err)
		}
	}
	if err := validateNewOwnerStepNotes(before.Missions, r.Missions); err != nil {
		return err
	}
	if dropped := len(before.Missions) - len(r.Missions); dropped > 1 {
		return fmt.Errorf("refusing roadmap rewrite that would drop %d Missions at once (%d -> %d); original preserved",
			dropped, len(before.Missions), len(r.Missions))
	}
	if dropped := len(before.Campaigns) - len(r.Campaigns); dropped > 1 {
		return fmt.Errorf("refusing roadmap rewrite that would drop %d Campaigns at once (%d -> %d); original preserved",
			dropped, len(before.Campaigns), len(r.Campaigns))
	}
	// Assign identities only on write. Reserve existing (including removed) IDs
	// so a newly inserted mission cannot inherit another mission's identity.
	used := make(map[string]bool)
	for _, m := range append(append([]Mission(nil), before.Missions...), r.Missions...) {
		used[m.Id] = true
	}
	for i := range r.Missions {
		if r.Missions[i].Id != "" {
			continue
		}
		for {
			var random [4]byte
			if _, err := rand.Read(random[:]); err != nil {
				return fmt.Errorf("generate mission id: %w", err)
			}
			id := fmt.Sprintf("m-%x", random)
			if !used[id] {
				r.Missions[i].Id = id
				used[id] = true
				break
			}
		}
	}
	usedCampaignIDs := make(map[string]bool)
	for _, campaign := range append(append([]Campaign(nil), before.Campaigns...), r.Campaigns...) {
		usedCampaignIDs[campaign.Id] = true
	}
	for i := range r.Campaigns {
		if r.Campaigns[i].Id != "" {
			continue
		}
		for {
			var random [4]byte
			if _, err := rand.Read(random[:]); err != nil {
				return fmt.Errorf("generate campaign id: %w", err)
			}
			id := fmt.Sprintf("c-%x", random)
			if !usedCampaignIDs[id] {
				r.Campaigns[i].Id = id
				usedCampaignIDs[id] = true
				break
			}
		}
	}
	seenCampaignIDs := make(map[string]bool, len(r.Campaigns))
	for _, campaign := range r.Campaigns {
		if !validCampaignID(campaign.Id) {
			return fmt.Errorf("invalid Campaign id %q (want c-xxxxxxxx)", campaign.Id)
		}
		if seenCampaignIDs[campaign.Id] {
			return fmt.Errorf("duplicate Campaign id %q", campaign.Id)
		}
		seenCampaignIDs[campaign.Id] = true
	}
	if err := ValidateTaskIDs(r.Missions); err != nil {
		return err
	}
	if split {
		return writeSplitRoadmap(repoPath, before, r)
	}
	extras := extractMissionExtraLines(raw)
	out, err := renderInlineRoadmap(raw, r, extras)
	if err != nil {
		return err
	}
	return store.WriteAtomic(mp, out, 0o644)
}

func renderInlineRoadmap(raw []byte, r Roadmap, extras map[string][]string) ([]byte, error) {
	// stripManagedBlock removes the marked block; stripStrayRoadmapArrays then
	// removes any roadmap arrays that leaked OUTSIDE the markers (the
	// legacy-marker bug left files with free-floating missions in the body that
	// LoadManifest reads + re-appends on every edit). Together they guarantee
	// the managed block is the sole home for roadmap arrays.
	body := strings.TrimRight(stripStrayRoadmapArrays(stripManagedBlock(string(raw))), "\n")
	var b strings.Builder
	b.WriteString(body)
	if len(r.Campaigns) > 0 || len(r.Missions) > 0 {
		var pb bytes.Buffer
		// Both parts use the canonical product vocabulary. The decoder still
		// accepts legacy [[milestone]]/[[phase]] arrays, but every write migrates
		// a manifest to [[campaign]]/[[mission]].
		if err := toml.NewEncoder(&pb).Encode(struct {
			Campaign []Campaign `toml:"campaign,omitempty"`
			Mission  []Mission  `toml:"mission,omitempty"`
		}{r.Campaigns, r.Missions}); err != nil {
			return nil, fmt.Errorf("encode roadmap: %w", err)
		}
		finalBlock := strings.TrimRight(spliceMissionExtras(pb.String(), extras), "\n")
		b.WriteString("\n\n" + missionBlockStart + "\n")
		b.WriteString(finalBlock + "\n")
		b.WriteString(missionBlockEnd + "\n")
	} else {
		b.WriteString("\n")
	}
	// Refuse a malformed rewrite before replacing the user's manifest.
	var validated map[string]any
	if _, err := toml.Decode(b.String(), &validated); err != nil {
		return nil, fmt.Errorf("validate roadmap rewrite (original preserved): %w", err)
	}
	return []byte(b.String()), nil
}

func validCampaignID(id string) bool {
	if len(id) != 10 || !strings.HasPrefix(id, "c-") {
		return false
	}
	for _, r := range id[2:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// roadmapForRewriteGuard decodes only the roadmap identities needed by the
// destructive-write guard. Canonical arrays win over legacy aliases exactly as
// LoadManifest specifies; de-duplication makes historical duplicate blocks a
// repairable input rather than a false shrink alarm.
func roadmapForRewriteGuard(raw []byte) (Roadmap, error) {
	source := string(raw)
	// When a managed block exists, it is the authoritative roadmap. Historical
	// corruption can leave stray arrays elsewhere in the manifest; counting
	// those would make the safety guard fight the writer's self-healing cleanup.
	// Aggregate every complete current/legacy block, then de-duplicate. This
	// matches stripManagedBlock's migration support without letting a later
	// truncated block hide identities preserved in an earlier one.
	var blocks []string
	for _, family := range [...]struct{ start, end string }{
		{missionBlockStartPrefix, missionBlockEnd},
		{legacyMissionBlockStartPrefix, legacyMissionBlockEnd},
	} {
		remaining := source
		for {
			start := strings.Index(remaining, family.start)
			if start < 0 {
				break
			}
			relEnd := strings.Index(remaining[start:], family.end)
			if relEnd < 0 {
				break
			}
			end := start + relEnd + len(family.end)
			blocks = append(blocks, remaining[start:end])
			remaining = remaining[end:]
		}
	}
	if len(blocks) == 0 {
		blocks = []string{source}
	}
	var campaigns []Campaign
	var missions []Mission
	for _, block := range blocks {
		var tp tomlProject
		if _, err := toml.Decode(block, &tp); err != nil {
			return Roadmap{}, err
		}
		blockCampaigns := tp.Campaign
		if len(blockCampaigns) == 0 {
			blockCampaigns = tp.LegacyCampaign
		}
		blockMissions := tp.Missions
		if len(blockMissions) == 0 {
			blockMissions = tp.LegacyMissions
		}
		campaigns = append(campaigns, blockCampaigns...)
		missions = append(missions, blockMissions...)
	}
	return Roadmap{
		Campaigns: dedupeCampaigns(campaigns),
		Missions:  dedupeMissions(missions),
	}, nil
}

// missionKnownTOMLKeys returns the top-level TOML key names the current
// Mission struct decodes, derived from its own field tags via reflection --
// the exact algorithm BurntSushi's own encoder uses (tag.Get("toml"), split
// on ",", skip "-") -- so it can never drift out of sync with the struct it
// describes. A hand-maintained literal list that missed a real field would
// misclassify it as "extra" and duplicate its key on the next rewrite.
func missionKnownTOMLKeys() map[string]bool {
	keys := make(map[string]bool)
	rt := reflect.TypeOf(Mission{})
	for i := 0; i < rt.NumField(); i++ {
		tag := rt.Field(i).Tag.Get("toml")
		if tag == "" || tag == "-" {
			continue
		}
		if name := strings.SplitN(tag, ",", 2)[0]; name != "" {
			keys[name] = true
		}
	}
	return keys
}

// missionScalarKeyValue reports whether trimmed line t is exactly
// "key = "value"" for the given key, returning the unquoted value.
// Deliberately narrow -- id (like every other string field this package
// writes) is always emitted as a double-quoted scalar on its own line, and
// this only needs to recognize that exact shape to track which mission an
// extra line belongs to.
func missionScalarKeyValue(t, key string) (string, bool) {
	prefix := key + " ="
	if !strings.HasPrefix(t, prefix) {
		return "", false
	}
	v := strings.TrimSpace(t[len(prefix):])
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return "", false
	}
	return v[1 : len(v)-1], true
}

// isUnknownMissionScalarLine reports whether trimmed line t looks like a
// single-line "key = value" pair whose key is not among known. Comments,
// blank lines, and table headers are never extras. Deliberately narrow (no
// multi-line string/array support) -- matched to what a future scalar
// schema field looks like, and to how this package's own writer already
// emits every scalar field on one line.
func isUnknownMissionScalarLine(t string, known map[string]bool) bool {
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") {
		return false
	}
	eq := strings.Index(t, "=")
	if eq <= 0 {
		return false
	}
	key := strings.TrimSpace(t[:eq])
	return key != "" && !known[key]
}

// extractMissionExtraLines scans the OLD on-disk raw manifest bytes (before
// any stripping) for scalar keys inside [[mission]] tables that
// missionKnownTOMLKeys() doesn't recognize -- a newer schema field this
// binary can't model -- so a rewrite doesn't erase it (mission 542,
// 2026-09-23: "id" was exactly such a field before it was added to the
// struct). A [[mission]] span starts at a line trimming to exactly
// "[[mission]]" and ends at the next line starting with "[" at any depth (a
// nested [[mission.task]]/[[mission.comment]], or the next
// [[mission]]/[[campaign]]). Within a span, "id = ..." identifies which
// mission the extras belong to (never itself treated as extra); any other
// unrecognized "key = value" line is captured VERBATIM (original text, no
// re-serialization) and keyed by that id. A mission with no id yet has
// nowhere to key its extras and loses them on this one transitional write --
// narrow, documented, and not mission 542's hazard (which is about
// already-identified missions).
func extractMissionExtraLines(raw []byte) map[string][]string {
	known := missionKnownTOMLKeys()
	extras := make(map[string][]string)
	lines := strings.Split(string(raw), "\n")
	inSpan := false
	var id string
	var pending []string
	flush := func() {
		if id != "" && len(pending) > 0 {
			extras[id] = append(extras[id], pending...)
		}
		id, pending = "", nil
	}
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if !inSpan {
			if t == "[[mission]]" {
				inSpan = true
			}
			continue
		}
		if strings.HasPrefix(t, "[") {
			flush()
			inSpan = t == "[[mission]]"
			continue
		}
		if v, ok := missionScalarKeyValue(t, "id"); ok {
			id = v
			continue
		}
		if isUnknownMissionScalarLine(t, known) {
			pending = append(pending, ln)
		}
	}
	flush()
	return extras
}

// spliceMissionExtras re-scans the FRESHLY toml-encoded (known-fields-only)
// text with the same span/boundary rule as extractMissionExtraLines, and for
// each [[mission]] span inserts that mission's extras (by id) immediately
// before the span's ending boundary. BurntSushi always emits a struct's
// scalar fields before its table-typed fields regardless of Go field order
// (encode.go's eStruct: fieldsDirect before fieldsSub), so the boundary rule
// reliably lands extras before any [[mission.task]]/[[mission.comment]] --
// never inside them, never after the mission's table has already ended. A
// no-op when extras is empty (the common case), so an ordinary rewrite is
// byte-for-byte unchanged -- preserving the repeat-write idempotency
// TestMissionIDAssignedOnce depends on.
func spliceMissionExtras(encoded string, extras map[string][]string) string {
	if len(extras) == 0 {
		return encoded
	}
	lines := strings.Split(encoded, "\n")
	out := make([]string, 0, len(lines))
	inSpan := false
	var id string
	insertPending := func() {
		if id != "" {
			out = append(out, extras[id]...)
		}
	}
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if !inSpan {
			out = append(out, ln)
			if t == "[[mission]]" {
				inSpan = true
				id = ""
			}
			continue
		}
		if strings.HasPrefix(t, "[") {
			insertPending()
			out = append(out, ln)
			inSpan = t == "[[mission]]"
			if inSpan {
				id = ""
			}
			continue
		}
		if v, ok := missionScalarKeyValue(t, "id"); ok {
			id = v
		}
		out = append(out, ln)
	}
	if inSpan {
		insertPending()
	}
	return strings.Join(out, "\n")
}

// stripManagedBlock removes EVERY previously-written missions block (current or
// legacy markers, and the blank line before each) from the manifest text. It
// loops so a manifest that somehow holds more than one managed block -- e.g. a
// file already corrupted by the legacy-marker bug, or one carrying both a
// polaris and a commandem block -- self-heals to zero blocks here, and
// WriteMissions then writes exactly one. No-op if none present.
func stripManagedBlock(s string) string {
	families := [...]struct{ startPrefix, end string }{
		{missionBlockStartPrefix, missionBlockEnd},
		{legacyMissionBlockStartPrefix, legacyMissionBlockEnd},
	}
	for {
		stripped := false
		for _, f := range families {
			start := strings.Index(s, f.startPrefix)
			if start < 0 {
				continue
			}
			end := strings.Index(s, f.end)
			if end < 0 || end < start {
				continue // malformed; leave this family untouched
			}
			end += len(f.end)
			for end < len(s) && (s[end] == '\n' || s[end] == '\r') {
				end++
			}
			before := strings.TrimRight(s[:start], "\n")
			after := s[end:]
			if after == "" {
				s = before + "\n"
			} else {
				s = before + "\n" + after
			}
			stripped = true
			break // restart the scan on the shortened string
		}
		if !stripped {
			return s
		}
	}
}

// stripStrayRoadmapArrays removes canonical and legacy roadmap arrays
// (with their nested task/comment sub-tables) found in the given text --
// intended to run on the manifest body AFTER stripManagedBlock, so it targets
// only strays that leaked OUTSIDE the managed block. Such strays are contract
// violations (missions/campaigns live only in the managed block) that the
// historical marker bug left free-floating in the body; LoadManifest decodes
// the whole file and re-appends them on every edit, so they must be dropped
// here. Any OTHER table ([attention], [[check]], [hooks], ...) ends the skip
// and is preserved byte-for-byte.
func stripStrayRoadmapArrays(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	skipping := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") {
			switch {
			case t == "[[mission]]" || t == "[[campaign]]" ||
				t == "[[mission.task]]" || t == "[[mission.comment]]" || t == "[[campaign.comment]]" ||
				t == "[[phase]]" || t == "[[milestone]]" ||
				t == "[[phase.task]]" || t == "[[phase.comment]]" || t == "[[milestone.comment]]":
				skipping = true
				continue
			default:
				skipping = false // a different table starts; stop skipping
			}
		}
		if skipping {
			continue // key/value, comment, or blank line inside a stray table
		}
		out = append(out, ln)
	}
	return strings.Join(out, "\n")
}

// dedupeMissions drops exact-duplicate missions (identical in every content field),
// preserving first-occurrence order. Volatile sync stamps (SyncHash/SyncedAt)
// are excluded from identity so a duplicate that differs only in a stamp is
// still collapsed. This is the data-level half of the managed-block
// duplication fix: WriteRoadmap calls it so a file already corrupted by the
// legacy-marker bug self-heals on the next write, and no path can regrow it.
func dedupeMissions(in []Mission) []Mission {
	if len(in) < 2 {
		return in
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]Mission, 0, len(in))
	for _, p := range in {
		k := missionKey(p)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, p)
	}
	return out
}

// missionKey is a mission's content identity for de-dup: every authored field
// except the sync stamps. Fields are NUL-joined so distinct field boundaries
// can't collide.
func missionKey(p Mission) string {
	var b strings.Builder
	for _, s := range []string{p.Id, p.Title, p.Status, p.Note, p.Campaign, p.Due, p.Design,
		p.Estimate, p.PlannedStart, p.PlannedEnd} {
		b.WriteString(s)
		b.WriteByte(0)
	}
	if p.Priority != nil {
		fmt.Fprintf(&b, "priority=%d", *p.Priority)
	}
	b.WriteByte(0)
	for _, ref := range p.DependsOn {
		b.WriteString(ref)
		b.WriteByte(5)
	}
	fmt.Fprintf(&b, "%d\x00", p.Issue)
	for _, t := range p.Tasks {
		b.WriteString(t.Id)
		b.WriteByte(6)
		b.WriteString(t.Title)
		b.WriteByte(1)
		if t.Done {
			b.WriteByte('D')
		}
		b.WriteString(t.State)
		b.WriteByte(2)
	}
	for _, c := range p.Comments {
		b.WriteString(c.Text)
		b.WriteByte(3)
		b.WriteString(c.At)
		b.WriteByte(4)
	}
	return b.String()
}

// dedupeCampaigns drops exact-duplicate campaigns (same title/why/status/due),
// preserving first-occurrence order -- the campaign counterpart to
// dedupeMissions.
func dedupeCampaigns(in []Campaign) []Campaign {
	if len(in) < 2 {
		return in
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]Campaign, 0, len(in))
	for _, m := range in {
		// The comment thread is part of identity: two campaigns with the same
		// title/why/status/due but different threads are NOT duplicates, and
		// collapsing them would silently destroy one thread. Theater is
		// included for the same reason, added with the field itself: two
		// otherwise-identical campaigns that disagree only on which theater
		// they belong to are not duplicates either.
		k := m.Id + "\x00" + m.Title + "\x00" + m.Why + "\x00" + m.Status + "\x00" + m.Due + "\x00" + m.Design + "\x00" + m.Theater
		for _, c := range m.Comments {
			k += "\x00" + c.At + "\x01" + c.Text
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, m)
	}
	return out
}

// Validate enforces the SPEC contract: name + working_dir required, and a
// project declares AT MOST one mode. check_command (periodic) and
// process_pattern (long-running) are mutually exclusive -- declaring BOTH
// is ambiguous and rejected. Declaring NEITHER is allowed: an observe-only
// project that commandem still tracks via git/gh/claude/vscode (the "watch
// git/PRs until it declares itself" state the UI promises), it just runs no
// checks and tracks no long-run. The check runner and longrun tracker skip
// a mode-less project by construction.
func Validate(c ProjectConfig) error {
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("`name` is required")
	}
	if strings.TrimSpace(c.WorkingDir) == "" {
		return errors.New("`working_dir` is required")
	}
	if c.IsPeriodic() && c.IsLongRunning() {
		return errors.New("declare at most one mode: check_command (periodic) OR process_pattern (long-running), not both")
	}
	if err := validateEnvironments(c); err != nil {
		return err
	}
	if err := privacydata.ValidateProjectPolicy(c.Privacy); err != nil {
		return err
	}
	if _, err := credentialroute.ParseEnvList(c.Credentials.Env); err != nil {
		return fmt.Errorf("[credentials] env: %w", err)
	}
	return nil
}

// validateEnvironments enforces SPEC.md §2.1b's [[environment]] rules
// (contract v3): declaring both the legacy top-level deploy_command AND any
// [[environment]] block is ambiguous and rejected (migrate fully to
// [[environment]] or stay on the legacy field, never both); each
// environment needs a non-empty name, unique case-insensitively within the
// project, that never contains "->" (reserved for `deploy --promote A->B`).
func validateEnvironments(c ProjectConfig) error {
	if len(c.Environments) == 0 {
		return nil
	}
	if strings.TrimSpace(c.DeployCommand) != "" {
		return errors.New("declare deploy_command OR [[environment]] blocks, not both -- migrate fully to [[environment]] or stay on the legacy field")
	}
	seen := make(map[string]bool, len(c.Environments))
	for _, e := range c.Environments {
		name := strings.TrimSpace(e.Name)
		if name == "" {
			return errors.New("[[environment]] blocks require a non-empty `name`")
		}
		if strings.Contains(name, "->") {
			return fmt.Errorf("[[environment]] name %q may not contain \"->\" (reserved for `deploy --promote A->B`)", name)
		}
		lower := strings.ToLower(name)
		if seen[lower] {
			return fmt.Errorf("[[environment]] name %q is declared more than once (names are unique case-insensitively)", name)
		}
		seen[lower] = true
	}
	return nil
}

// Register materializes a validated ProjectConfig into the central
// registry directory as <slug>.toml, returning the written path.
// Idempotent: re-running overwrites the same slug, so `commandem add`
// re-syncs an edited in-repo manifest.
func Register(c ProjectConfig) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	dir := Dir()
	if dir == "" {
		return "", errors.New("could not resolve registry directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create registry dir: %w", err)
	}
	out := filepath.Join(dir, Slug(c.Name)+".toml")
	tp := tomlProject{
		Name: c.Name,
		// Store the home-collapsed form ("~/Code/x") so the registry toml
		// doesn't bake in "/Users/<name>" -- read-back expands it. (Privacy.)
		WorkingDir:           support.CollapseHome(c.WorkingDir),
		PreviousPaths:        collapseAllHome(c.PreviousPaths),
		IconEmoji:            c.IconEmoji,
		CheckCommand:         c.CheckCommand,
		CheckIntervalMinutes: c.CheckIntervalMinutes,
		ProcessPattern:       c.ProcessPattern,
		LogGlob:              c.LogGlob,
		CompletionMarker:     c.CompletionMarker,
		ProgressRegex:        c.ProgressRegex,
		ProgressTotal:        c.ProgressTotal,
		QueueFile:            c.QueueFile,
		RunCommand:           c.RunCommand,
		DeployCommand:        c.DeployCommand,
		HealthURL:            c.HealthURL,
		Checks:               c.Checks,
		Environments:         c.Environments,
		LinksCheckCommand:    c.LinksCheckCommand,
		MemLimitMB:           c.MemLimitMB,
		Tags:                 c.Tags,
		Attention:            c.Attention,
		Limits:               c.Limits,
		Privacy:              c.Privacy,
		Credentials:          c.Credentials,
		Memory:               c.Memory,
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(tp); err != nil {
		return "", fmt.Errorf("encode registry entry: %w", err)
	}
	if err := store.WriteAtomic(out, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	return out, nil
}

// ErrNotRegistered is wrapped into Remove/RemoveByPath's error when no
// matching registry entry exists at all, as opposed to a real I/O or
// resolution failure (an unreadable registry dir, a corrupt file). A
// caller for whom "already absent" is itself an acceptable outcome --
// e.g. `workbench land --rm` re-observing after a concurrent removal, or
// any other idempotent-cleanup path -- can tell the two apart via
// errors.Is(err, ErrNotRegistered) rather than string-matching the
// message.
var ErrNotRegistered = errors.New("not registered")

// RemoveByPath deletes one registry entry file and returns the removed
// path. The path must be a .toml directly inside the registry directory
// (it is the ConfigPath a loaded ProjectConfig carries); anything else
// is refused so a malformed/empty ConfigPath can never delete a file
// outside the registry. This is the primitive deletion keys off: the
// file the config ACTUALLY loaded from, not a slug recomputed from the
// name. A registry filename can drift from Slug(name) — a hand-edited
// name field, or a file kept from before a rename — and slug-only
// resolution silently missed those (the bug that left `commandem remove
// "Sample Portfolio 2026"` unable to find sample-portfolio.toml).
func RemoveByPath(path string) (string, error) {
	dir := Dir()
	if dir == "" {
		return "", errors.New("could not resolve registry directory")
	}
	clean := filepath.Clean(path)
	if clean == "." || filepath.Dir(clean) != filepath.Clean(dir) || filepath.Ext(clean) != ".toml" {
		return "", fmt.Errorf("refusing to remove %q: not a registry entry under %s", path, dir)
	}
	if _, err := os.Stat(clean); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: no registry entry at %s", ErrNotRegistered, clean)
		}
		return "", err
	}
	if err := os.Remove(clean); err != nil {
		return "", fmt.Errorf("remove registry entry: %w", err)
	}
	return clean, nil
}

// Remove deletes a project's materialized registry entry from the
// central registry, returning the removed path. It resolves the file
// the project actually loaded from, not a slug recomputed from the
// name: the slug fast-path covers the common case (filename ==
// Slug(name).toml), and a name-match fallback handles a filename that
// has drifted from the slug. It deliberately does NOT touch the
// project's in-repo commandem.toml — that is the source of truth (SPEC
// §1); this only un-tracks the project centrally, and `commandem add
// <path>` re-adds it. Errors if no entry matches by slug or by name.
func Remove(name string) (string, error) {
	dir := Dir()
	if dir == "" {
		return "", errors.New("could not resolve registry directory")
	}
	slugPath := filepath.Join(dir, Slug(name)+".toml")
	if st, err := os.Stat(slugPath); err == nil && !st.IsDir() {
		// Slug() is lossy ("A B", "A-B", "A_B" all -> "a-b"), so the file
		// at Slug(name).toml could belong to a DIFFERENT project. Verify
		// its decoded `name` matches before deleting; otherwise fall
		// through to the authoritative name-match scan below.
		var tp tomlProject
		if _, derr := toml.DecodeFile(slugPath, &tp); derr == nil && tp.Name == name {
			return RemoveByPath(slugPath)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	// Drift fallback (also reached when the slug file belongs to another
	// name): match on the loaded `name` field and delete that exact file
	// (its ConfigPath), so a filename != Slug(name) still removes.
	configs, err := LoadFrom(dir)
	if err != nil {
		return "", err
	}
	for _, c := range configs {
		if c.Name == name {
			return RemoveByPath(c.ConfigPath)
		}
	}
	return "", fmt.Errorf("%w: no registry entry for %q (no %s and no registered project named %q)",
		ErrNotRegistered, name, Slug(name)+".toml", name)
}

// UpdateTags rewrites a registered project's tags in its <slug>.toml,
// preserving every other field. The registry entry is the editable
// index commandem filters by; for tags that survive a `commandem add`
// re-sync, also set them in the project's in-repo commandem.toml. Tags are
// de-duplicated (case-insensitive, first wins). Errors if the project is
// not registered.
func UpdateTags(name string, tags []string) error {
	dir := Dir()
	if dir == "" {
		return errors.New("could not resolve registry directory")
	}
	path := filepath.Join(dir, Slug(name)+".toml")
	var tp tomlProject
	if _, err := toml.DecodeFile(path, &tp); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no registry entry for %q", name)
		}
		return fmt.Errorf("decode %s: %w", path, err)
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	tp.Tags = out
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(tp); err != nil {
		return fmt.Errorf("encode registry entry: %w", err)
	}
	return store.WriteAtomic(path, buf.Bytes(), 0o644)
}

// Slug lowercases a project name and replaces runs of non-alnum with a
// single dash, so "Demo Bot" -> "demo-bot.toml".
func Slug(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
