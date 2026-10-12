//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// This control counts the bytes the filesystem really delivers, including
// legal JSON whitespace. Charging a canonical re-encoding would admit these
// individually valid intents while reading beyond the observation budget.
func TestPortableArchiveStorePaddedMetadataBudgetControl(t *testing.T) {
	root := archivePrivateRoot(t)
	store, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	aggregate := previewFixture()
	aggregate.Artifact.Conversations = nil
	aggregate.Artifact.Rules = []Rule{}
	aggregate.Selection.Mappings = nil
	aggregate.Sources = nil
	aggregate.Destinations = DestinationSnapshot{}
	operationIDs := make([]string, 0, 17)
	for index := 0; index < 17; index++ {
		input := previewFixture()
		input.Artifact.Rules = []Rule{}
		conversation := &input.Artifact.Conversations[0]
		conversation.ID = fmt.Sprintf("chat-%02d", index)
		conversation.Source.Path = fmt.Sprintf("exports/chat-%02d.md", index)
		conversation.Source.OriginalID = fmt.Sprintf("source-chat-%02d", index)
		input.Selection.Mappings = []ProjectMapping{{ItemID: conversation.ID, ProjectID: "selected-project"}}
		input.Sources = input.Sources[:1]
		input.Sources[0].Path = conversation.Source.Path
		input, plan := archiveObservedPlan(t, store, input)
		receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
		if err != nil {
			t.Fatal(err)
		}
		assertArchiveOutcomes(t, receipt, true, "created")
		operationIDs = append(operationIDs, plan.Digest())
		aggregate.Artifact.Conversations = append(aggregate.Artifact.Conversations, input.Artifact.Conversations[0])
		aggregate.Selection.Mappings = append(aggregate.Selection.Mappings, input.Selection.Mappings[0])
		aggregate.Sources = append(aggregate.Sources, input.Sources[0])
	}
	// Confirm the same combined observation is healthy before padding its
	// actual per-operation input. The control is not an invalid-artifact test.
	healthy, err := store.Observe(aggregate.Artifact, aggregate.Selection)
	if err != nil || len(healthy.Entries) != len(operationIDs) {
		t.Fatal("unpadded committed metadata did not give a complete healthy observation")
	}
	for _, entry := range healthy.Entries {
		if !entry.Present || entry.Owner != ArchiveOwner {
			t.Fatal("unpadded metadata control did not deliver committed archive ownership")
		}
	}
	var deliveredBytes int
	for _, operationID := range operationIDs {
		intentPath := filepath.Join(root, operationName(operationID), "intent.json")
		data, err := os.ReadFile(intentPath)
		if err != nil || len(data) >= archiveJournalLimit {
			t.Fatal("synthetic operation intent is not a valid bounded padding fixture")
		}
		data = append(data, bytes.Repeat([]byte{' '}, archiveJournalLimit-len(data))...)
		var intent archiveIntent
		if err := decodeStorage(data, &intent); err != nil || intent.OperationID != operationID {
			t.Fatal("legal whitespace padding changed the strict operation schema or identity")
		}
		archiveWriteFixture(t, intentPath, data)
		info, err := os.Stat(intentPath)
		if err != nil || info.Size() != archiveJournalLimit {
			t.Fatal("padded metadata was not delivered at the real filesystem read boundary")
		}
		deliveredBytes += len(data)
	}
	if deliveredBytes <= MaxTotalBytes {
		t.Fatal("control did not deliver metadata exceeding the aggregate byte budget")
	}
	before := archiveTree(t, root)
	_, err = store.Observe(aggregate.Artifact, aggregate.Selection)
	assertArchiveRefusal(t, err, "storage_bytes")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: 17 independently committed archives reached actual observation with strict valid 512 KiB intents; aggregate delivered metadata exceeded 8 MiB and refused without writes")
}

// The before-publish fault seam installs a real foreign occupant and returns
// nil, so publication itself must discover the collision. A pending-install
// receipt would falsely imply that the importer published this occupant.
func TestPortableArchiveStorePrepublicationCollisionOutcomeControl(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	targetPath := filepath.Join(root, plan.Entries()[0].Destination)
	foreignBytes := []byte("synthetic-foreign-prepublication-occupant")
	var foreignInfo os.FileInfo
	delivered := 0
	store.testFault = func(stage string, index int) error {
		if stage == "before_publish" && index == 0 {
			delivered++
			archiveWriteFixture(t, targetPath, foreignBytes)
			var err error
			foreignInfo, err = os.Lstat(targetPath)
			if err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "storage_collision")
	if delivered != 1 || foreignInfo == nil {
		t.Fatal("control did not deliver the actual final destination collision")
	}
	assertArchiveOutcomes(t, receipt, false, "not_attempted", "not_attempted")
	data, readErr := os.ReadFile(targetPath)
	current, statErr := os.Lstat(targetPath)
	if readErr != nil || statErr != nil || !bytes.Equal(data, foreignBytes) || !os.SameFile(foreignInfo, current) {
		t.Fatal("create-only collision changed the foreign occupant's bytes or identity")
	}
	if _, err := os.Lstat(filepath.Join(root, plan.Entries()[1].Destination)); !os.IsNotExist(err) {
		t.Fatal("prepublication collision permitted a subsequent archive to install")
	}
	t.Log("delivery: foreign final target inserted after stage creation reached actual no-replace publication; collision preserved it and receipt did not claim a pending import installation")
}

// A lock admitted at open must remain an ordinary current-user 0600 inode with
// one link at each apply checkpoint. These mutations preserve the held file
// descriptor, so a SameFile-only check cannot detect the lost private contract.
func TestPortableArchiveStoreHeldLockInvalidationControl(t *testing.T) {
	for _, stage := range []string{"before_publish", "before_complete"} {
		for _, mutation := range []string{"unsafe_mode", "hardlink"} {
			t.Run(stage+"/"+mutation, func(t *testing.T) {
				root, store, input, plan := archiveStoreFixture(t)
				lockPath := filepath.Join(root, archiveLockName)
				aliasPath := filepath.Join(root, "synthetic-lock-alias")
				delivered := 0
				store.testFault = func(actualStage string, index int) error {
					if actualStage != stage || stage == "before_publish" && index != 0 {
						return nil
					}
					delivered++
					if mutation == "unsafe_mode" {
						if err := os.Chmod(lockPath, 0o644); err != nil {
							t.Fatal(err)
						}
					} else if err := os.Link(lockPath, aliasPath); err != nil {
						t.Fatal(err)
					}
					return nil
				}
				receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
				code := "storage_mode"
				if mutation == "hardlink" {
					code = "storage_ownership"
				}
				assertArchiveRefusal(t, err, code)
				if delivered != 1 {
					t.Fatal("lock invalidation did not reach the actual held-descriptor checkpoint")
				}
				if stage == "before_publish" {
					assertArchiveOutcomes(t, receipt, false, "not_attempted", "not_attempted")
					assertArchiveNotInstalled(t, root, plan)
				} else {
					assertArchiveOutcomes(t, receipt, false, "created", "created")
				}
				if _, err := os.Lstat(filepath.Join(root, operationName(plan.Digest()), "complete.json")); !os.IsNotExist(err) {
					t.Fatal("invalidated held lock permitted a final complete operation record")
				}
				info, err := os.Lstat(lockPath)
				if err != nil {
					t.Fatal("held lock disappeared during refusal")
				}
				if mutation == "unsafe_mode" {
					if info.Mode().Perm() != 0o644 {
						t.Fatal("apply silently repaired the externally invalidated lock mode")
					}
				} else {
					alias, err := os.Lstat(aliasPath)
					if err != nil || !os.SameFile(info, alias) {
						t.Fatal("apply removed or replaced the external lock alias")
					}
				}
				t.Log("delivery: actual held lock mode or link count changed at the requested publication/finalization boundary; apply refused without repairing external state or claiming completion")
			})
		}
	}
}
