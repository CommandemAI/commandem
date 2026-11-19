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
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func archiveSearchHealthy(t *testing.T, root string, store *ArchiveStore, plan Plan, query, owner string, indices ...int) ArchiveOperationSearch {
	t.Helper()
	before := archiveTree(t, root)
	got, err := store.SearchOperation(context.Background(), plan.Digest(), query)
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	if err != nil || got.OperationID != plan.Digest() || got.Matches == nil || len(got.Matches) != len(indices) ||
		got.Summary != (ArchiveSearchSummary{TotalItems: len(plan.Entries()), SearchedItems: len(plan.Entries()), MatchedItems: len(indices)}) {
		t.Fatal("healthy genuine operation search changed selectors, ordered hits or summary")
	}
	for at, index := range indices {
		entry := plan.Entries()[index]
		data, err := os.ReadFile(filepath.Join(root, entry.Destination))
		if err != nil {
			t.Fatal(err)
		}
		var expected ExternalArchiveRecord
		if json.Unmarshal(data, &expected) != nil {
			t.Fatal("genuine stored payload did not calibrate the locator labels")
		}
		match := got.Matches[at]
		representation := ""
		var expectedFidelity []FieldFidelity
		if expected.Conversation != nil {
			representation, expectedFidelity = expected.Conversation.Representation, expected.Conversation.Fidelity
		} else {
			expectedFidelity = expected.Rule.Fidelity
		}
		if match.Index != index || match.ArchiveID != entry.ArchiveID || match.OwnershipOperationID != owner ||
			match.Platform != expected.Origin.Platform || match.Parser != expected.Parser || match.Kind != expected.Kind ||
			match.Representation != representation || !reflect.DeepEqual(match.Fidelity, expectedFidelity) {
			t.Fatal("locator lost selected index, creating ownership or declared source/fidelity")
		}
	}
	return got
}

func assertArchiveSearchError(t *testing.T, got ArchiveOperationSearch, err error, code string) {
	t.Helper()
	assertArchiveRefusal(t, err, code)
	if !reflect.DeepEqual(got, ArchiveOperationSearch{}) {
		t.Fatal("failed search returned partly certified matches or counts")
	}
}

func TestArchiveOperationSearchLiteralText(t *testing.T) {
	for _, representation := range []string{"document", "turns"} {
		t.Run(representation, func(t *testing.T) {
			root, store, input, _ := archiveInspectionFixture(t)
			chat := &input.Artifact.Conversations[0]
			body := "search-body-private: Exact café 🛰 repeated repeated"
			if representation == "document" {
				chat.Representation, chat.Turns, chat.Document = "document", nil, body
				for i := range chat.Fidelity {
					if chat.Fidelity[i].Field != "text" {
						chat.Fidelity[i].Grade, chat.Fidelity[i].Losses = "unknown", []string{"unverified"}
					}
				}
			} else {
				chat.Turns[0].Text = body
				chat.Turns = append(chat.Turns, Turn{Role: "assistant", Text: "another Exact turn", Timestamp: chat.Turns[0].Timestamp, SourceID: "search-turn-2"})
				chat.Turns[0].Attachments = []AttachmentRef{{Label: "search-attachment-private", Reference: "attachment-unfetched-private"}}
				for i := range chat.Fidelity {
					if chat.Fidelity[i].Field == "attachments" {
						chat.Fidelity[i].Grade, chat.Fidelity[i].Losses = "partial", []string{"unverified"}
					}
				}
			}
			input.Artifact.Rules[0].Content = "search-rule-private: Exact"
			input, plan := archiveObservedPlan(t, store, input)
			archiveInspectionApply(t, store, input, plan)
			for _, test := range []struct {
				query   string
				indices []int
			}{
				{"Exact", []int{0, 1}}, {"café", []int{0}}, {"🛰", []int{0}}, {"repeated", []int{0}},
				{"search-rule-private", []int{1}}, {"exact", nil}, {"cafe\u0301", nil}, {"missing text", nil},
				{"inspection-private-title-canary", nil}, {"inspection-private-source-canary", nil},
				{"inspection-private-owner-canary", nil}, {"attachment-unfetched-private", nil},
				{input.Artifact.Parser.ID, nil}, {input.Artifact.Origin.Platform, nil},
			} {
				got := archiveSearchHealthy(t, root, store, plan, test.query, plan.Digest(), test.indices...)
				encoded, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				for _, private := range []string{body, "Exact", "search-rule-private", root, "inspection-private-owner-canary",
					"inspection-private-source-canary", "inspection-private-title-canary", "attachment-unfetched-private"} {
					if bytes.Contains(encoded, []byte(private)) {
						t.Fatal("search locators echoed query, body, source path or account context")
					}
				}
			}
			if representation == "turns" {
				archiveSearchHealthy(t, root, store, plan, "repeatedanother", plan.Digest())
				archiveSearchHealthy(t, root, store, plan, "repeated\nanother", plan.Digest())
			}
			t.Log("delivery: genuine Apply calibrates literal hit/miss, Unicode byte identity, one locator per item despite repeated turns, and ignored inert declarations/references")
		})
	}
}

func TestArchiveOperationSearchPureAdmission(t *testing.T) {
	root, store, input, _ := archiveInspectionFixture(t)
	query := strings.Repeat("🛰", MaxArchiveSearchQueryBytes/4)
	input.Artifact.Conversations[0].Turns[0].Text = query
	input, plan := archiveObservedPlan(t, store, input)
	archiveInspectionApply(t, store, input, plan)
	calls := 0
	got, err := store.searchOperation(context.Background(), plan.Digest(), query, archiveInspectionHooks{beforeIO: func() { calls++ }})
	if err != nil || calls != 1 || len(got.Matches) != 1 || len(query) != MaxArchiveSearchQueryBytes {
		t.Fatal("exact 512-byte valid Unicode query did not calibrate actual admission")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, test := range []struct {
		name, query, operation string
		ctx                    context.Context
		store                  *ArchiveStore
	}{
		{"empty", "", plan.Digest(), context.Background(), store},
		{"one_over", query + "x", plan.Digest(), context.Background(), store},
		{"invalid_utf8", string([]byte{0xff}), plan.Digest(), context.Background(), store},
		{"nil_context", "Exact", plan.Digest(), nil, store},
		{"cancelled", "Exact", plan.Digest(), ctx, store},
		{"nil_store", "Exact", plan.Digest(), context.Background(), nil},
		{"bad_operation", "Exact", strings.Repeat("A", 64), context.Background(), store},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			before := archiveTree(t, root)
			got, err := test.store.searchOperation(test.ctx, test.operation, test.query, archiveInspectionHooks{beforeIO: func() { calls++ }})
			assertArchiveSearchError(t, got, err, "")
			if calls != 0 {
				t.Fatal("invalid search admission reached filesystem observer")
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
}

func TestArchiveOperationSearchPriorNoopAndAliases(t *testing.T) {
	root, store, input, _ := archiveInspectionFixture(t)
	alias := clone(t, input.Artifact).Conversations[0]
	alias.ID = "search-chat-alias"
	input.Artifact.Conversations = append(input.Artifact.Conversations, alias)
	input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: alias.ID, ProjectID: "selected-project"})
	input, first := archiveObservedPlan(t, store, input)
	if first.Entries()[1].Disposition != "duplicate" {
		t.Fatal("alias did not deliver genuine duplicate disposition")
	}
	archiveInspectionApply(t, store, input, first)
	archiveSearchHealthy(t, root, store, first, "inspection-private", first.Digest(), 0, 1, 2)
	input, noop := archiveObservedPlan(t, store, input)
	archiveInspectionApply(t, store, input, noop)
	if noop.Digest() == first.Digest() {
		t.Fatal("no-op did not deliver a distinct operation")
	}
	archiveSearchHealthy(t, root, store, noop, "inspection-private", first.Digest(), 0, 1, 2)
}

func TestArchiveOperationSearchItemCeilingAndDetachedAliases(t *testing.T) {
	root, store, input, _ := archiveInspectionFixture(t)
	original := clone(t, input.Artifact).Conversations[0]
	for index := 1; index < MaxEntries-1; index++ {
		alias := clone(t, Artifact{Format: input.Artifact.Format, SchemaVersion: input.Artifact.SchemaVersion,
			Origin: input.Artifact.Origin, Parser: input.Artifact.Parser, Conversations: []Conversation{original}, Rules: []Rule{}}).Conversations[0]
		alias.ID = "search-alias-" + strconv.Itoa(index)
		input.Artifact.Conversations = append(input.Artifact.Conversations, alias)
		input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: alias.ID, ProjectID: "selected-project"})
	}
	input, plan := archiveObservedPlan(t, store, input)
	if len(plan.Entries()) != MaxEntries || plan.Entries()[MaxEntries-2].Disposition != "duplicate" {
		t.Fatal("genuine alias operation did not deliver the exact 256-item ceiling")
	}
	archiveInspectionApply(t, store, input, plan)
	indices := make([]int, MaxEntries)
	for index := range indices {
		indices[index] = index
	}
	got := archiveSearchHealthy(t, root, store, plan, "inspection-private", plan.Digest(), indices...)
	if got.Matches[0].ArchiveID != got.Matches[1].ArchiveID {
		t.Fatal("bounded alias fixture did not search the same generated target twice by selected index")
	}
	last := len(got.Matches[0].Fidelity) - 1
	if len(got.Matches[0].Fidelity[last].Losses) == 0 {
		t.Fatal("genuine declared loss did not calibrate nested fidelity mutation")
	}
	want := got.Matches[1].Fidelity[last].Losses[0]
	got.Matches[0].Fidelity[last].Losses[0] = "caller-mutated-loss"
	got.Matches[0].Fidelity[last].Grade = "caller-mutated-grade"
	if got.Matches[1].Fidelity[last].Losses[0] != want || got.Matches[1].Fidelity[last].Grade == "caller-mutated-grade" {
		t.Fatal("one locator mutation rewrote another alias's declared fidelity")
	}
	archiveSearchHealthy(t, root, store, plan, "inspection-private", plan.Digest(), indices...)
	t.Log("delivery: actual writer admits 256 selected items backed by two distinct targets; every matching item has one locator, and caller mutations do not rewrite alias or future-call labels")
}

func TestArchiveOperationSearchRetainedPayloadBudget(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	archiveSearchHealthy(t, root, store, plan, "inspection-private", plan.Digest(), 0, 1)
	entries := plan.Entries()
	// Adversarial but strictly valid synthetic stored JSON: padding is actual
	// delivered payload, not free metadata. Genuine record semantics are intact;
	// rebuilt proof/intent ownership is independently calibrated by the inspector.
	padding := MaxTotalBytes - len(entries[0].Bytes) - len(entries[1].Bytes)
	if padding <= 0 {
		t.Fatal("genuine small payloads did not calibrate an aggregate-byte fixture")
	}
	data := append(bytes.Repeat([]byte{' '}, padding), entries[0].Bytes...)
	archiveReadRebuildProofBoundPayload(t, root, store, plan, 0, data)
	if len(data)+len(entries[1].Bytes) != MaxTotalBytes {
		t.Fatal("exact delivered aggregate payload budget was not constructed")
	}
	archiveSearchHealthy(t, root, store, plan, "inspection-private", plan.Digest(), 0, 1)
	// One extra byte leaves syntactically legal JSON but exceeds the operation's
	// delivered budget. This deliberately no longer matches its old proof; the
	// bounded reader must refuse before treating that row as merely unverified.
	archiveWriteFixture(t, filepath.Join(root, entries[0].Destination), append(data, ' '))
	before := archiveTree(t, root)
	got, err := store.SearchOperation(context.Background(), plan.Digest(), "inspection-private")
	assertArchiveSearchError(t, got, err, "storage_bytes")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: strict rebuilt proof-owned record plus companion consume exact 8 MiB and search; one additional delivered payload byte refuses zero result without budget relaxation")
}

// S2 omission selector: equal-byte replacement keeps strict JSON and hashes
// while creating-proof identity differs; its literal hit must remain excluded.
func TestArchiveOperationSearchOwnershipControl(t *testing.T) {
	for _, mutation := range []string{"missing_proof", "changed_bytes", "equal_byte_replacement", "missing_target"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			archiveSearchHealthy(t, root, store, plan, "do not execute", plan.Digest(), 0)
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
					t.Fatal("genuine hash-control canary absent")
				}
				data[at] = 'X'
				archiveWriteFixture(t, path, data)
			case "equal_byte_replacement", "missing_target":
				held, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer held.Close()
				if err := os.Rename(path, path+".preserved"); err != nil {
					t.Fatal(err)
				}
				if mutation == "equal_byte_replacement" {
					archiveWriteFixture(t, path, data)
				}
			}
			if mutation == "changed_bytes" || mutation == "equal_byte_replacement" {
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				after, err := os.Lstat(path)
				if err != nil || after.Mode() != info.Mode() || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) ||
					os.SameFile(after, info) != (mutation == "changed_bytes") {
					t.Fatal("hash/inode control failed to preserve size/mode/mtime")
				}
			}
			before := archiveTree(t, root)
			got, err := store.SearchOperation(context.Background(), plan.Digest(), "do not execute")
			want := ArchiveSearchSummary{TotalItems: 2, SearchedItems: 1, SkippedUnverified: 1}
			if mutation == "missing_target" {
				want.SkippedAbsent, want.SkippedUnverified = 1, 0
			}
			if err != nil || len(got.Matches) != 0 || got.Matches == nil || got.Summary != want {
				t.Fatal("current unproved/replaced/missing target was searched or skip evidence was concealed")
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
}

func TestArchiveOperationSearchIncompleteStates(t *testing.T) {
	for _, stage := range []string{"after_publish", "before_complete"} {
		t.Run(stage, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			delivered := 0
			store.testFault = func(current string, index int) error {
				if current == stage && (stage == "before_complete" || index == 0) {
					delivered++
					return errors.New("search-private-interruption")
				}
				return nil
			}
			receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			store.testFault = nil
			if delivered != 1 || receipt.Complete {
				t.Fatal("actual incomplete writer stage not delivered")
			}
			before := archiveTree(t, root)
			got, err := store.SearchOperation(context.Background(), plan.Digest(), "inspection-private")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			if err != nil {
				t.Fatal("genuine interrupted states unexpectedly refused")
			}
			want := ArchiveSearchSummary{TotalItems: 2, SkippedAbsent: 1, SkippedUnverified: 1}
			if stage == "before_complete" {
				want = ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2, MatchedItems: 2}
			}
			if got.Summary != want {
				t.Fatal("historical completion was confused with current searchable ownership")
			}
		})
	}
}

// S3 semantic omission selector: the real inspector first independently proves
// ownership of rebuilt active-rule evidence. Search must then refuse its schema.
func TestArchiveOperationSearchSchemaControl(t *testing.T) {
	for _, mutation := range []string{"active_rule", "active_nonmatching_later", "future_nonmatching_later", "unknown_field"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			query := "inspection-private-inactive-rule-canary"
			archiveSearchHealthy(t, root, store, plan, query, plan.Digest(), 1)
			var record ExternalArchiveRecord
			if json.Unmarshal(plan.Entries()[1].Bytes, &record) != nil {
				t.Fatal("genuine rule could not calibrate schema mutation")
			}
			if mutation == "future_nonmatching_later" {
				record.SchemaVersion++
			} else {
				record.Rule.Active = true
			}
			data, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			if mutation == "unknown_field" {
				data = append([]byte(`{"unowned":true,`), plan.Entries()[1].Bytes[1:]...)
			}
			archiveReadRebuildProofBoundPayload(t, root, store, plan, 1, data)
			if strings.Contains(mutation, "nonmatching") {
				query = "inspection-private-body-canary"
			}
			before := archiveTree(t, root)
			got, err := store.SearchOperation(context.Background(), plan.Digest(), query)
			assertArchiveSearchError(t, got, err, "storage_record")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
}

func TestArchiveOperationSearchExistingLock(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	archiveSearchHealthy(t, root, store, plan, "inspection-private", plan.Digest(), 0, 1)
	path := filepath.Join(root, archiveLockName)
	held, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := filelock.Lock(held); err != nil {
		t.Fatal(err)
	}
	before := archiveTree(t, root)
	got, err := store.SearchOperation(context.Background(), plan.Digest(), "inspection-private")
	assertArchiveSearchError(t, got, err, "storage_lock_busy")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	if err := filelock.Unlock(held); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".preserved"); err != nil {
		t.Fatal(err)
	}
	before = archiveTree(t, root)
	got, err = store.SearchOperation(context.Background(), plan.Digest(), "inspection-private")
	assertArchiveSearchError(t, got, err, "")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
}

// S4 comparison omission selector: same inode/size/mode/mtime but changed bytes
// are physically delivered after pass1, before the real second observation.
func TestArchiveOperationSearchBetweenPassControl(t *testing.T) {
	for _, mutation := range []string{"payload_bytes", "payload_inode", "intent", "root", "cancel"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			archiveSearchHealthy(t, root, store, plan, "inspection-private", plan.Digest(), 0, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			delivered := 0
			var after map[string]archiveTreeEntry
			got, err := store.searchOperation(ctx, plan.Digest(), "inspection-private", archiveInspectionHooks{stage: func(stage string) error {
				if stage != "after_read" {
					return nil
				}
				delivered++
				path := filepath.Join(root, plan.Entries()[0].Destination)
				switch mutation {
				case "payload_bytes", "payload_inode":
					info, err := os.Lstat(path)
					if err != nil {
						t.Fatal(err)
					}
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					if mutation == "payload_bytes" {
						at := bytes.Index(data, []byte("inspection-private-body-canary"))
						if at < 0 {
							t.Fatal("drift canary not delivered")
						}
						data[at] = 'X'
					} else {
						if err := os.Rename(path, path+".preserved"); err != nil {
							t.Fatal(err)
						}
					}
					archiveWriteFixture(t, path, data)
					if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				case "intent":
					path := filepath.Join(root, operationName(plan.Digest()), "intent.json")
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					archiveWriteFixture(t, path, append(data, ' '))
				case "root":
					if err := os.Rename(root, root+".preserved"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(root, 0o700); err != nil {
						t.Fatal(err)
					}
				case "cancel":
					cancel()
				}
				after = archiveTree(t, root)
				return nil
			}})
			if delivered != 1 {
				t.Fatal("between-pass condition was not actually delivered")
			}
			assertArchiveSearchError(t, got, err, "")
			assertArchiveTreeUnchanged(t, after, archiveTree(t, root))
		})
	}
}
