package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/pflag"
)

const gitDeliveryCLICanary = "PRIVATE_GIT_DELIVERY_CANARY_610"

type gitDeliveryCLIFixture struct {
	root, checkout, bare, support, requestPath, realGit string
	request                                             collabsync.GitDeliveryRequest
}

// These controls exercise the real Cobra command tree against only a local
// bare repository. Private preview material is allowed in explicit JSON review;
// delivery/pull output must remain content-free. A callable Git tripwire makes
// early-refusal checks discriminate, rather than merely assuming no Git ran.
// Checkout witnesses exclude only the explicitly owned metadata workspace;
// HEAD, index, config and every ordinary file retain their original bytes.
func newGitDeliveryCLIFixture(t *testing.T) gitDeliveryCLIFixture {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("local Git is required for the delivery acceptance fixture")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := gitDeliveryCLIFixture{root: root, checkout: filepath.Join(root, "ordinary-checkout"), bare: filepath.Join(root, "local-remote.git"), support: filepath.Join(root, "support"), requestPath: filepath.Join(root, "request.json"), realGit: realGit}
	for _, path := range []string{f.checkout, f.bare} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	f.git(t, f.bare, "init", "--bare", "--quiet")
	f.git(t, f.checkout, "init", "--quiet", "-b", "main")
	gitWorkspaceCLIWrite610(t, filepath.Join(f.checkout, "ordinary.md"), []byte("Unrelated ordinary checkout stays exact.\n"))
	f.git(t, f.checkout, "add", "ordinary.md")
	f.git(t, f.checkout, "commit", "--quiet", "-m", "Initialize local delivery fixture")
	f.git(t, f.checkout, "remote", "add", "origin", f.bare)
	f.git(t, f.checkout, "push", "--quiet", "-u", "origin", "main")
	f.request = collabsync.GitDeliveryRequest{
		SchemaVersion: collabsync.GitDeliverySchemaVersion, BindingID: "git-cli-delivery", Account: "origin", Profile: "fixture-profile",
		Selection: collabsync.GitSelection{Repository: f.checkout, Remote: "origin", Branch: "main", Namespace: "Commandem"},
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "fixture-git-comment", Revision: "fixture-r1", Body: gitDeliveryCLICanary + " **Markdown** λ.\r\n[[reference]].\n\n",
			Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "fixture-project", ObjectID: "fixture-project"}, Visibility: collabsync.VisibilityProject,
			Attachments: []collabsync.AttachmentRef{{ID: "fixture-reference", Name: "fixture.txt", Digest: "sha256:fixture-reference"}}, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	writeCollaborationBindingSetupJSON(t, f.requestPath, f.request)
	return f
}

func (f gitDeliveryCLIFixture) git(t *testing.T, directory string, args ...string) string {
	t.Helper()
	return strings.TrimSpace(string(f.gitBytes(t, directory, args...)))
}

func (f gitDeliveryCLIFixture) gitBytes(t *testing.T, directory string, args ...string) []byte {
	t.Helper()
	command := exec.Command(f.realGit, append([]string{"--no-optional-locks", "-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgSign=false", "-c", "protocol.file.allow=always", "-C", directory}, args...)...)
	command.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com", "GIT_TERMINAL_PROMPT=0"}
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("local fixture Git %v failed: %v\n%s", args, err, out)
	}
	return out
}

func gitDeliveryCLIEnvelope(t *testing.T, out, action, field string) json.RawMessage {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != fmt.Sprintf("%q", action) || string(envelope["collaboration_sync"]) != "null" || len(envelope[field]) == 0 {
		t.Fatalf("Git operation did not return its exact standalone envelope: %v\n%s", err, out)
	}
	return envelope[field]
}

func gitDeliveryCLIPreview(t *testing.T, input string, extra ...string) collabsync.GitDeliveryPlan {
	t.Helper()
	args := append([]string{"sync", "collaboration", "--preview-git-delivery", input, "--json"}, extra...)
	code, out := execVerb(t, args...)
	if code != 0 {
		t.Fatalf("Git preview exit=%d output=%s", code, out)
	}
	var plan collabsync.GitDeliveryPlan
	if err := json.Unmarshal(gitDeliveryCLIEnvelope(t, out, "preview", "git_delivery_plan"), &plan); err != nil || plan.Digest == "" || plan.SchemaVersion != collabsync.GitDeliverySchemaVersion || !plan.Review.Allowed {
		t.Fatal("Git preview omitted its exact private approval material", err)
	}
	return plan
}

func gitDeliveryCLIResult(t *testing.T, out string) collabsync.GitDeliveryResult {
	t.Helper()
	var result collabsync.GitDeliveryResult
	if err := json.Unmarshal(gitDeliveryCLIEnvelope(t, out, "apply", "git_delivery"), &result); err != nil || result.OperationID == "" || result.BindingID == "" || result.State != collabsync.DeliveryDone || result.RemoteRevision == "" {
		t.Fatal("Git apply omitted its durable content-free result", err)
	}
	if strings.Contains(out, gitDeliveryCLICanary) || strings.Contains(out, "fixture.txt") {
		t.Fatal("Git delivery result exposed private source or attachment details")
	}
	return result
}

func gitDeliveryCLITripwire(t *testing.T) string {
	t.Helper()
	diagnostics := t.TempDir()
	marker := filepath.Join(diagnostics, "git-called")
	script := "#!/bin/sh\nprintf 'called\\n' >> " + gitWorkspaceCLIQuote610(marker) + "\nexit 93\n"
	if err := os.WriteFile(filepath.Join(diagnostics, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", diagnostics+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := exec.Command("git", "--version").Run(); err == nil {
		t.Fatal("Git tripwire positive control failed to refuse")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("Git tripwire was never delivered to a real subprocess", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	return marker
}

func gitDeliveryCLIAssertNoGit(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("early refusal invoked Git", err)
	}
}

func gitDeliveryCLIOrdinaryTree(t *testing.T, checkout string) map[string]collaborationBindingSetupWitness {
	t.Helper()
	tree := collaborationBindingSetupTree(t, checkout)
	for path, value := range tree {
		if path == ".git/commandem-collabsync" || strings.HasPrefix(path, ".git/commandem-collabsync/") {
			delete(tree, path)
			continue
		}
		// Creation of the explicitly owned child changes directory mtimes, not
		// ordinary contents. Retain every existing file's mode/time/bytes.
		if value.Mode.IsDir() {
			value.Time = (collaborationBindingSetupWitness{}).Time
			tree[path] = value
		}
	}
	return tree
}

func TestCollaborationGitDeliveryPreviewFileStdinAndNoPersistentWrites(t *testing.T) {
	f := newGitDeliveryCLIFixture(t)
	before := collaborationBindingSetupTree(t, f.root)
	plan := gitDeliveryCLIPreview(t, f.requestPath, "--dry-run")
	if plan.ExpectedRevision != "missing" || plan.Binding.Provider != collabsync.GenericGitProvider || plan.Request.Selection.RemoteURL != f.bare || plan.Request.Source.Body != f.request.Source.Body || len(plan.Disclosures) == 0 {
		t.Fatal("preview lost exact Git selection, content or scope")
	}
	raw, err := os.ReadFile(f.requestPath)
	if err != nil {
		t.Fatal(err)
	}
	withGateStdin(t, string(raw), func() {
		stdinPlan := gitDeliveryCLIPreview(t, "-", "--dry-run=false")
		if !reflect.DeepEqual(plan, stdinPlan) {
			t.Fatal("file/stdin preview changed the exact approval plan")
		}
	})
	code, plain := execVerb(t, "sync", "collaboration", "--preview-git-delivery", f.requestPath, "--json=false")
	if code != 0 || !strings.Contains(plain, plan.Digest) || strings.Contains(plain, gitDeliveryCLICanary) {
		t.Fatal("plain review omitted approval or exposed source content")
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationGitDeliveryStrictInputsRefuseBeforeStateAndGit(t *testing.T) {
	f := newGitDeliveryCLIFixture(t)
	raw, err := os.ReadFile(f.requestPath)
	if err != nil {
		t.Fatal(err)
	}
	marker := gitDeliveryCLITripwire(t)
	controls := []struct {
		name string
		raw  []byte
	}{
		{"duplicate", append([]byte(`{"account":"`+gitDeliveryCLICanary+`",`), raw[1:]...)},
		{"escaped duplicate", append([]byte(`{"\u0061ccount":"`+gitDeliveryCLICanary+`",`), raw[1:]...)},
		{"unknown", append([]byte(`{"unknown":"`+gitDeliveryCLICanary+`",`), raw[1:]...)},
		{"case alias", bytes.Replace(raw, []byte(`"binding_id"`), []byte(`"Binding_ID"`), 1)},
		{"nested case alias", bytes.Replace(raw, []byte(`"repository"`), []byte(`"Repository"`), 1)},
		{"source case alias", bytes.Replace(raw, []byte(`"body"`), []byte(`"Body"`), 1)},
		{"trailing", append(append([]byte{}, raw...), []byte(` {"private":"`+gitDeliveryCLICanary+`"}`)...)},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			gitWorkspaceCLIWrite610(t, f.requestPath, control.raw)
			before := collaborationBindingSetupTree(t, f.root)
			for _, stdin := range []bool{false, true} {
				invoke := func() {
					input := f.requestPath
					if stdin {
						input = "-"
					}
					code, out := execVerb(t, "sync", "collaboration", "--preview-git-delivery", input, "--json")
					if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, gitDeliveryCLICanary) || strings.Contains(out, f.checkout) || strings.Contains(out, `"git_delivery_plan"`) {
						t.Fatalf("strict private input did not fail with fixed diagnostics: exit=%d output=%s", code, out)
					}
				}
				if stdin {
					withGateStdin(t, string(control.raw), invoke)
				} else {
					invoke()
				}
				gitDeliveryCLIAssertNoGit(t, marker)
				assertCollaborationBindingSetupTree(t, f.root, before)
			}
		})
	}
}

func TestCollaborationGitDeliveryStrictApplyPlansRefuseBeforeStateAndGit(t *testing.T) {
	f := newGitDeliveryCLIFixture(t)
	plan := gitDeliveryCLIPreview(t, f.requestPath)
	planPath := filepath.Join(f.root, "plan.json")
	raw := writeCollaborationBindingSetupJSON(t, planPath, plan)
	marker := gitDeliveryCLITripwire(t)
	controls := []struct {
		name string
		raw  []byte
	}{
		{"duplicate", append([]byte(`{"digest":"`+gitDeliveryCLICanary+`",`), raw[1:]...)},
		{"escaped duplicate", append([]byte(`{"\u0064igest":"`+gitDeliveryCLICanary+`",`), raw[1:]...)},
		{"nested duplicate", bytes.Replace(raw, []byte(`"account":`), []byte(`"account":"`+gitDeliveryCLICanary+`","account":`), 1)},
		{"unknown", append([]byte(`{"unknown":"`+gitDeliveryCLICanary+`",`), raw[1:]...)},
		{"case alias", bytes.Replace(raw, []byte(`"digest"`), []byte(`"Digest"`), 1)},
		{"nested case alias", bytes.Replace(raw, []byte(`"request"`), []byte(`"Request"`), 1)},
		{"source case alias", bytes.Replace(raw, []byte(`"body"`), []byte(`"Body"`), 1)},
		{"trailing", append(append([]byte{}, raw...), []byte(` {"private":"`+gitDeliveryCLICanary+`"}`)...)},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			if bytes.Equal(control.raw, raw) {
				t.Fatal("strict plan control did not reach its intended malformed input")
			}
			gitWorkspaceCLIWrite610(t, planPath, control.raw)
			before := collaborationBindingSetupTree(t, f.root)
			for _, stdin := range []bool{false, true} {
				invoke := func() {
					input := planPath
					if stdin {
						input = "-"
					}
					code, out := execVerb(t, "sync", "collaboration", "--apply-git-delivery", input, "--approve-digest", plan.Digest, "--json")
					if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, gitDeliveryCLICanary) || strings.Contains(out, f.checkout) || strings.Contains(out, `"git_delivery"`) {
						t.Fatalf("strict private plan did not fail with fixed diagnostics: exit=%d output=%s", code, out)
					}
				}
				if stdin {
					withGateStdin(t, string(control.raw), invoke)
				} else {
					invoke()
				}
				gitDeliveryCLIAssertNoGit(t, marker)
				assertCollaborationBindingSetupTree(t, f.root, before)
			}
		})
	}
}

func TestCollaborationGitDeliveryChangedFlagsRefuseBeforePrivateInput(t *testing.T) {
	f := newGitDeliveryCLIFixture(t)
	marker := gitDeliveryCLITripwire(t)
	cmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{"preview-git-delivery", "apply-git-delivery", "pull-git-binding"} {
		cmd.Flags().VisitAll(func(flag *pflag.Flag) {
			if flag.Name == selected || flag.Name == "json" || (flag.Name == "dry-run" && selected == "preview-git-delivery") || (flag.Name == "approve-digest" && selected == "apply-git-delivery") {
				return
			}
			t.Run(selected+"/"+flag.Name, func(t *testing.T) {
				value := ""
				if flag.Value.Type() == "bool" {
					value = "false"
				} else if flag.Value.Type() != "string" {
					t.Fatalf("uncovered sync flag type %s", flag.Value.Type())
				}
				before := collaborationBindingSetupTree(t, f.root)
				args := []string{"sync", "collaboration", "--" + selected, filepath.Join(f.root, "ABSENT_PRIVATE_INPUT"), "--" + flag.Name + "=" + value, "--json"}
				if selected == "apply-git-delivery" {
					args = append(args, "--approve-digest=fixture")
				}
				code, out := execVerb(t, args...)
				if code != 2 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, "ABSENT_PRIVATE_INPUT") || strings.Contains(out, "cannot open") {
					t.Fatalf("explicit incompatible empty/false flag reached private input: exit=%d output=%s", code, out)
				}
				gitDeliveryCLIAssertNoGit(t, marker)
				assertCollaborationBindingSetupTree(t, f.root, before)
			})
		})
	}
	for _, arguments := range [][]string{
		{"sync", "planning", "--preview-git-delivery", f.requestPath},
		{"sync", "collaboration", "extra", "--preview-git-delivery", f.requestPath},
		{"sync", "collaboration", "--preview-git-delivery="},
		{"sync", "collaboration", "--apply-git-delivery", f.requestPath},
		{"sync", "collaboration", "--apply-git-delivery", f.requestPath, "--approve-digest=", "--json"},
		{"sync", "collaboration", "--apply-git-delivery", f.requestPath, "--approve-digest=fixture", "--dry-run=false"},
		{"sync", "collaboration", "--pull-git-binding", "fixture", "--dry-run=false"},
		{"sync", "collaboration", "--pull-git-binding="},
	} {
		before := collaborationBindingSetupTree(t, f.root)
		code, out := execVerb(t, arguments...)
		if code != 2 || !strings.HasPrefix(out, "commandem:") {
			t.Fatalf("invalid operation arguments reached delivery: exit=%d output=%s", code, out)
		}
		gitDeliveryCLIAssertNoGit(t, marker)
		assertCollaborationBindingSetupTree(t, f.root, before)
	}
}

func TestCollaborationGitDeliveryWrongDigestPreservesCheckoutRemoteAndState(t *testing.T) {
	f := newGitDeliveryCLIFixture(t)
	plan := gitDeliveryCLIPreview(t, f.requestPath)
	planPath := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, planPath, plan)
	before := collaborationBindingSetupTree(t, f.root)
	marker := gitDeliveryCLITripwire(t)
	code, out := execVerb(t, "sync", "collaboration", "--apply-git-delivery", planPath, "--approve-digest", "sha256:"+strings.Repeat("0", 64), "--json")
	if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, gitDeliveryCLICanary) || strings.Contains(out, f.checkout) || strings.Contains(out, `"git_delivery"`) {
		t.Fatalf("wrong approval returned content or success: exit=%d output=%s", code, out)
	}
	gitDeliveryCLIAssertNoGit(t, marker)
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationGitDeliveryApplyReplayAndSavedPullPreserveOrdinaryCheckout(t *testing.T) {
	for _, input := range []string{"file", "stdin"} {
		t.Run(input, func(t *testing.T) {
			f := newGitDeliveryCLIFixture(t)
			ordinary := gitDeliveryCLIOrdinaryTree(t, f.checkout)
			initialHEAD := f.git(t, f.checkout, "rev-parse", "HEAD")
			plan := gitDeliveryCLIPreview(t, f.requestPath)
			planPath := filepath.Join(f.root, "plan.json")
			raw := writeCollaborationBindingSetupJSON(t, planPath, plan)
			var code int
			var out string
			invoke := func(path string) {
				code, out = execVerb(t, "sync", "collaboration", "--apply-git-delivery", path, "--approve-digest", plan.Digest, "--json")
			}
			if input == "stdin" {
				withGateStdin(t, string(raw), func() { invoke("-") })
			} else {
				invoke(planPath)
			}
			if code != 0 {
				t.Fatalf("Git apply exit=%d output=%s", code, out)
			}
			first := gitDeliveryCLIResult(t, out)
			if !first.Created || first.BindingID != f.request.BindingID || first.ReviewDigest != plan.Digest {
				t.Fatal("apply lost exact reviewed identity")
			}
			remoteTip := f.git(t, f.bare, "rev-parse", "refs/heads/main")
			if remoteTip == initialHEAD || first.RemoteRevision == initialHEAD {
				t.Fatal("real bare remote did not receive a new confirmed commit")
			}
			// RemoteRevision names the content commit. Later provenance bookkeeping
			// may advance the branch, but the reported commit must be delivered.
			f.git(t, f.bare, "merge-base", "--is-ancestor", first.RemoteRevision, remoteTip)
			managed := strings.Split(f.git(t, f.bare, "ls-tree", "-r", "--name-only", "main", "--", "Commandem/comments"), "\n")
			if len(managed) != 1 || !strings.HasSuffix(managed[0], ".md") {
				t.Fatal("expected one managed Comment in the selected namespace")
			}
			for _, revision := range []string{first.RemoteRevision, remoteTip} {
				raw := f.gitBytes(t, f.bare, "show", revision+":"+managed[0])
				frontmatter, body, framed := bytes.Cut(raw, []byte("\n---\n"))
				if !framed || !bytes.HasPrefix(frontmatter, []byte("---\n")) || !bytes.Equal(body, []byte(f.request.Source.Body)) {
					t.Fatal("bare remote lost exact portable Markdown body")
				}
			}
			if !reflect.DeepEqual(ordinary, gitDeliveryCLIOrdinaryTree(t, f.checkout)) || f.git(t, f.checkout, "rev-parse", "HEAD") != initialHEAD {
				t.Fatal("delivery changed the ordinary checkout")
			}
			stateBefore, err := os.ReadFile(collabsync.DefaultOperationsStore().Path())
			if err != nil {
				t.Fatal(err)
			}
			invoke(planPath)
			if code != 0 {
				t.Fatalf("exact replay exit=%d output=%s", code, out)
			}
			replay := gitDeliveryCLIResult(t, out)
			stateAfter, err := os.ReadFile(collabsync.DefaultOperationsStore().Path())
			if err != nil || replay.Created || replay.OperationID != first.OperationID || replay.RemoteRevision != first.RemoteRevision || !bytes.Equal(stateBefore, stateAfter) || f.git(t, f.bare, "rev-parse", "refs/heads/main") != remoteTip {
				t.Fatal("replay duplicated or changed durable/remote delivery", err)
			}
			for _, wantCount := range []int{1, 0} {
				code, out = execVerb(t, "sync", "collaboration", "--pull-git-binding", f.request.BindingID, "--json")
				if code != 0 {
					t.Fatalf("saved pull exit=%d output=%s", code, out)
				}
				var observed map[string]json.RawMessage
				if err := json.Unmarshal(gitDeliveryCLIEnvelope(t, out, "apply", "git_pull"), &observed); err != nil || len(observed) != 2 || string(observed["binding_id"]) != fmt.Sprintf("%q", f.request.BindingID) || string(observed["event_count"]) != fmt.Sprint(wantCount) || strings.Contains(out, gitDeliveryCLICanary) {
					t.Fatal("saved pull leaked content or lost cursor/count semantics", err)
				}
			}
			state, _, err := collabsync.InspectOperationsState(collabsync.DefaultOperationsStore())
			if err != nil || len(state.CapabilityBindings) != 1 || len(state.CapabilityOutbox) != 1 || len(state.CapabilityInbox) != 1 || len(state.CapabilityReceipts) != 1 {
				t.Fatal("CLI round trip duplicated durable delivery or pull evidence", err)
			}
			if state.CapabilityInbox[0].State != collabsync.InboxPending || state.CapabilityReceipts[0].OperationID != first.OperationID {
				t.Fatal("remote observation claimed a native import or lost the outbound receipt")
			}
			if !reflect.DeepEqual(ordinary, gitDeliveryCLIOrdinaryTree(t, f.checkout)) || f.git(t, f.checkout, "rev-parse", "HEAD") != initialHEAD {
				t.Fatal("saved pull modified the ordinary checkout")
			}
		})
	}
}
