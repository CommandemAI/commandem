package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

const (
	localGitBodyCanary610  = "PRIVATE_GIT_CLI_BODY_610"
	localGitFixtureBody610 = localGitBodyCanary610 + " **Markdown** λ.\r\n[[reference]].\n\n"
)

func localGitReceiptHasPrivateContent610(out string) bool {
	// JSON escapes the fixture's newlines, so the full raw body cannot observe
	// a body-only receipt leak. This ASCII canary survives that serialization.
	return strings.Contains(out, localGitBodyCanary610) || strings.Contains(out, "reference.txt")
}

func TestLocalGitReceiptPrivacyObserverRejectsEscapedBodyOnlyLeak(t *testing.T) {
	t.Parallel()
	healthy := string(localAdapterJSON610(t, map[string]any{
		"schema_version": 1, "action": "apply", "collaboration_sync": nil,
		"git_delivery": map[string]string{"binding_id": "local-git-cli", "state": "done"},
	}))
	if localGitReceiptHasPrivateContent610(healthy) {
		t.Fatal("Git receipt observer rejected content-free JSON")
	}
	attachmentOnly := string(localAdapterJSON610(t, map[string]string{"attachment": "reference.txt"}))
	if !localGitReceiptHasPrivateContent610(attachmentOnly) {
		t.Fatal("Git receipt observer missed attachment-only JSON")
	}
	bodyOnly := string(localAdapterJSON610(t, map[string]string{"body": localGitFixtureBody610}))
	if !json.Valid([]byte(bodyOnly)) || strings.Contains(bodyOnly, localGitFixtureBody610) || strings.Contains(bodyOnly, "reference.txt") || !strings.Contains(bodyOnly, localGitBodyCanary610) {
		t.Fatal("body-only JSON control did not deliver the escaped representation")
	}
	t.Log("escaped JSON body-only control delivered: rawBodyPresent=false ASCIIcanaryPresent=true attachmentPresent=false")
	if !localGitReceiptHasPrivateContent610(bodyOnly) {
		t.Fatal("Git receipt observer missed JSON-escaped body-only leak")
	}
}

// These controls exercise the compiled main, not execVerb. Every selected Git
// remote is a temporary local bare repository. Environment and support state
// are explicit, so neither provider credentials nor the operator's Git config
// can enter the fixture.
func localAdapterRun610(t *testing.T, c *cli, env []string, stdin []byte, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binPath, args...)
	command.Env = append([]string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_NO_DOTENV=1", "COMMANDEM_LANG=en"}, env...)
	command.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if ctx.Err() != nil {
		t.Fatal("local adapter CLI exceeded its bounded fixture deadline", ctx.Err())
	}
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal("could not execute the real adapter CLI", err)
	}
	return stdout.String(), stderr.String(), code
}

func localAdapterEnvelope610(t *testing.T, out, action, field string) json.RawMessage {
	t.Helper()
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(out), &envelope) != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != fmt.Sprintf("%q", action) || string(envelope["collaboration_sync"]) != "null" || len(envelope[field]) == 0 {
		t.Fatal("actual binary omitted its exact standalone adapter envelope")
	}
	return envelope[field]
}

func localAdapterJSON610(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func localAdapterWrite610(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

type localGitDelivery610 struct {
	c                                       *cli
	checkout, bare, support, git, temporary string
	request                                 collabsync.GitDeliveryRequest
}

func newLocalGitDelivery610(t *testing.T) localGitDelivery610 {
	t.Helper()
	c := newCLI(t)
	canonical, err := filepath.EvalSymlinks(c.home)
	if err != nil {
		t.Fatal(err)
	}
	c.home = canonical
	// The real child has a deliberately minimal environment. On macOS an
	// omitted TMPDIR falls back to the /tmp symlink, which the adapter's owned
	// workspace parent validation correctly refuses. Use a separate canonical
	// private temp root; clone churn stays outside HOME's byte/mtime witnesses.
	temporary, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("local Git is required by the hermetic acceptance fixture", err)
	}
	f := localGitDelivery610{c: c, checkout: filepath.Join(c.home, "ordinary"), bare: filepath.Join(c.home, "remote.git"), support: filepath.Join(c.home, "support"), git: git, temporary: temporary}
	for _, path := range []string{f.checkout, f.bare} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	f.gitBytes(t, f.bare, "init", "--bare", "--quiet")
	f.gitBytes(t, f.checkout, "init", "--quiet", "-b", "main")
	localAdapterWrite610(t, filepath.Join(f.checkout, "ordinary.md"), []byte("Ordinary tracked content\n"))
	localAdapterWrite610(t, filepath.Join(f.checkout, ".gitignore"), []byte("ignored.md\n"))
	f.gitBytes(t, f.checkout, "add", "ordinary.md", ".gitignore")
	f.gitBytes(t, f.checkout, "commit", "--quiet", "-m", "Initialize local fixture")
	f.gitBytes(t, f.checkout, "remote", "add", "origin", f.bare)
	f.gitBytes(t, f.checkout, "push", "--quiet", "-u", "origin", "main")
	f.gitBytes(t, f.bare, "symbolic-ref", "HEAD", "refs/heads/main")
	localAdapterWrite610(t, filepath.Join(f.checkout, "untracked.md"), []byte("Ordinary untracked content\n"))
	localAdapterWrite610(t, filepath.Join(f.checkout, "ignored.md"), []byte("Ordinary ignored content\n"))
	f.request = collabsync.GitDeliveryRequest{
		SchemaVersion: 1, BindingID: "local-git-cli", Account: "origin", Profile: "fixture",
		Selection: collabsync.GitSelection{Repository: f.checkout, Remote: "origin", Branch: "main", Namespace: "Commandem"},
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "cli-comment", Revision: "r1", Body: localGitFixtureBody610,
			Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "fixture-project", ObjectID: "fixture-project"}, Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
			Attachments: []collabsync.AttachmentRef{{ID: "attachment-ref", Name: "reference.txt", Digest: "sha256:reference"}}},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	return f
}

func (f localGitDelivery610) gitBytes(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	prefix := []string{"--no-optional-locks", "-c", "commit.gpgSign=false", "-c", "protocol.file.allow=always", "-C", dir}
	if args[0] != "clone" {
		prefix = append(prefix, "-c", "core.hooksPath="+os.DevNull)
	}
	command := exec.Command(f.git, append(prefix, args...)...)
	command.Env = []string{"HOME=" + f.c.home, "PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com"}
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("local Git fixture %v failed: %v\n%s", args, err, out)
	}
	return out
}

func (f localGitDelivery610) run(t *testing.T, raw []byte, args ...string) (string, string, int) {
	t.Helper()
	return localAdapterRun610(t, f.c, []string{"COMMANDEM_HOME=" + f.support, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "TMPDIR=" + f.temporary}, raw, args...)
}

func (f localGitDelivery610) preview(t *testing.T) collabsync.GitDeliveryPlan {
	t.Helper()
	out, stderr, code := f.run(t, localAdapterJSON610(t, f.request), "sync", "collaboration", "--preview-git-delivery", "-", "--json")
	var plan collabsync.GitDeliveryPlan
	if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "preview", "git_delivery_plan"), &plan) != nil || !plan.Review.Allowed || plan.Digest == "" {
		t.Fatalf("actual Git preview failed: exit=%d stderr=%s", code, stderr)
	}
	return plan
}

func ordinaryGitTree610(t *testing.T, root string) map[string]collaborationFileModesEntry {
	t.Helper()
	entries := collaborationFileModesTree(t, root)
	for path, value := range entries {
		if path == ".git/commandem-collabsync" || strings.HasPrefix(path, ".git/commandem-collabsync/") {
			delete(entries, path)
			continue
		}
		// The explicitly owned child changes its ancestor directory mtimes.
		// Every ordinary file's mode, mtime and exact bytes still participate.
		if value.Mode.IsDir() {
			value.ModTime = 0
			entries[path] = value
		}
	}
	return entries
}

func TestLocalGitDeliveryCLIRealBinaryRoundTripAndReplay(t *testing.T) {
	t.Parallel()
	f := newLocalGitDelivery610(t)
	before := collaborationFileModesTree(t, f.c.home)
	plan := f.preview(t)
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("Git preview wrote persistent fixture files")
	}
	ordinary := ordinaryGitTree610(t, f.checkout)
	initialHead := string(f.gitBytes(t, f.checkout, "rev-parse", "HEAD"))
	raw := localAdapterJSON610(t, plan)
	out, stderr, code := f.run(t, raw, "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", plan.Digest, "--json")
	var first collabsync.GitDeliveryResult
	if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_delivery"), &first) != nil || !first.Created || first.State != collabsync.DeliveryDone || first.OperationID == "" || first.RemoteRevision == "" {
		t.Fatalf("actual approved Git delivery failed: exit=%d stderr=%s", code, stderr)
	}
	if localGitReceiptHasPrivateContent610(out) {
		t.Fatal("delivery result exposed source content")
	}
	remoteTip := strings.TrimSpace(string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main")))
	f.gitBytes(t, f.bare, "merge-base", "--is-ancestor", first.RemoteRevision, remoteTip)
	managed := strings.Split(strings.TrimSpace(string(f.gitBytes(t, f.bare, "ls-tree", "-r", "--name-only", "main", "--", "Commandem/comments"))), "\n")
	if len(managed) != 1 || !strings.HasSuffix(managed[0], ".md") {
		t.Fatal("actual remote did not receive one managed document")
	}
	remote := f.gitBytes(t, f.bare, "show", first.RemoteRevision+":"+managed[0])
	_, body, framed := bytes.Cut(remote, []byte("\n---\n"))
	if !framed || !bytes.Equal(body, []byte(f.request.Source.Body)) {
		t.Fatal("actual delivered commit lost exact portable Markdown")
	}
	statePath := filepath.Join(f.support, "collaboration-operations.json")
	stateBefore, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code = f.run(t, raw, "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", plan.Digest, "--json")
	var replay collabsync.GitDeliveryResult
	if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_delivery"), &replay) != nil || replay.Created || replay.OperationID != first.OperationID || replay.RemoteRevision != first.RemoteRevision {
		t.Fatal("exact real-binary replay changed delivery identity")
	}
	stateAfter, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(stateBefore, stateAfter) || strings.TrimSpace(string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main"))) != remoteTip {
		t.Fatal("replay changed saved state or remote commit")
	}
	for _, count := range []int{1, 0} {
		out, stderr, code = f.run(t, nil, "sync", "collaboration", "--pull-git-binding", f.request.BindingID, "--json")
		var pull struct {
			BindingID  string `json:"binding_id"`
			EventCount int    `json:"event_count"`
		}
		if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_pull"), &pull) != nil || pull.BindingID != f.request.BindingID || pull.EventCount != count || strings.Contains(out, "PRIVATE_GIT_CLI_BODY_610") {
			t.Fatal("saved Pull lost deduplication/content boundary", code, stderr, pull)
		}
	}
	state, _, err := collabsync.InspectOperationsState(collabsync.NewOperationsStore(statePath, nil))
	if err != nil || len(state.CapabilityOutbox) != 1 || len(state.CapabilityReceipts) != 1 || len(state.CapabilityInbox) != 1 || state.CapabilityInbox[0].State != collabsync.InboxPending {
		t.Fatal("binary workflow lost shared delivery/pending-observation state", err)
	}
	if string(f.gitBytes(t, f.checkout, "rev-parse", "HEAD")) != initialHead || !reflect.DeepEqual(ordinary, ordinaryGitTree610(t, f.checkout)) {
		t.Fatal("actual delivery/Pull changed ordinary checkout files or Git state")
	}
}

func TestLocalGitDeliveryCLIRefusesWrongApprovalAndChangedPlan(t *testing.T) {
	t.Parallel()
	f := newLocalGitDelivery610(t)
	plan := f.preview(t)
	for _, changed := range []bool{false, true} {
		candidate := plan
		approved := plan.Digest
		if changed {
			candidate.Request.Source.Body = "unreviewed replacement"
		} else {
			approved = "sha256:" + strings.Repeat("0", 64)
		}
		before := collaborationFileModesTree(t, f.c.home)
		out, stderr, code := f.run(t, localAdapterJSON610(t, candidate), "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", approved, "--json")
		if code != 1 || out != "" || !strings.Contains(stderr, "Git delivery refused") || strings.Contains(stderr, "PRIVATE_GIT_CLI_BODY_610") {
			t.Fatal("unreviewed Git operation was accepted or exposed content", code, stderr)
		}
		if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
			t.Fatal("unreviewed operation changed remote, checkout or saved state")
		}
	}
}

func TestLocalGitDeliveryCLIStaleApprovedUpdatePreservesRemoteWinner(t *testing.T) {
	t.Parallel()
	f := newLocalGitDelivery610(t)
	create := f.preview(t)
	out, stderr, code := f.run(t, localAdapterJSON610(t, create), "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", create.Digest, "--json")
	var delivered collabsync.GitDeliveryResult
	if code != 0 || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_delivery"), &delivered) != nil || delivered.State != collabsync.DeliveryDone {
		t.Fatal("stale-write fixture's initial delivery was not delivered", code, stderr)
	}
	f.request.Operation = collabsync.OperationEdit
	f.request.Source.Revision = "r2"
	f.request.Source.Body = "STALE_APPROVED_GIT_REPLACEMENT_610\n"
	stale := f.preview(t)
	if stale.Digest == "" || stale.Review.Digest == "" || stale.Digest == stale.Review.Digest {
		t.Fatal("stale fixture did not deliver distinct outer approval and inner review identities")
	}
	t.Logf("stale approval fixture: outer=%s inner=%s distinct=true", stale.Digest, stale.Review.Digest)
	if stale.ExpectedRevision != delivered.RemoteRevision {
		t.Fatal("stale-write fixture did not bind the initial delivered revision")
	}
	writer := filepath.Join(f.c.home, "second-writer")
	f.gitBytes(t, f.c.home, "clone", "--quiet", "--no-hardlinks", f.bare, writer)
	managed := strings.TrimSpace(string(f.gitBytes(t, f.bare, "ls-tree", "-r", "--name-only", "main", "--", "Commandem/comments")))
	raw, err := os.ReadFile(filepath.Join(writer, filepath.FromSlash(managed)))
	if err != nil {
		t.Fatal(err)
	}
	header, _, framed := bytes.Cut(raw, []byte("\n---\n"))
	if !framed {
		t.Fatal("remote winner fixture lacked managed frontmatter")
	}
	winner := append(append(append([]byte(nil), header...), []byte("\n---\n")...), []byte("ORDINARY_GIT_REMOTE_WINNER_610\n")...)
	localAdapterWrite610(t, filepath.Join(writer, filepath.FromSlash(managed)), winner)
	f.gitBytes(t, writer, "add", "--", managed)
	f.gitBytes(t, writer, "commit", "--quiet", "-m", "Ordinary independent managed edit")
	f.gitBytes(t, writer, "push", "--quiet", "origin", "main")
	remoteTip := string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main"))
	ordinary := ordinaryGitTree610(t, f.checkout)
	out, stderr, code = f.run(t, localAdapterJSON610(t, stale), "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", stale.Digest, "--json")
	if code != 1 || out != "" || !strings.Contains(stderr, "Git delivery refused") {
		t.Fatal("stale approved writer was accepted", code, stderr)
	}
	if string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main")) != remoteTip || !bytes.Equal(f.gitBytes(t, f.bare, "show", "main:"+managed), winner) || !reflect.DeepEqual(ordinary, ordinaryGitTree610(t, f.checkout)) {
		t.Fatal("stale approved write changed remote winner or ordinary checkout")
	}
	state, _, err := collabsync.InspectOperationsState(collabsync.NewOperationsStore(filepath.Join(f.support, "collaboration-operations.json"), nil))
	if err != nil || len(state.CapabilityOutbox) != 2 {
		t.Fatal("stale approved attempt did not retain its honest durable outcome", err)
	}
	found := false
	for _, op := range state.CapabilityOutbox {
		if op.ReviewDigest == stale.Digest {
			found = true
			t.Logf("retained stale attempt: approved_outer_match=true state=%s result_present=%t", op.State, op.Result != nil)
			if op.State == collabsync.DeliveryDone || op.Result != nil {
				t.Fatal("stale approved attempt falsely reported completion")
			}
		}
	}
	if !found {
		t.Fatal("stale attempt lost its exact original review identity")
	}
}

func TestLocalGitDeliveryCLIInvalidFlagsRefuseBeforeCallableGit(t *testing.T) {
	t.Parallel()
	f := newLocalGitDelivery610(t)
	tools := filepath.Join(f.c.home, "tripwire-tools")
	marker := filepath.Join(f.c.home, "git-called")
	if err := os.Mkdir(tools, 0700); err != nil {
		t.Fatal(err)
	}
	tripwire := filepath.Join(tools, "git")
	if err := os.WriteFile(tripwire, []byte("#!/bin/sh\nprintf 'called\\n' >> \"$HOME/git-called\"\nexit 93\n"), 0700); err != nil {
		t.Fatal(err)
	}
	probe := exec.Command(tripwire, "--version")
	probe.Env = []string{"HOME=" + f.c.home, "PATH=" + tools}
	if probe.Run() == nil {
		t.Fatal("callable Git negative fixture failed to refuse")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("Git tripwire was not actually delivered", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, f.c.home)
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-git-delivery", "-", "--pull=false", "--json"},
		{"sync", "collaboration", "--apply-git-delivery", "-", "--json"},
		{"sync", "planning", "--preview-git-delivery", "-", "--json"},
	} {
		out, stderr, code := localAdapterRun610(t, f.c, []string{"COMMANDEM_HOME=" + f.support, "PATH=" + tools}, []byte("unread-git-private-canary"), args...)
		if code != 2 || out != "" || strings.Contains(stderr, "unread-git-private-canary") {
			t.Fatal("invalid Git flags reached private input", code, stderr)
		}
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("invalid flags invoked Git or changed fixture state")
	}
}

func seedAbandonedAdapterFixture610(t *testing.T, support string) string {
	t.Helper()
	root := filepath.Join(support, "incognito", "adapter-stale-fixture")
	localAdapterWrite610(t, filepath.Join(root, "tombstone.json"), []byte(`{"schema_version":1,"id":"adapter-stale-fixture","provider":"claude","pid":1073741824,"state":"active"}`))
	artifact := []byte("UNRELATED_INCOGNITO_ARTIFACT_CANARY_610\x00\xff")
	localAdapterWrite610(t, filepath.Join(root, "attachments", "private.bin"), artifact)
	t.Logf("startup witness seeded: artifact_sha256=%x bytes=%d", sha256.Sum256(artifact), len(artifact))
	return root
}

func TestLocalAdapterPreviewsPreserveUnrelatedIncognitoStartupArtifacts(t *testing.T) {
	t.Parallel()
	// Opposite real-main control: the exact fixture must be eligible for normal
	// crash cleanup. A marker outside the real support path would be INVALID.
	c := newCLI(t)
	support := filepath.Join(c.home, "support")
	root := seedAbandonedAdapterFixture610(t, support)
	_, stderr, code := localAdapterRun610(t, c, []string{"COMMANDEM_HOME=" + support}, nil, "version")
	if code != 0 {
		t.Fatal("normal startup control failed", code, stderr)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("startup marker was not delivered to real crash cleanup", err)
	}
	t.Log("opposite real-main version control removed the seeded root")
	t.Run("valid-git-preview", func(t *testing.T) {
		f := newLocalGitDelivery610(t)
		root := seedAbandonedAdapterFixture610(t, f.support)
		before := collaborationFileModesTree(t, root)
		out, stderr, code := f.run(t, localAdapterJSON610(t, f.request), "sync", "collaboration", "--preview-git-delivery", "-", "--json")
		var plan collabsync.GitDeliveryPlan
		if code != 0 || json.Unmarshal(localAdapterEnvelope610(t, out, "preview", "git_delivery_plan"), &plan) != nil || !plan.Review.Allowed {
			t.Fatal("startup witness did not receive an actual valid Git preview", code, stderr)
		}
		assertAdapterStartupWitness610(t, root, before)
	})
	t.Run("valid-webdav-preview", func(t *testing.T) {
		f := newLocalDAVDelivery610(t)
		root := seedAbandonedAdapterFixture610(t, f.support)
		before := collaborationFileModesTree(t, root)
		out, stderr, code := f.run(t, "", localAdapterJSON610(t, f.request), "sync", "collaboration", "--preview-webdav-delivery", "-", "--json")
		var plan collabsync.WebDAVDeliveryPlan
		if code != 0 || json.Unmarshal(localAdapterEnvelope610(t, out, "preview", "webdav_delivery_plan"), &plan) != nil || !plan.Review.Allowed {
			t.Fatal("startup witness did not receive an actual valid WebDAV preview", code, stderr)
		}
		assertAdapterStartupWitness610(t, root, before)
	})
	t.Run("valid-obsidian-setup-preview", func(t *testing.T) {
		f := newBindingSetupCLI(t)
		vault := filepath.Join(f.c.home, "startup-vault")
		if err := os.MkdirAll(filepath.Join(vault, ".obsidian"), 0700); err != nil {
			t.Fatal(err)
		}
		f.request.Directory, f.request.ObsidianVault = "", vault
		root := seedAbandonedAdapterFixture610(t, f.support)
		before := collaborationFileModesTree(t, root)
		out, stderr, code := f.run(bindingSetupJSON(t, f.request), "sync", "collaboration", "--preview-local-markdown-setup", "-", "--json")
		var response bindingSetupCLIResponse
		if code != 0 || json.Unmarshal([]byte(out), &response) != nil || response.Plan == nil || response.Plan.FileMode != "obsidian_vault" {
			t.Fatal("startup witness did not receive an actual valid saved-vault preview", code, stderr)
		}
		assertAdapterStartupWitness610(t, root, before)
	})
	for _, operation := range []string{"preview-git-delivery", "preview-webdav-delivery", "preview-local-markdown-setup"} {
		t.Run(operation, func(t *testing.T) {
			c := newCLI(t)
			support := filepath.Join(c.home, "support")
			root := seedAbandonedAdapterFixture610(t, support)
			before := collaborationFileModesTree(t, root)
			out, stderr, code := localAdapterRun610(t, c, []string{"COMMANDEM_HOME=" + support}, []byte("unread-private-canary"), "sync", "collaboration", "--"+operation, "-", "--pull=false", "--json")
			if code != 2 || out != "" || strings.Contains(stderr, "unread-private-canary") {
				t.Fatal("mixed preview flags reached private input or returned success", code, stderr)
			}
			assertAdapterStartupWitness610(t, root, before)
		})
	}
}

func assertAdapterStartupWitness610(t *testing.T, root string, before map[string]collaborationFileModesEntry) {
	t.Helper()
	if _, err := os.Stat(root); err != nil {
		t.Fatal("no-write preview deleted unrelated abandoned incognito artifact", err)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, root)) {
		t.Fatal("no-write preview changed unrelated incognito bytes/modes/mtime")
	}
	t.Logf("preview preserved startup witness: artifact_sha256=%x", sha256.Sum256([]byte(before[filepath.Join("attachments", "private.bin")].Content)))
}
