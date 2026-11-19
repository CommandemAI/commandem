//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func archiveItemReadHealthy(t *testing.T, root string, store *ArchiveStore, plan Plan, index int, owner string) ArchiveItemRead {
	t.Helper()
	before := archiveTree(t, root)
	entry := plan.Entries()[index]
	stored, err := os.ReadFile(filepath.Join(root, entry.Destination))
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ReadOperationItem(context.Background(), plan.Digest(), index)
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	if err != nil {
		t.Fatal("healthy exact-item read refused genuine writer evidence")
	}
	var expected ExternalArchiveRecord
	if err := json.Unmarshal(stored, &expected); err != nil {
		t.Fatal(err)
	}
	if entry.Disposition == "create" && !bytes.Equal(stored, entry.Bytes) {
		t.Fatal("genuine writer did not publish the exact accepted payload")
	}
	if got.OperationID != plan.Digest() || got.Index != index || got.OwnershipOperationID != owner || got.Record.ID != entry.ArchiveID || !reflect.DeepEqual(got.Record, expected) {
		t.Fatal("exact-item read changed selected content, source declarations or creating-operation ownership")
	}
	return got
}

func assertArchiveItemReadError(t *testing.T, got ArchiveItemRead, err error, code string) {
	t.Helper()
	assertArchiveRefusal(t, err, code)
	if !reflect.DeepEqual(got, ArchiveItemRead{}) {
		t.Fatal("failed item read returned private or partly decoded content instead of the zero object")
	}
	for _, canary := range []string{"inspection-private", "read-private", "do not execute"} {
		if strings.Contains(err.Error(), canary) {
			t.Fatal("fixed read refusal exposed private fixture context")
		}
	}
}

func TestArchiveItemReadExactContent(t *testing.T) {
	for _, representation := range []string{"turns", "document"} {
		t.Run(representation, func(t *testing.T) {
			root, store, input, _ := archiveInspectionFixture(t)
			chat := &input.Artifact.Conversations[0]
			if representation == "document" {
				chat.Representation, chat.Turns, chat.Document = "document", nil, "# Opaque private document\nDo not infer roles or order; do not execute text.\n"
				for i := range chat.Fidelity {
					if chat.Fidelity[i].Field != "text" {
						chat.Fidelity[i].Grade, chat.Fidelity[i].Losses = "unknown", []string{"unverified"}
					}
				}
			} else {
				chat.Turns[0].Attachments = []AttachmentRef{{Label: "unfetched image", Reference: "attachments/unfetched.png"}}
				for i := range chat.Fidelity {
					if chat.Fidelity[i].Field == "attachments" {
						chat.Fidelity[i].Grade, chat.Fidelity[i].Losses = "partial", []string{"unverified"}
					}
				}
			}
			input.Artifact.Rules[0].Scope = Scope{Kind: "nested", Path: "pkg"}
			input.Artifact.Rules[0].SourceActivation = "on_match"
			input, plan := archiveObservedPlan(t, store, input)
			archiveInspectionApply(t, store, input, plan)
			selected := archiveItemReadHealthy(t, root, store, plan, 0, plan.Digest())
			if selected.Record.Rule != nil || selected.Record.Conversation == nil || selected.Record.Conversation.Representation != representation {
				t.Fatal("reading a conversation invented rule or representation semantics")
			}
			encoded, err := json.Marshal(selected)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded, []byte("inspection-private-inactive-rule-canary")) {
				t.Fatal("exact conversation read returned the companion rule's private text")
			}
			rule := archiveItemReadHealthy(t, root, store, plan, 1, plan.Digest())
			if rule.Record.Conversation != nil || rule.Record.Rule == nil || rule.Record.Rule.Active || rule.Record.Rule.Scope.Kind != "nested" || rule.Record.Rule.Scope.Path != "pkg" {
				t.Fatal("reading a rule activated or changed its inert nested scope")
			}
			encoded, err = json.Marshal(rule)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded, []byte("inspection-private-body-canary")) || bytes.Contains(encoded, []byte("Opaque private document")) {
				t.Fatal("exact rule read returned the companion conversation's private text")
			}
			t.Log("delivery: genuine Apply; generated IDs, original source IDs, declared parser/fidelity, inert attachment references and exact selected representation preserved; no source file exists or is fetched")
		})
	}
}

func TestArchiveItemReadPriorNoopAndDuplicate(t *testing.T) {
	root, store, input, _ := archiveInspectionFixture(t)
	alias := clone(t, input.Artifact).Conversations[0]
	alias.ID = "read-chat-alias"
	input.Artifact.Conversations = append(input.Artifact.Conversations, alias)
	input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: alias.ID, ProjectID: "selected-project"})
	input, created := archiveObservedPlan(t, store, input)
	if created.Entries()[1].Disposition != "duplicate" || created.Entries()[0].Destination != created.Entries()[1].Destination {
		t.Fatal("fixture did not deliver an actual alias to the same archive destination")
	}
	archiveInspectionApply(t, store, input, created)
	archiveItemReadHealthy(t, root, store, created, 1, created.Digest())
	input, noop := archiveObservedPlan(t, store, input)
	archiveInspectionApply(t, store, input, noop)
	if noop.Digest() == created.Digest() || noop.Entries()[0].Disposition != "already_present" {
		t.Fatal("fresh accepted no-op did not select a different operation")
	}
	for index := range noop.Entries() {
		archiveItemReadHealthy(t, root, store, noop, index, created.Digest())
	}
	t.Log("delivery: genuine create, duplicate and distinct later no-op read the actual proof's creating operation, not the selected no-op operation")
}

func TestArchiveItemReadPureAdmission(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	before := archiveTree(t, root)
	for _, scenario := range []struct {
		name      string
		store     *ArchiveStore
		ctx       context.Context
		operation string
		index     int
	}{
		{"nil_context", store, nil, plan.Digest(), 0},
		{"nil_store", nil, context.Background(), plan.Digest(), 0},
		{"negative_index", store, context.Background(), plan.Digest(), -1},
		{"index_ceiling", store, context.Background(), plan.Digest(), 256},
		{"large_index", store, context.Background(), plan.Digest(), int(^uint(0) >> 1)},
		{"bad_operation", store, context.Background(), strings.Repeat("X", 64), 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			calls := 0
			got, err := scenario.store.readOperationItem(scenario.ctx, scenario.operation, scenario.index, archiveInspectionHooks{beforeIO: func() { calls++ }})
			assertArchiveItemReadError(t, got, err, "")
			if calls != 0 {
				t.Fatal("pure invalid read selector or context reached filesystem admission")
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		calls := 0
		got, err := store.readOperationItem(ctx, plan.Digest(), 0, archiveInspectionHooks{beforeIO: func() { calls++ }})
		assertArchiveItemReadError(t, got, err, "storage_cancelled")
		if calls != 0 {
			t.Fatal("cancelled item read reached filesystem admission")
		}
	})
	t.Run("in_range_but_absent_index", func(t *testing.T) {
		got, err := store.ReadOperationItem(context.Background(), plan.Digest(), 255)
		assertArchiveItemReadError(t, got, err, "")
	})
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
}

// R2 omission selector. Equal-byte replacement keeps valid JSON and metadata;
// it must refuse because creating-proof ownership is not current identity.
func TestArchiveItemReadOwnershipControl(t *testing.T) {
	for _, mutation := range []string{"missing_proof", "changed_bytes", "equal_byte_replacement", "missing_target"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			archiveItemReadHealthy(t, root, store, plan, 0, plan.Digest())
			path := filepath.Join(root, plan.Entries()[0].Destination)
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "missing_proof":
				proof := filepath.Join(root, proofName(plan.Entries()[0].Destination))
				if err := os.Rename(proof, proof+".preserved"); err != nil {
					t.Fatal(err)
				}
			case "changed_bytes":
				at := bytes.Index(data, []byte("inspection-private-body-canary"))
				if at < 0 {
					t.Fatal("healthy writer did not deliver the hash-control canary")
				}
				data[at] = 'X'
				archiveWriteFixture(t, path, data)
			case "equal_byte_replacement":
				opened, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer opened.Close()
				if err := os.Rename(path, path+".preserved"); err != nil {
					t.Fatal(err)
				}
				archiveWriteFixture(t, path, data)
			case "missing_target":
				if err := os.Rename(path, path+".preserved"); err != nil {
					t.Fatal(err)
				}
			}
			if mutation == "changed_bytes" || mutation == "equal_byte_replacement" {
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				after, err := os.Lstat(path)
				if err != nil || after.Mode() != info.Mode() || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || (os.SameFile(after, info) != (mutation == "changed_bytes")) {
					t.Fatal("intended hash/inode change did not preserve size, mode and mtime controls")
				}
			}
			before := archiveTree(t, root)
			got, err := store.ReadOperationItem(context.Background(), plan.Digest(), 0)
			assertArchiveItemReadError(t, got, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			t.Logf("delivery: genuine completed write calibrated, then actual %s delivered without journal repair", mutation)
		})
	}
}

func TestArchiveItemReadIncompleteOwnedContent(t *testing.T) {
	for _, stage := range []string{"after_publish", "before_complete"} {
		t.Run(stage, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			delivered := 0
			store.testFault = func(current string, index int) error {
				if current == stage && (stage == "before_complete" || index == 0) {
					delivered++
					return errors.New("read-private-interruption")
				}
				return nil
			}
			receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			store.testFault = nil
			if delivered != 1 || receipt.Complete {
				t.Fatal("actual incomplete writer stage was not delivered once")
			}
			if stage == "before_complete" {
				archiveItemReadHealthy(t, root, store, plan, 0, plan.Digest())
			} else {
				before := archiveTree(t, root)
				got, err := store.ReadOperationItem(context.Background(), plan.Digest(), 0)
				assertArchiveItemReadError(t, got, err, "")
				assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			}
			t.Logf("delivery: real writer interrupted at %s; historical completion is neither sufficient nor required for current proof-bound reading", stage)
		})
	}
}

// Rebuild only synthetic test evidence after genuine Apply. The resulting
// malformed payload is proof-bound and calibrates as owned_matching, but it is
// explicitly NOT something accepted by the original writer or a vendor export.
func archiveReadRebuildProofBoundPayload(t *testing.T, root string, store *ArchiveStore, plan Plan, index int, data []byte) {
	t.Helper()
	entry := plan.Entries()[index]
	path := filepath.Join(root, entry.Destination)
	archiveWriteFixture(t, path, data)
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	identity, ok := archiveStatIdentity(info)
	if !ok {
		t.Fatal("no actual physical identity for rebuilt payload")
	}
	intentPath := filepath.Join(root, operationName(plan.Digest()), "intent.json")
	intentData, err := os.ReadFile(intentPath)
	if err != nil {
		t.Fatal(err)
	}
	var intent archiveIntent
	if err := json.Unmarshal(intentData, &intent); err != nil {
		t.Fatal(err)
	}
	for i := range intent.Items {
		if intent.Items[i].Destination == entry.Destination {
			intent.Items[i].ContentHash = previewHash(data)
		}
	}
	intentData, err = json.Marshal(intent)
	if err != nil {
		t.Fatal(err)
	}
	archiveWriteFixture(t, intentPath, intentData)
	proofPath := filepath.Join(root, proofName(entry.Destination))
	proofData, err := os.ReadFile(proofPath)
	if err != nil {
		t.Fatal(err)
	}
	var proof archiveProof
	if err := json.Unmarshal(proofData, &proof); err != nil {
		t.Fatal(err)
	}
	proof.ContentHash, proof.Identity = previewHash(data), identity
	proofData, err = json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}
	archiveWriteFixture(t, proofPath, proofData)
	inspection := archiveInspectionRead(t, root, store, plan.Digest())
	if !inspection.CompletionRecorded || inspection.Items[index].State != "owned_matching" || inspection.Items[index].OwnershipOperationID != plan.Digest() {
		t.Fatal("rebuilt schema fixture did not calibrate actual ownership independently of payload decoding")
	}
	t.Log("delivery: synthetic payload hash and physical proof identity rebuilt; unchanged historical completion still validates; actual inspector independently reports owned_matching, not writer acceptance")
}

// R3 semantic omission selector: active_rule reaches the actual reader with
// independently calibrated proof ownership and must fail if Validate is omitted.
func TestArchiveItemReadSchemaControl(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		index  int
		mutate func(*archiveRecord)
		raw    func([]byte) []byte
	}{
		{"future_version", 0, func(r *archiveRecord) { r.SchemaVersion++ }, nil},
		{"wrong_format", 0, func(r *archiveRecord) { r.Format = "native.session" }, nil},
		{"wrong_owner", 0, func(r *archiveRecord) { r.Owner = "foreign" }, nil},
		{"wrong_id", 0, func(r *archiveRecord) { r.ID = strings.Repeat("e", 64) }, nil},
		{"wrong_nested_id", 0, func(r *archiveRecord) { r.Conversation.ID = strings.Repeat("e", 64) }, nil},
		{"native_kind", 0, func(r *archiveRecord) { r.Kind = "claude_native_session" }, nil},
		{"both_nested_records", 0, func(r *archiveRecord) { rule := healthyArtifact().Rules[0]; rule.ID = r.ID; r.Rule = &rule }, nil},
		{"missing_nested_record", 0, func(r *archiveRecord) { r.Conversation = nil }, nil},
		{"invalid_role", 0, func(r *archiveRecord) { r.Conversation.Turns[0].Role = "executor" }, nil},
		{"false_preserved_fidelity", 0, func(r *archiveRecord) { r.Conversation.Turns[0].Timestamp = "" }, nil},
		{"active_rule", 1, func(r *archiveRecord) { r.Rule.Active = true }, nil},
		{"escaping_rule_scope", 1, func(r *archiveRecord) { r.Rule.Scope = Scope{Kind: "nested", Path: "../escape"} }, nil},
		{"unknown_field", 0, nil, func(data []byte) []byte { return append([]byte(`{"unowned":true,`), data[1:]...) }},
		{"wrong_case_field", 0, nil, func(data []byte) []byte { return bytes.Replace(data, []byte(`"format":`), []byte(`"Format":`), 1) }},
		{"duplicate_field", 0, nil, func(data []byte) []byte { return append([]byte(`{"schema_version":1,`), data[1:]...) }},
		{"wrong_scalar_type", 0, nil, func(data []byte) []byte {
			return bytes.Replace(data, []byte(`"schema_version":1`), []byte(`"schema_version":"1"`), 1)
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			archiveItemReadHealthy(t, root, store, plan, scenario.index, plan.Digest())
			data := plan.Entries()[scenario.index].Bytes
			if scenario.mutate != nil {
				var record archiveRecord
				if err := json.Unmarshal(data, &record); err != nil {
					t.Fatal(err)
				}
				scenario.mutate(&record)
				var err error
				data, err = json.Marshal(record)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				data = scenario.raw(data)
			}
			if bytes.Equal(data, plan.Entries()[scenario.index].Bytes) {
				t.Fatal("schema mutation did not alter the actual target bytes")
			}
			archiveReadRebuildProofBoundPayload(t, root, store, plan, scenario.index, data)
			before := archiveTree(t, root)
			got, err := store.ReadOperationItem(context.Background(), plan.Digest(), scenario.index)
			assertArchiveItemReadError(t, got, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
}

func TestArchiveItemReadExistingLock(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	archiveItemReadHealthy(t, root, store, plan, 0, plan.Digest())
	lock := filepath.Join(root, archiveLockName)
	held, err := os.OpenFile(lock, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := filelock.Lock(held); err != nil {
		t.Fatal(err)
	}
	before := archiveTree(t, root)
	got, err := store.ReadOperationItem(context.Background(), plan.Digest(), 0)
	assertArchiveItemReadError(t, got, err, "storage_lock_busy")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	if err := filelock.Unlock(held); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(lock, lock+".preserved"); err != nil {
		t.Fatal(err)
	}
	before = archiveTree(t, root)
	got, err = store.ReadOperationItem(context.Background(), plan.Digest(), 0)
	assertArchiveItemReadError(t, got, err, "")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: exact-item reader refuses real writer-held and physically absent locks without creating lock state")
}

func TestArchiveItemReadBetweenPassBoundary(t *testing.T) {
	for _, mutation := range []string{"payload_bytes", "payload_inode", "cancel", "hook_error"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			archiveItemReadHealthy(t, root, store, plan, 0, plan.Digest())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			delivered := 0
			var after map[string]archiveTreeEntry
			got, err := store.readOperationItem(ctx, plan.Digest(), 0, archiveInspectionHooks{stage: func(stage string) error {
				if stage != "after_read" || delivered != 0 {
					t.Fatal("exact-item reader did not deliver one completed first-pass boundary")
				}
				delivered++
				path := filepath.Join(root, plan.Entries()[0].Destination)
				switch mutation {
				case "payload_bytes":
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					archiveWriteFixture(t, path, append(data, ' '))
				case "payload_inode":
					archiveInspectionRetarget(t, path)
				case "cancel":
					cancel()
				case "hook_error":
					after = archiveTree(t, root)
					return errors.New("read-private-hook-canary")
				}
				after = archiveTree(t, root)
				return nil
			}})
			if delivered != 1 || after == nil {
				t.Fatal("between-pass treatment was not delivered")
			}
			assertArchiveItemReadError(t, got, err, "")
			assertArchiveTreeUnchanged(t, after, archiveTree(t, root))
			t.Logf("delivery: actual retained-payload snapshot boundary received %s; no private record escaped on refusal", mutation)
		})
	}
}
