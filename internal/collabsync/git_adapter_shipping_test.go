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

func shippingGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func shippingGitBinding(adapter *GitAdapter) CapabilityBinding {
	binding := Binding{ID: "git-shipping", Connection: ConnectionRef{Provider: GenericGitProvider, Account: "origin", Profile: "default"}, LocalProjectID: "project-commandem", RemoteContainer: adapter.Repository(), Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: GitAdapterMapping()}
	return gitCapabilityBinding(binding, adapter.selection())
}

func shippingReviewedGitRequest(t *testing.T, adapter *GitAdapter, source Source, operation Operation) CapabilityPushRequest {
	t.Helper()
	binding := shippingGitBinding(adapter)
	var contract Binding
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewProjection(source, contract, GitAdapterCapabilities(), operation)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, GenericGitEvidenceRevision, input)
	if err != nil || !review.Allowed {
		t.Fatalf("review err=%v allowed=%v", err, review.Allowed)
	}
	expected, err := adapter.expectedRevision(context.Background(), binding, source.Kind, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	payload := gitDeliveryPayload{Preview: preview, ExpectedRevision: expected, SelectionDigest: rawDigest(mustJSON(adapter.selection()))}
	return CapabilityPushRequest{Binding: binding, Payload: mustJSON(payload), PreviewDigest: preview.Digest, ReviewDigest: review.Digest, IdempotencyKey: review.Digest}
}

func shippingGitSeed(t *testing.T) (*GitAdapter, Source, CapabilityPushResult) {
	t.Helper()
	clone := gitAdapterConformanceRepo(t)
	adapter, err := NewGitAdapter(clone, "collab", "notes")
	if err != nil {
		t.Fatal(err)
	}
	source := testCommentSource()
	result, err := adapter.PushCapability(context.Background(), shippingReviewedGitRequest(t, adapter, source, OperationCreate))
	if err != nil {
		t.Fatal(err)
	}
	return adapter, source, result
}

func shippingGitRemoteDocument(t *testing.T, adapter *GitAdapter, remoteID string) string {
	t.Helper()
	return shippingGit(t, adapter.Repository(), "--git-dir="+shippingGit(t, adapter.Repository(), "remote", "get-url", "origin"), "show", "collab:"+adapter.repoRelative("comments/"+remoteID+".md"))
}

func TestGitAdapterShippingOrdinaryRemoteEditIsDelivered(t *testing.T) {
	adapter, source, result := shippingGitSeed(t)
	request := CapabilityPullRequest{Binding: shippingGitBinding(adapter), Limit: 10}
	first, err := adapter.PullCapability(context.Background(), request)
	if err != nil || len(first.Events) != 1 {
		t.Fatalf("initial pull err=%v events=%d", err, len(first.Events))
	}
	writer := filepath.Join(t.TempDir(), "writer")
	shippingGit(t, adapter.Repository(), "clone", "--quiet", "--branch", "collab", shippingGit(t, adapter.Repository(), "remote", "get-url", "origin"), writer)
	shippingGit(t, writer, "config", "user.name", "Commandem Test")
	shippingGit(t, writer, "config", "user.email", "commandem-test@users.noreply.github.com")
	shippingGit(t, writer, "config", "commit.gpgsign", "false")
	path := filepath.Join(writer, "notes", "comments", result.RemoteID+".md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	metadata, _, _, err := parseLocalMarkdown(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = renderLocalMarkdown(metadata, "ordinary Git writer changed this")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	shippingGit(t, writer, "add", "--", "notes/comments/"+result.RemoteID+".md")
	shippingGit(t, writer, "commit", "--quiet", "-m", "ordinary managed Markdown edit")
	commit := shippingGit(t, writer, "rev-parse", "HEAD")
	shippingGit(t, writer, "push", "--quiet", "origin", "HEAD:refs/heads/collab")
	request.Cursor = first.NextCursor
	second, err := adapter.PullCapability(context.Background(), request)
	if err != nil || len(second.Events) != 1 {
		t.Fatalf("ordinary Git edit missed: err=%v events=%d cursor=%q", err, len(second.Events), second.NextCursor)
	}
	var change RemoteChange
	if err := json.Unmarshal(second.Events[0].Payload, &change); err != nil || change.Source.Body != "ordinary Git writer changed this" || second.Events[0].RemoteRevision != commit {
		t.Fatalf("ordinary edit/provenance mismatch: err=%v change=%+v revision=%q want=%q source=%s", err, change, second.Events[0].RemoteRevision, commit, source.ID)
	}
}

func TestGitAdapterShippingPreservesOrdinaryCheckoutBytes(t *testing.T) {
	adapter, _, _ := shippingGitSeed(t)
	for name, body := range map[string]string{"tracked.txt": "original tracked bytes", ".gitignore": "ignored.txt\n"} {
		if err := os.WriteFile(filepath.Join(adapter.Repository(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	shippingGit(t, adapter.Repository(), "add", "--", "tracked.txt", ".gitignore")
	shippingGit(t, adapter.Repository(), "commit", "--quiet", "-m", "user-owned local commit")
	head := shippingGit(t, adapter.Repository(), "rev-parse", "HEAD")
	indexBefore, err := os.ReadFile(filepath.Join(adapter.Repository(), ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"tracked.txt": "user uncommitted tracked edit", "untracked.txt": "user scratch", "ignored.txt": "user local state", ".gitignore": "ignored.txt\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(adapter.Repository(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: shippingGitBinding(adapter), Limit: 10}); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		raw, err := os.ReadFile(filepath.Join(adapter.Repository(), name))
		if err != nil || string(raw) != body {
			t.Errorf("ordinary checkout changed %s: err=%v got=%q want=%q", name, err, raw, body)
		}
	}
	indexAfter, err := os.ReadFile(filepath.Join(adapter.Repository(), ".git", "index"))
	if err != nil || string(indexAfter) != string(indexBefore) || shippingGit(t, adapter.Repository(), "rev-parse", "HEAD") != head {
		t.Fatal("ordinary checkout HEAD or index changed")
	}
}

func TestGitAdapterShippingStaleReviewedWritePreservesRemoteWinner(t *testing.T) {
	adapter, source, result := shippingGitSeed(t)
	stale := source
	stale.Body = "stale reviewed writer"
	stale.Revision = "comment-stale-revision"
	staleRequest := shippingReviewedGitRequest(t, adapter, stale, OperationEdit)
	winner := source
	winner.Body = "remote winner"
	winner.Revision = "comment-winner-revision"
	if _, err := adapter.PushCapability(context.Background(), shippingReviewedGitRequest(t, adapter, winner, OperationEdit)); err != nil {
		t.Fatal(err)
	}
	_, err := adapter.PushCapability(context.Background(), staleRequest)
	if err == nil {
		t.Error("stale reviewed write was accepted")
	}
	if raw := shippingGitRemoteDocument(t, adapter, result.RemoteID); !strings.Contains(raw, "remote winner") || strings.Contains(raw, "stale reviewed writer") {
		t.Fatalf("remote winner overwritten: %s", raw)
	}
}

func TestGitAdapterShippingRemoteNamespaceSymlinkPreservesExternalDirectory(t *testing.T) {
	clone := gitAdapterConformanceRepo(t)
	escape := t.TempDir()
	canary := filepath.Join(escape, "canary.txt")
	if err := os.WriteFile(canary, []byte("external bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	shippingGit(t, clone, "checkout", "--quiet", "-b", "collab")
	if err := os.Symlink(escape, filepath.Join(clone, "notes")); err != nil {
		t.Fatal(err)
	}
	shippingGit(t, clone, "add", "--", "notes")
	shippingGit(t, clone, "commit", "--quiet", "-m", "remote namespace symlink control")
	shippingGit(t, clone, "push", "--quiet", "origin", "HEAD:refs/heads/collab")
	adapter, err := NewGitAdapter(clone, "collab", "notes")
	if err != nil {
		t.Fatal(err)
	}
	binding := shippingGitBinding(adapter)
	source := testCommentSource()
	var ordinary Binding
	if json.Unmarshal(binding.Contract, &ordinary) != nil {
		t.Fatal("binding")
	}
	preview, err := PreviewProjection(source, ordinary, GitAdapterCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, GenericGitEvidenceRevision, input)
	if err != nil || !review.Allowed {
		t.Fatal("symlink control review failed")
	}
	request := CapabilityPushRequest{Binding: binding, Payload: mustJSON(gitDeliveryPayload{Preview: preview, ExpectedRevision: "missing", SelectionDigest: rawDigest(mustJSON(adapter.selection()))}), PreviewDigest: preview.Digest, ReviewDigest: review.Digest, IdempotencyKey: "symlink-control"}
	if _, err := adapter.PushCapability(context.Background(), request); err == nil {
		t.Error("remote namespace symlink accepted")
	} else {
		t.Logf("actual refusal: %v", err)
	}
	entries, err := os.ReadDir(escape)
	if err != nil || len(entries) != 1 {
		t.Fatalf("owned clone escaped through remote namespace symlink: err=%v entries=%d", err, len(entries))
	}
	if raw, err := os.ReadFile(canary); err != nil || string(raw) != "external bytes" {
		t.Fatal("external canary changed")
	}
}

func TestGitAdapterShippingGitAttributesPreserveMixedBody(t *testing.T) {
	clone := gitAdapterConformanceRepo(t)
	shippingGit(t, clone, "checkout", "--quiet", "-b", "collab")
	if err := os.WriteFile(filepath.Join(clone, ".gitattributes"), []byte("* text eol=lf\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	shippingGit(t, clone, "add", "--", ".gitattributes")
	shippingGit(t, clone, "commit", "--quiet", "-m", "text normalization treatment")
	shippingGit(t, clone, "push", "--quiet", "origin", "HEAD:refs/heads/collab")
	adapter, err := NewGitAdapter(clone, "collab", "notes")
	if err != nil {
		t.Fatal(err)
	}
	source := testCommentSource()
	source.Body = "first\r\nsecond\nthird\r\n"
	if _, err := adapter.PushCapability(context.Background(), shippingReviewedGitRequest(t, adapter, source, OperationCreate)); err != nil {
		t.Fatal(err)
	}
	page, err := adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: shippingGitBinding(adapter), Limit: 10})
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("pull err=%v events=%d", err, len(page.Events))
	}
	var change RemoteChange
	if json.Unmarshal(page.Events[0].Payload, &change) != nil || change.Source.Body != source.Body {
		t.Fatalf("Git attributes altered body: got=%q want=%q", change.Source.Body, source.Body)
	}
}
