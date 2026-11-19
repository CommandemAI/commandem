package platformimport

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// ArchiveItemOutcome records only generated identity, index and category. A
// created outcome requires a durable verified commit proof. installed_pending
// means publication was observed but commit evidence was not completed.
type ArchiveItemOutcome struct {
	Index     int    `json:"index"`
	ArchiveID string `json:"archive_id"`
	Outcome   string `json:"outcome"`
}

// ArchiveApplyReceipt is not a multi-file transaction or rollback certificate.
// Errors can accompany honest partial outcomes; Complete is true only after
// every selected item and the final private operation receipt were persisted.
type ArchiveApplyReceipt struct {
	OperationID string               `json:"operation_id"`
	Complete    bool                 `json:"complete"`
	Items       []ArchiveItemOutcome `json:"items"`
}

func (s *ArchiveStore) fault(stage string, index int) error {
	if s.testFault != nil && s.testFault(stage, index) != nil {
		return storageError("interrupted")
	}
	return nil
}

// Apply is explicit, create-only retention. It ignores caller destination
// assertions, reconstructs real state under the importer lock, and rechecks the
// exact reviewed Plan. SourceSnapshot bytes remain caller-selected assertions;
// this method never reads or changes their original source files.
//
// A used review digest refuses rather than guessing crash recovery. A fresh
// observed/reviewed plan can no-op unchanged genuinely committed archives.
// Automatic recovery, destructive rollback and human-consent UI are not here.
func (s *ArchiveStore) Apply(ctx context.Context, plan Plan, fresh PreviewInput, mode privacy.Mode) (ArchiveApplyReceipt, error) {
	return s.apply(ctx, plan, fresh, mode, nil)
}

func (s *ArchiveStore) apply(ctx context.Context, plan Plan, fresh PreviewInput, mode privacy.Mode, refresh func(PreviewInput) (PreviewInput, error)) (ArchiveApplyReceipt, error) {
	receipt := ArchiveApplyReceipt{OperationID: plan.Digest(), Items: make([]ArchiveItemOutcome, 0)}
	if ctx == nil || ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	if mode != privacy.ModeStandard && mode != privacy.ModeStrict {
		return receipt, storageError("retention")
	}
	if s == nil || plan.state == nil {
		return receipt, storageError("plan")
	}
	if refresh != nil {
		var err error
		fresh, err = refresh(fresh)
		if err != nil {
			return receipt, err
		}
	}
	targets, err := ProposedTargets(fresh.Artifact, fresh.Selection)
	if err != nil {
		return receipt, err
	}
	f, err := s.open()
	if err != nil {
		return receipt, err
	}
	defer f.close()
	// Refuse stale input before even creating a lock or operation directory.
	actual, err := observeArchives(f, fresh.Artifact, targets)
	if err != nil {
		return receipt, err
	}
	fresh.Destinations = actual
	if err := plan.Recheck(fresh); err != nil {
		return receipt, err
	}
	lock, err := f.openLock(archiveLockName)
	if err != nil {
		return receipt, err
	}
	defer lock.Close()
	locked, err := filelock.TryLock(lock)
	if err != nil || !locked {
		return receipt, storageError("lock_busy")
	}
	defer filelock.Unlock(lock)
	if err := checkArchiveLock(f, lock); err != nil {
		return receipt, err
	}
	if err := f.checkRoot(); err != nil {
		return receipt, err
	}
	if refresh != nil {
		// This admission stage exists only for package-local delivery controls.
		// Original Apply passes nil and retains its supplied-byte contract.
		if err := s.fault("before_selected_refresh", -1); err != nil {
			return receipt, err
		}
		fresh, err = refresh(fresh)
		if err != nil {
			return receipt, err
		}
		targets, err = ProposedTargets(fresh.Artifact, fresh.Selection)
		if err != nil {
			return receipt, err
		}
	}
	actual, err = observeArchives(f, fresh.Artifact, targets)
	if err != nil {
		return receipt, err
	}
	fresh.Destinations = actual
	if err := plan.Recheck(fresh); err != nil {
		return receipt, err
	}
	if refresh != nil {
		if err := checkArchiveLock(f, lock); err != nil {
			return receipt, err
		}
	}
	entries := plan.Entries()
	intent := archiveIntent{Version: archiveStorageVersion, OperationID: plan.Digest(), Root: f.identity, Items: make([]archiveIntentItem, 0, len(entries))}
	for i, entry := range entries {
		receipt.Items = append(receipt.Items, ArchiveItemOutcome{Index: i, ArchiveID: entry.ArchiveID, Outcome: "not_attempted"})
		intent.Items = append(intent.Items, archiveIntentItem{Index: i, ArchiveID: entry.ArchiveID, Destination: entry.Destination, ContentHash: entry.ContentSHA256, Disposition: entry.Disposition})
	}
	// Checking a used intent is not permission to overwrite or repair it.
	if _, _, err := f.readFile(operationName(plan.Digest())+"/intent.json", archiveJournalLimit); !errors.Is(err, os.ErrNotExist) {
		return receipt, storageError("operation_exists")
	}
	if ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	for _, dir := range []string{operationName(plan.Digest()), archiveProofNamespace, archiveStageNamespace} {
		if err := f.ensureDir(dir); err != nil {
			return receipt, err
		}
	}
	intentData, _ := json.Marshal(intent)
	if len(intentData) > archiveJournalLimit {
		return receipt, storageError("journal_bound")
	}
	if _, err := f.createFile(operationName(plan.Digest())+"/intent.json", intentData); err != nil {
		return receipt, err
	}
	for i, entry := range entries {
		if ctx.Err() != nil {
			return receipt, storageError("cancelled")
		}
		if err := checkArchiveLock(f, lock); err != nil {
			return receipt, err
		}
		if entry.Disposition != "create" {
			receipt.Items[i].Outcome = entry.Disposition
			continue
		}
		if err := f.ensureDir(path.Dir(entry.Destination)); err != nil {
			return receipt, err
		}
		// A stray existing proof may never be replaced, even with absent target.
		if _, _, err := f.readFile(proofName(entry.Destination), archiveProofLimit); !errors.Is(err, os.ErrNotExist) {
			return receipt, storageError("proof_exists")
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return receipt, storageError("random")
		}
		stage := archiveStageNamespace + "/" + hex.EncodeToString(nonce[:]) + ".json"
		identity, err := f.createFile(stage, entry.Bytes)
		if err != nil {
			return receipt, err
		}
		if err := s.fault("before_publish", i); err != nil {
			return receipt, err
		}
		if err := checkArchiveLock(f, lock); err != nil {
			return receipt, err
		}
		identity, err = f.publishFile(stage, entry.Destination, identity)
		if err != nil {
			// Zero identity means a known pre-publication refusal. Nonzero
			// means the no-replace link succeeded before a later check failed.
			// Never label a foreign collision as an importer installation.
			if identity != (archiveIdentity{}) {
				receipt.Items[i].Outcome = "installed_pending"
			}
			return receipt, err
		}
		receipt.Items[i].Outcome = "installed_pending"
		if err := s.fault("after_publish", i); err != nil {
			return receipt, err
		}
		proof := archiveProof{Version: archiveStorageVersion, OperationID: plan.Digest(), Index: i, ArchiveID: entry.ArchiveID, Destination: entry.Destination, ContentHash: entry.ContentSHA256, Identity: identity}
		proofData, _ := json.Marshal(proof)
		if _, err := f.createFile(proofName(entry.Destination), proofData); err != nil {
			return receipt, err
		}
		// Commit only after descriptor-safe readback of both published bytes
		// and proof. Outcome evidence is not inferred from the link result.
		data, current, err := f.readFile(entry.Destination, MaxTotalBytes)
		if err != nil || current != identity || previewHash(data) != entry.ContentSHA256 {
			return receipt, storageError("readback")
		}
		stored, _, err := f.readFile(proofName(entry.Destination), archiveProofLimit)
		if err != nil || string(stored) != string(proofData) {
			return receipt, storageError("readback")
		}
		receipt.Items[i].Outcome = "created"
	}
	if err := s.fault("before_complete", len(entries)); err != nil {
		return receipt, err
	}
	if ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	final, err := observeArchives(f, fresh.Artifact, targets)
	if err != nil {
		return receipt, err
	}
	for i, item := range final.Entries {
		if !item.Present || item.Owner != ArchiveOwner || item.ArchiveID != entries[i].ArchiveID || item.ContentSHA256 != entries[i].ContentSHA256 {
			return receipt, storageError("readback")
		}
	}
	if err := checkArchiveLock(f, lock); err != nil {
		return receipt, err
	}
	completed := receipt
	completed.Complete = true
	data, _ := json.Marshal(completed)
	if _, err := f.createFile(operationName(plan.Digest())+"/complete.json", data); err != nil {
		return receipt, err
	}
	if err := f.checkRoot(); err != nil {
		return receipt, err
	}
	return completed, nil
}

func checkArchiveLock(f *privateArchiveFS, lock *os.File) error {
	return f.checkLock(lock)
}
