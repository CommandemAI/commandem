package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitDeliveryFixture(t *testing.T) (*OperationsStore, GitDeliveryRequest) {
	t.Helper()
	clone := gitAdapterConformanceRepo(t)
	return NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil), GitDeliveryRequest{SchemaVersion: GitDeliverySchemaVersion, BindingID: "git-delivery", Account: "origin", Profile: "default", Selection: GitSelection{Repository: clone, Remote: "origin", Branch: "collab", Namespace: "managed"}, Source: testCommentSource(), Operation: OperationCreate, Acknowledged: true}
}

func TestGitDeliveryPrivateNetworkDestinationRefusesBeforeObservation(t *testing.T) {
	_, request := gitDeliveryFixture(t)
	shippingGit(t, request.Selection.Repository, "remote", "set-url", "origin", "https://example.invalid/private.git")
	request.Source.Visibility, request.PrivateSyncEnabled = VisibilityPrivate, true
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "transport-observed")
	// This fixture delegates all local inspection to real Git. A transport
	// attempt trips an actual command sentinel and stops before any network.
	script := "#!/bin/sh\nfor arg in \"$@\"; do\n case \"$arg\" in ls-remote|fetch|push) : > '" + marker + "'; exit 80;; esac\ndone\nexec '" + realGit + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	plan, err := PrepareGitDelivery(context.Background(), request)
	if err == nil && plan.Review.Allowed {
		t.Error("private source approved for an uncertified network destination")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("private destination refusal occurred only after a remote transport observation")
	}
	if _, err := os.Stat(filepath.Join(request.Selection.Repository, ".git", "commandem-collabsync")); !os.IsNotExist(err) {
		t.Fatal("denied private preview created durable Git state")
	}
}

func TestGitDeliveryReviewedCreateEditPullAndReplay(t *testing.T) {
	store, request := gitDeliveryFixture(t)
	plan, err := PrepareGitDelivery(context.Background(), request)
	if err != nil || !plan.Review.Allowed || plan.ExpectedRevision != "missing" {
		t.Fatalf("prepare err=%v plan=%+v", err, plan)
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatal("preview persisted operations")
	}
	first, err := ApplyGitDelivery(context.Background(), store, plan, plan.Digest)
	if err != nil || first.State != DeliveryDone || !first.Created || !validGitCommitID(first.RemoteRevision) {
		t.Fatalf("apply err=%v result=%+v", err, first)
	}
	replayed, err := ApplyGitDelivery(context.Background(), store, plan, plan.Digest)
	if err != nil || replayed.Created || replayed.OperationID != first.OperationID || replayed.RemoteRevision != first.RemoteRevision {
		t.Fatalf("replay err=%v result=%+v", err, replayed)
	}
	inbox, err := PullGitDelivery(context.Background(), store, request.BindingID, 1)
	if err != nil || len(inbox) != 1 || inbox[0].Change.Source.Body != request.Source.Body || inbox[0].Change.RemoteRevision != first.RemoteRevision {
		t.Fatalf("pull err=%v inbox=%+v", err, inbox)
	}
	request.Operation, request.Source.Body, request.Source.Revision = OperationEdit, "reviewed product edit", "comment-product-edit"
	editPlan, err := PrepareGitDelivery(context.Background(), request)
	if err != nil || editPlan.ExpectedRevision != first.RemoteRevision {
		t.Fatalf("edit prepare err=%v revision=%q", err, editPlan.ExpectedRevision)
	}
	edit, err := ApplyGitDelivery(context.Background(), store, editPlan, editPlan.Digest)
	if err != nil || edit.State != DeliveryDone {
		t.Fatalf("edit err=%v result=%+v", err, edit)
	}
	inbox, err = PullGitDelivery(context.Background(), store, request.BindingID, 1)
	if err != nil || len(inbox) != 1 || inbox[0].Change.Source.Body != request.Source.Body || inbox[0].Change.RemoteRevision != edit.RemoteRevision {
		t.Fatalf("edit pull err=%v inbox=%+v", err, inbox)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || len(state.CapabilityOutbox) != 2 || len(state.CapabilityReceipts) != 2 {
		t.Fatalf("durable evidence err=%v outbox=%d receipts=%d", err, len(state.CapabilityOutbox), len(state.CapabilityReceipts))
	}
	if _, err := CollaborationSurfaceFromState(state, store.clock.Now()); err != nil {
		t.Fatalf("generic shared surface rejected exact Git contract: %v", err)
	}
	var contract gitBindingContract
	if json.Unmarshal(state.CapabilityBindings[0].Contract, &contract) != nil || canonicalJSON(contract.Selection) != canonicalJSON(plan.Request.Selection) {
		t.Fatal("exact Git selection was not durable")
	}
	if strings.Contains(string(state.CapabilityBindings[0].Contract), "private.git") {
		t.Fatal("unrelated remote selection leaked")
	}
}

func TestGitDeliveryRefusesConfiguredURLRewrite(t *testing.T) {
	store, request := gitDeliveryFixture(t)
	intended := shippingGit(t, request.Selection.Repository, "remote", "get-url", "origin")
	other := filepath.Join(t.TempDir(), "unexpected.git")
	shippingGit(t, request.Selection.Repository, "init", "--quiet", "--bare", other)
	configuration := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(configuration, []byte("[url \""+other+"\"]\n\tinsteadOf = "+intended+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", configuration)
	plan, err := PrepareGitDelivery(context.Background(), request)
	if err == nil {
		_, applyErr := ApplyGitDelivery(context.Background(), store, plan, plan.Digest)
		if applyErr == nil {
			t.Error("delivery accepted a configured URL rewrite")
		}
	}
	// A direct real Git read with global configuration disabled is the oracle,
	// independent of the adapter's own routing and reports.
	cmd := exec.Command("git", "--git-dir="+other, "show-ref", "--verify", "refs/heads/collab")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("unreviewed rewritten remote received the selected branch: %s", out)
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatal("rewrite refusal created durable operations")
	}
}

func TestGitDeliveryRefusesPlanTamperAndStateInsideCheckout(t *testing.T) {
	store, request := gitDeliveryFixture(t)
	plan, err := PrepareGitDelivery(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	tampered := plan
	tampered.Request.Selection.Namespace = "different"
	if _, err := ApplyGitDelivery(context.Background(), store, tampered, plan.Digest); err == nil {
		t.Fatal("changed namespace reused approval")
	}
	if _, err := ApplyGitDelivery(context.Background(), store, plan, rawDigest(mustJSON("wrong approval"))); err == nil {
		t.Fatal("wrong digest accepted")
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatal("refused review created operations")
	}
	inside := NewOperationsStore(filepath.Join(plan.Request.Selection.Repository, "inside-state.json"), nil)
	if _, err := ApplyGitDelivery(context.Background(), inside, plan, plan.Digest); err == nil {
		t.Fatal("state inside ordinary checkout accepted")
	}
	if _, err := os.Stat(inside.Path()); !os.IsNotExist(err) {
		t.Fatal("refused containment wrote ordinary checkout")
	}
	if _, err := ApplyGitDelivery(context.Background(), store, plan, plan.Digest); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside.Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PullGitDelivery(context.Background(), inside, request.BindingID, 10); err == nil {
		t.Fatal("relocated saved state wrote inbox inside checkout")
	}
	after, err := os.ReadFile(inside.Path())
	if err != nil || string(after) != string(raw) {
		t.Fatal("refused pull changed relocated state")
	}
	if _, err := os.Stat(inside.Path() + ".lck"); !os.IsNotExist(err) {
		t.Fatal("refused pull created checkout lock")
	}
}

func TestGitDeliveryStrictSavedDirectionFlagsRefused(t *testing.T) {
	store, request := gitDeliveryFixture(t)
	plan, err := PrepareGitDelivery(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	invalid := plan.Binding
	invalid.PushEnabled = false // Contract still says both.
	if _, err := decodeGitBindingContract(invalid); err == nil {
		t.Fatal("strict factory accepted contradictory direction flags")
	}
	if err := store.SaveCapabilityBinding(invalid); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(store.Path())
	if _, err := PullGitDelivery(context.Background(), store, request.BindingID, 10); err == nil {
		t.Fatal("saved contradictory direction reached Git")
	}
	after, _ := os.ReadFile(store.Path())
	if string(before) != string(after) {
		t.Fatal("factory refusal changed saved state")
	}
	if _, err := os.Stat(filepath.Join(plan.Request.Selection.Repository, ".git", "commandem-collabsync")); !os.IsNotExist(err) {
		t.Fatal("factory refusal created an owned clone")
	}
}

func TestGitDeliveryLinkedMetadataStateRefused(t *testing.T) {
	_, request := gitDeliveryFixture(t)
	if err := os.WriteFile(filepath.Join(request.Selection.Repository, "tracked.txt"), []byte("user content"), 0o600); err != nil {
		t.Fatal(err)
	}
	shippingGit(t, request.Selection.Repository, "add", "--", "tracked.txt")
	shippingGit(t, request.Selection.Repository, "commit", "--quiet", "-m", "worktree fixture")
	linked := filepath.Join(t.TempDir(), "linked")
	shippingGit(t, request.Selection.Repository, "worktree", "add", "--quiet", "-b", "linked-fixture", linked)
	request.Selection.Repository = linked
	plan, err := PrepareGitDelivery(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewGitAdapterWithRemote(plan.Request.Selection.Repository, plan.Request.Selection.Branch, plan.Request.Selection.Namespace, plan.Request.Selection.Remote)
	if err != nil {
		t.Fatal(err)
	}
	inside := NewOperationsStore(filepath.Join(filepath.Dir(adapter.worktree), "operations.json"), nil)
	if _, err := ApplyGitDelivery(context.Background(), inside, plan, plan.Digest); err == nil {
		t.Fatal("state inside linked checkout's external owned metadata accepted")
	}
	if _, err := os.Stat(inside.Path()); !os.IsNotExist(err) {
		t.Fatal("refused linked metadata containment persisted state")
	}
}
