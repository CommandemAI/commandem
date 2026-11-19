package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestCommentThreadCLILocalRoundTripAcrossProjectCampaignMission proves, through
// the real built binary (not the in-process cmd/commandem unit tests), that a
// user can add/list-view/edit/delete a durable LOCAL comment thread on all
// three native target kinds Mission 608 defines: Project, Campaign, and
// Mission. This is the CLI-parity slice of Task 9 (t-11bb0c56) -- desktop
// already has a bounded thread sheet for all three; this is the equivalent
// proof for `commandem comment thread`.
func TestCommentThreadCLILocalRoundTripAcrossProjectCampaignMission(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("ThreadDemo")
	if _, stderr, code := c.run("roadmap", "ThreadDemo", "--add-campaign", "Ship the thing", "--status", "now"); code != 0 {
		t.Fatalf("add-campaign: exit=%d stderr=%s", code, stderr)
	}
	if _, stderr, code := c.run("roadmap", "ThreadDemo", "--add", "Write the docs", "--status", "now"); code != 0 {
		t.Fatalf("add mission: exit=%d stderr=%s", code, stderr)
	}
	manifest, err := registry.LoadManifest(dir)
	if err != nil || len(manifest.Campaigns) != 1 || len(manifest.Missions) != 1 || manifest.Campaigns[0].Id == "" || manifest.Missions[0].Id == "" {
		t.Fatalf("roadmap fixture identity: %+v err=%v", manifest, err)
	}
	campaignID, missionID := manifest.Campaigns[0].Id, manifest.Missions[0].Id

	readThread := func(args ...string) collabsync.ThreadView {
		out, stderr, code := c.run(args...)
		if code != 0 {
			t.Fatalf("%v: exit=%d stderr=%s", args, code, stderr)
		}
		var payload struct {
			LocalComments collabsync.ThreadView `json:"local_comments"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("%v: decode %v: %s", args, err, out)
		}
		return payload.LocalComments
	}

	// roundTrip exercises add, list/view (no mutation flag), edit, and delete
	// against one target kind, selected by targetFlag (empty = Project, the
	// default target).
	roundTrip := func(label string, wantKind collabsync.TargetKind, wantObjectID string, targetFlag ...string) {
		base := func(rest ...string) []string {
			args := []string{"comment", "thread", "ThreadDemo"}
			args = append(args, targetFlag...)
			return append(args, rest...)
		}

		view := readThread(base("--add", label+" note", "--json")...)
		if !view.Exists || len(view.Comments) != 1 || view.Comments[0].Body != label+" note" {
			t.Fatalf("%s add = %+v", label, view)
		}
		if view.Thread.Target.Kind != wantKind || view.Thread.Target.ObjectID != wantObjectID {
			t.Fatalf("%s add target = %+v, want kind=%s object=%s", label, view.Thread.Target, wantKind, wantObjectID)
		}
		id := view.Comments[0].ID

		// list/view: no mutation flag at all must be a pure read.
		view = readThread(base("--json")...)
		if len(view.Comments) != 1 || view.Comments[0].ID != id {
			t.Fatalf("%s list/view = %+v", label, view)
		}

		view = readThread(base("--edit", id, "--body", label+" note edited", "--json")...)
		if view.Comments[0].Body != label+" note edited" || len(view.Revisions) != 2 {
			t.Fatalf("%s edit = %+v", label, view)
		}

		view = readThread(base("--delete", id, "--json")...)
		if !view.Comments[0].Tombstone || len(view.Revisions) != 3 {
			t.Fatalf("%s delete = %+v", label, view)
		}
	}

	roundTrip("project", collabsync.TargetProject, "ThreadDemo")
	roundTrip("campaign", collabsync.TargetCampaign, campaignID, "--campaign-id", campaignID)
	roundTrip("mission", collabsync.TargetMission, missionID, "--mission-id", missionID)

	out, stderr, code := c.run("comment", "thread", "ThreadDemo", "--counts", "--json")
	if code != 0 {
		t.Fatalf("counts: exit=%d stderr=%s", code, stderr)
	}
	var counts struct {
		LocalCommentCounts []collabsync.ThreadCount `json:"local_comment_counts"`
	}
	if err := json.Unmarshal([]byte(out), &counts); err != nil || len(counts.LocalCommentCounts) != 3 {
		t.Fatalf("counts = %+v err=%v out=%s", counts, err, out)
	}
	seenKinds := map[collabsync.TargetKind]bool{}
	for _, count := range counts.LocalCommentCounts {
		seenKinds[count.Target.Kind] = true
		if count.Count != 0 {
			// Every thread's one comment was tombstoned above; counts exclude
			// tombstones, so every projection must read back to zero.
			t.Fatalf("tombstoned comments must not count: %+v", counts.LocalCommentCounts)
		}
	}
	for _, kind := range []collabsync.TargetKind{collabsync.TargetProject, collabsync.TargetCampaign, collabsync.TargetMission} {
		if !seenKinds[kind] {
			t.Fatalf("counts missing target kind %s: %+v", kind, counts.LocalCommentCounts)
		}
	}
}

// forgeCommentCLISource builds the collabsync.Source for a native project
// comment, suitable for a ForgeCommentWriteRequest. The forge adapter is a
// standalone, content-addressed write surface (it takes the forge posture and
// the comment's content directly in the request; it does not re-read the
// project's commandem.toml), so this exercises exactly the contract point a
// product caller (desktop today; the CLI/mobile wiring Task 9 still owes) is
// responsible for: resolving the project's forge posture and handing it, plus
// the reviewed comment body, to this adapter.
func forgeCommentCLISource(project string, comment collabsync.CommentEntry) collabsync.Source {
	return collabsync.Source{
		Kind:       collabsync.ArtifactComment,
		ID:         comment.ID,
		Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: project, ObjectID: project},
		Revision:   comment.Revision,
		Body:       comment.Body,
		Visibility: collabsync.VisibilityShared,
		Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
	}
}

// TestForgeCommentWriteCLIRefusesForgeNoneAndPreservesLocalComment is the
// forge=none negative test: previewing a forge comment mirror for a project
// whose posture is "none" through the real `commandem sync collaboration
// --preview-forge-comment` CLI surface must refuse cleanly (non-zero exit, no
// stdout payload, no durable state written), and the native local comment the
// mirror would have mirrored must be completely unaffected -- it was already
// durable before the (unavailable) external destination was ever considered.
func TestForgeCommentWriteCLIRefusesForgeNoneAndPreservesLocalComment(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("ForgeNoneDemo")

	addOut, stderr, code := c.run("comment", "thread", "ForgeNoneDemo", "--add", "local only note", "--json")
	if code != 0 {
		t.Fatalf("add local comment: exit=%d stderr=%s", code, stderr)
	}
	var added struct {
		LocalComments collabsync.ThreadView `json:"local_comments"`
	}
	if err := json.Unmarshal([]byte(addOut), &added); err != nil || len(added.LocalComments.Comments) != 1 {
		t.Fatalf("decode local comment: %v: %s", err, addOut)
	}
	native := added.LocalComments.Comments[0]

	request := collabsync.ForgeCommentWriteRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion,
		BindingID:     "forge-none-binding",
		Forge:         "none",
		Account:       "octo",
		Profile:       "default",
		Owner:         "octo",
		Repo:          "forgenonedemo",
		Issue:         1,
		StateDir:      filepath.Join(c.home, "forge-state"),
		Source:        forgeCommentCLISource("ForgeNoneDemo", native),
		Operation:     collabsync.OperationCreate,
		Acknowledged:  true,
	}
	requestPath := filepath.Join(c.home, "forge-request.json")
	writeJSONFile(t, requestPath, request)

	out, stderr, code := c.run("sync", "collaboration", "--preview-forge-comment", requestPath, "--json")
	if code == 0 || out != "" {
		t.Fatalf("forge=none preview must refuse cleanly with no stdout payload: exit=%d out=%s stderr=%s", code, out, stderr)
	}
	if !strings.Contains(stderr, `forge = "none"`) || !strings.Contains(stderr, "stay in the local thread") {
		t.Fatalf("forge=none refusal did not disclose cleanly: %s", stderr)
	}

	// No operations/bindings were staged by the refused preview.
	syncOut, stderr, code := c.run("sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("sync collaboration read: exit=%d stderr=%s", code, stderr)
	}
	var snapshot struct {
		CollaborationSync collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(syncOut), &snapshot); err != nil {
		t.Fatalf("decode sync collaboration: %v: %s", err, syncOut)
	}
	if len(snapshot.CollaborationSync.Operations) != 0 || len(snapshot.CollaborationSync.Bindings) != 0 {
		t.Fatalf("forge=none preview staged durable state: %+v", snapshot.CollaborationSync)
	}

	// The local comment is unaffected: still readable, unchanged, not tombstoned.
	readOut, stderr, code := c.run("comment", "thread", "ForgeNoneDemo", "--json")
	if code != 0 {
		t.Fatalf("read local comment: exit=%d stderr=%s", code, stderr)
	}
	var after struct {
		LocalComments collabsync.ThreadView `json:"local_comments"`
	}
	if err := json.Unmarshal([]byte(readOut), &after); err != nil || len(after.LocalComments.Comments) != 1 {
		t.Fatalf("decode local comment after refusal: %v: %s", err, readOut)
	}
	if after.LocalComments.Comments[0].ID != native.ID || after.LocalComments.Comments[0].Body != "local only note" || after.LocalComments.Comments[0].Tombstone {
		t.Fatalf("local comment lost or changed after a refused mirror attempt: %+v", after.LocalComments.Comments[0])
	}
}

// TestForgeCommentWriteCLITransientNetworkFailureRetainsLocalCommentAndRecordsRetry
// is the offline negative test: the native local comment already persisted
// (Mission 608.8's atomic local-first ordering -- the local write always
// happens before any optional mirror is even attempted), then a reviewed
// forge-comment mirror attempt hits a transient network/server failure. The
// durable outbox operation must land in "retry" (never "failed" -- a
// transient failure is retried, not given up on), the error must say the
// local comment is safe, and the native local comment must be completely
// unaffected by the failed mirror.
//
// The failure is injected via a fake `gh` on PATH (the same hermetic pattern
// internal/collabsync's own forge_comment_write_test.go and this package's
// planning_github_account_test.go use for the real `gh` CLI boundary) rather
// than a real network outage, so the test stays fast and deterministic while
// still exercising the real classifyGHResult error path end to end through
// the built binary.
func TestForgeCommentWriteCLITransientNetworkFailureRetainsLocalCommentAndRecordsRetry(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("ForgeOfflineDemo")

	addOut, stderr, code := c.run("comment", "thread", "ForgeOfflineDemo", "--add", "local note", "--json")
	if code != 0 {
		t.Fatalf("add local comment: exit=%d stderr=%s", code, stderr)
	}
	var added struct {
		LocalComments collabsync.ThreadView `json:"local_comments"`
	}
	if err := json.Unmarshal([]byte(addOut), &added); err != nil || len(added.LocalComments.Comments) != 1 {
		t.Fatalf("decode local comment: %v: %s", err, addOut)
	}
	native := added.LocalComments.Comments[0]

	request := collabsync.ForgeCommentWriteRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion,
		BindingID:     "forge-offline-binding",
		Forge:         "github",
		Account:       "octo",
		Profile:       "focused",
		Owner:         "octo",
		Repo:          "ForgeOfflineDemo",
		Issue:         7,
		StateDir:      filepath.Join(c.home, "forge-state"),
		Source:        forgeCommentCLISource("ForgeOfflineDemo", native),
		Operation:     collabsync.OperationCreate,
		Acknowledged:  true,
	}
	requestPath := filepath.Join(c.home, "forge-request.json")
	writeJSONFile(t, requestPath, request)

	// Preview never calls gh for an available (github) forge posture --
	// Describe() is a static capability description -- so it succeeds with no
	// fake gh on PATH yet, matching the real `gh`-absent dev/CI boundary.
	previewOut, stderr, code := c.run("sync", "collaboration", "--preview-forge-comment", requestPath, "--json")
	if code != 0 {
		t.Fatalf("preview: exit=%d stderr=%s", code, stderr)
	}
	var preview struct {
		Plan collabsync.ForgeCommentWritePlan `json:"forge_comment_plan"`
	}
	if err := json.Unmarshal([]byte(previewOut), &preview); err != nil || !preview.Plan.Review.Allowed || preview.Plan.Review.Digest == "" {
		t.Fatalf("decode preview plan: %v: %s", err, previewOut)
	}
	planPath := filepath.Join(c.home, "forge-plan.json")
	writeJSONFile(t, planPath, preview.Plan)

	ghDir := t.TempDir()
	logPath := filepath.Join(ghDir, "calls")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_GH_CALLS"
case "$*" in
  'auth token --hostname github.com --user octo')
    printf 'fixture-credential\n' ;;
  'api --hostname github.com --method GET user --jq .login')
    test "$GH_TOKEN" = fixture-credential || exit 12
    printf 'octo\n' ;;
  'api --hostname github.com --method POST repos/octo/ForgeOfflineDemo/issues/7/comments --input -')
    test "$GH_TOKEN" = fixture-credential || exit 13
    printf 'HTTP 503: Service Unavailable\n' >&2
    exit 1 ;;
  *) exit 15 ;;
esac
`
	if err := os.WriteFile(filepath.Join(ghDir, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	offlineEnv := []string{"PATH=" + ghDir + string(os.PathListSeparator) + os.Getenv("PATH"), "FIXTURE_GH_CALLS=" + logPath}

	applyOut, stderr, code := c.runEnv(offlineEnv, "sync", "collaboration", "--apply-forge-comment", planPath, "--approve-digest", preview.Plan.Review.Digest, "--json")
	if code == 0 || applyOut != "" {
		t.Fatalf("transient gh failure must not report success: exit=%d out=%s stderr=%s", code, applyOut, stderr)
	}
	if !strings.Contains(stderr, "will mirror on retry") || !strings.Contains(stderr, "local comment is saved") {
		t.Fatalf("failure did not disclose that the local comment is safe and will retry: %s", stderr)
	}
	if calls, err := os.ReadFile(logPath); err != nil || !strings.Contains(string(calls), "--method POST") {
		t.Fatalf("offline simulation never reached the gh post call: err=%v calls=%s", err, calls)
	}

	syncOut, stderr, code := c.run("sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("sync collaboration read: exit=%d stderr=%s", code, stderr)
	}
	var snapshot struct {
		CollaborationSync collabsync.CollaborationSurfaceSnapshot `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(syncOut), &snapshot); err != nil {
		t.Fatalf("decode sync collaboration: %v: %s", err, syncOut)
	}
	if len(snapshot.CollaborationSync.Operations) != 1 {
		t.Fatalf("expected exactly one durable outbox operation: %+v", snapshot.CollaborationSync.Operations)
	}
	op := snapshot.CollaborationSync.Operations[0]
	if op.State != collabsync.DeliveryRetry || op.Attempts != 1 {
		t.Fatalf("transient forge failure must land the operation in retry, not failed/done: %+v", op)
	}

	// The native local comment is completely unaffected by the failed mirror.
	readOut, stderr, code := c.run("comment", "thread", "ForgeOfflineDemo", "--json")
	if code != 0 {
		t.Fatalf("read local comment: exit=%d stderr=%s", code, stderr)
	}
	var after struct {
		LocalComments collabsync.ThreadView `json:"local_comments"`
	}
	if err := json.Unmarshal([]byte(readOut), &after); err != nil || len(after.LocalComments.Comments) != 1 {
		t.Fatalf("decode local comment after transient failure: %v: %s", err, readOut)
	}
	if after.LocalComments.Comments[0].ID != native.ID || after.LocalComments.Comments[0].Body != "local note" || after.LocalComments.Comments[0].Tombstone {
		t.Fatalf("local comment lost or changed after a transient mirror failure: %+v", after.LocalComments.Comments[0])
	}
}
