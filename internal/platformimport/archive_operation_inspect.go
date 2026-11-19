package platformimport

import (
	"context"
	"errors"
	"os"
	"reflect"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// ArchiveOperationInspection records one stable, read-only observation. Historical
// completion does not certify present targets or authorize recovery or rollback.
type ArchiveOperationInspection struct {
	OperationID        string                           `json:"operation_id"`
	CompletionRecorded bool                             `json:"completion_recorded"`
	Items              []ArchiveOperationInspectionItem `json:"items"`
}

// ArchiveOperationInspectionItem separates the declared action from current
// evidence. OwnershipOperationID is present only for owned_matching and names
// the validated proof's creating operation, which may be an earlier operation.
type ArchiveOperationInspectionItem struct {
	Index                int    `json:"index"`
	ArchiveID            string `json:"archive_id"`
	Disposition          string `json:"disposition"`
	State                string `json:"state"`
	OwnershipOperationID string `json:"ownership_operation_id,omitempty"`
}

// InspectOperation reads only an exact operation's bounded evidence while
// holding the existing importer lock. It creates no lock, directory or archive
// state and returns a zero result on every error. Coherence is among cooperating
// writers during observation; hostile same-UID atomicity and freshness after
// releasing the lock are not certified.
func (s *ArchiveStore) InspectOperation(ctx context.Context, operationID string) (ArchiveOperationInspection, error) {
	return s.inspectOperation(ctx, operationID, archiveInspectionHooks{})
}

// Fixture hooks are private and cannot be armed by public callers or environment.
type archiveInspectionHooks struct {
	beforeIO func()
	stage    func(string) error
}

// Search retains all bounded generated payloads privately. Existing inspection
// keeps -1 (no payload retention), and exact-item reading keeps its one index.
const archiveRetainAllPayloads = -2

func (s *ArchiveStore) inspectOperation(ctx context.Context, operationID string, hooks archiveInspectionHooks) (ArchiveOperationInspection, error) {
	pass, err := s.stableArchiveOperation(ctx, operationID, -1, hooks)
	if err != nil {
		return ArchiveOperationInspection{}, err
	}
	return pass.result, nil
}

// stableArchiveOperation owns the same existing-only lock and two-pass physical
// observation for inspection and exact-item reading. A retainIndex of -1
// means content-free inspection; archiveRetainAllPayloads retains the bounded
// operation for literal search; otherwise only its generated destination's
// payload is retained. The returned files are detached byte observations, not
// live filesystem authorization after the lock has been released.
func (s *ArchiveStore) stableArchiveOperation(ctx context.Context, operationID string, retainIndex int, hooks archiveInspectionHooks) (*archiveInspectionPass, error) {
	if ctx == nil || ctx.Err() != nil {
		return nil, storageError("cancelled")
	}
	if !hash.MatchString(operationID) {
		return nil, storageError("journal")
	}
	if s == nil {
		return nil, storageError("root")
	}
	if retainIndex < archiveRetainAllPayloads || retainIndex >= MaxEntries {
		return nil, storageError("index")
	}
	if hooks.beforeIO != nil {
		hooks.beforeIO()
	}
	f, err := s.open()
	if err != nil {
		return nil, err
	}
	defer f.close()
	lock, err := f.openInspectionLock()
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	// I2 acquisition omission target: omit only this block and the actual
	// independent-writer contention control must fail its busy refusal assertion.
	if locked, err := filelock.TryLock(lock); err != nil || !locked {
		return nil, storageError("lock_busy")
	}
	defer filelock.Unlock(lock)
	if err := checkArchiveLock(f, lock); err != nil {
		return nil, err
	}
	if err := f.checkRoot(); err != nil {
		return nil, err
	}
	first, err := observeArchiveOperationRetained(ctx, f, operationID, retainIndex)
	if err != nil {
		return nil, err
	}
	if hooks.stage != nil && hooks.stage("after_read") != nil {
		return nil, storageError("interrupted")
	}
	if ctx.Err() != nil {
		return nil, storageError("cancelled")
	}
	second, err := observeArchiveOperationRetained(ctx, f, operationID, retainIndex)
	if err != nil {
		return nil, err
	}
	if !archiveInspectionSameObservations(first.files, second.files) {
		return nil, storageError("identity")
	}
	if err := checkArchiveLock(f, lock); err != nil {
		return nil, err
	}
	if err := f.checkRoot(); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, storageError("cancelled")
	}
	return second, nil
}

type archiveInspectionObservation struct {
	Present  bool
	Identity archiveIdentity
	Hash     string
}

type archiveInspectionFile struct {
	observation archiveInspectionObservation
	data        []byte
}

type archiveInspectionPass struct {
	ctx               context.Context
	fs                *privateArchiveFS
	payloadRemaining  int
	metadataRemaining int
	files             map[string]archiveInspectionFile
	intents           map[string]archiveIntent
	proofs            map[string]archiveProof
	result            ArchiveOperationInspection
	retainDestination string
	retainAllPayloads bool
}

func archiveInspectionSameObservations(first, second map[string]archiveInspectionFile) bool {
	if len(first) != len(second) {
		return false
	}
	for name, before := range first {
		after, ok := second[name]
		if !ok || before.observation != after.observation {
			return false
		}
	}
	return true
}

// read caches both absence and present evidence. Actual bytes are charged once
// for each unique target/proof/completion read. Intent corroboration has a
// separate validator read, whose actual delivered bytes are charged by intent.
func (pass *archiveInspectionPass) read(name string, limit int, metadata bool) (archiveInspectionFile, error) {
	if pass.ctx.Err() != nil {
		return archiveInspectionFile{}, storageError("cancelled")
	}
	if cached, ok := pass.files[name]; ok {
		return cached, nil
	}
	remaining := &pass.payloadRemaining
	if metadata {
		remaining = &pass.metadataRemaining
	}
	if *remaining < 0 {
		return archiveInspectionFile{}, storageError("bytes")
	}
	// At the exact budget, a bounded one-byte probe can still validate absence
	// or a safe empty file. Any delivered byte then exceeds the budget and
	// refuses below; never guess absence or bypass the filesystem's safety checks.
	data, identity, err := pass.fs.readFile(name, min(limit, max(1, *remaining)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return archiveInspectionFile{}, err
	}
	file := archiveInspectionFile{}
	if err == nil {
		*remaining -= len(data)
		if *remaining < 0 {
			return archiveInspectionFile{}, storageError("bytes")
		}
		file.observation = archiveInspectionObservation{Present: true, Identity: identity, Hash: previewHash(data)}
		if metadata || pass.retainAllPayloads || name == pass.retainDestination {
			file.data = data
		}
	}
	pass.files[name] = file
	return file, nil
}

// intent retains the existing strict intent reader as the format owner. Its
// validated read is followed by a bounded physical observation with equal byte
// length and strict typed value. Both delivered reads consume metadata budget;
// the operation cache prevents additional reads for aliases or selected proofs.
func (pass *archiveInspectionPass) intent(operationID string) (archiveIntent, error) {
	if pass.ctx.Err() != nil {
		return archiveIntent{}, storageError("cancelled")
	}
	if cached, ok := pass.intents[operationID]; ok {
		return cached, nil
	}
	if pass.metadataRemaining <= 0 {
		return archiveIntent{}, storageError("bytes")
	}
	intent, delivered, err := readArchiveIntent(pass.fs, operationID, pass.metadataRemaining)
	if err != nil {
		return archiveIntent{}, err
	}
	pass.metadataRemaining -= delivered
	if pass.metadataRemaining < 0 {
		return archiveIntent{}, storageError("bytes")
	}
	file, err := pass.read(operationName(operationID)+"/intent.json", archiveJournalLimit, true)
	if err != nil {
		return archiveIntent{}, err
	}
	var observed archiveIntent
	if !file.observation.Present || len(file.data) != delivered || decodeStorage(file.data, &observed) != nil || !reflect.DeepEqual(intent, observed) {
		return archiveIntent{}, storageError("identity")
	}
	pass.intents[operationID] = intent
	return intent, nil
}

func (pass *archiveInspectionPass) completion(operationID string, intent archiveIntent) (bool, error) {
	file, err := pass.read(operationName(operationID)+"/complete.json", archiveJournalLimit, true)
	if err != nil || !file.observation.Present {
		return false, err
	}
	var receipt ArchiveApplyReceipt
	if decodeStorage(file.data, &receipt) != nil || receipt.OperationID != operationID || !receipt.Complete || len(receipt.Items) != len(intent.Items) {
		return false, storageError("journal")
	}
	for index, item := range intent.Items {
		outcome := item.Disposition
		if outcome == "create" {
			outcome = "created"
		}
		actual := receipt.Items[index]
		if actual.Index != index || actual.ArchiveID != item.ArchiveID || actual.Outcome != outcome {
			return false, storageError("journal")
		}
	}
	return true, nil
}

func (pass *archiveInspectionPass) proof(item archiveIntentItem) (archiveProof, bool, error) {
	name := proofName(item.Destination)
	if cached, ok := pass.proofs[name]; ok {
		return cached, true, nil
	}
	file, err := pass.read(name, archiveProofLimit, true)
	if err != nil || !file.observation.Present {
		return archiveProof{}, false, err
	}
	var proof archiveProof
	if decodeStorage(file.data, &proof) != nil || proof.Version != archiveStorageVersion || proof.Destination != item.Destination || proof.ArchiveID != item.ArchiveID || !hash.MatchString(proof.OperationID) || !hash.MatchString(proof.ContentHash) || proof.Index < 0 || proof.Index >= MaxEntries {
		return archiveProof{}, false, storageError("journal")
	}
	creating, err := pass.intent(proof.OperationID)
	if err != nil {
		return archiveProof{}, false, err
	}
	if proof.Index >= len(creating.Items) {
		return archiveProof{}, false, storageError("journal")
	}
	creator := creating.Items[proof.Index]
	if creator.Disposition != "create" || creator.Destination != proof.Destination || creator.ArchiveID != proof.ArchiveID || creator.ContentHash != proof.ContentHash {
		return archiveProof{}, false, storageError("journal")
	}
	pass.proofs[name] = proof
	return proof, true, nil
}

func observeArchiveOperation(ctx context.Context, fs *privateArchiveFS, operationID string) (*archiveInspectionPass, error) {
	return observeArchiveOperationRetained(ctx, fs, operationID, -1)
}

func observeArchiveOperationRetained(ctx context.Context, fs *privateArchiveFS, operationID string, retainIndex int) (*archiveInspectionPass, error) {
	pass := &archiveInspectionPass{
		ctx: ctx, fs: fs, payloadRemaining: MaxTotalBytes, metadataRemaining: MaxTotalBytes,
		files: make(map[string]archiveInspectionFile), intents: make(map[string]archiveIntent), proofs: make(map[string]archiveProof),
		retainAllPayloads: retainIndex == archiveRetainAllPayloads,
	}
	intent, err := pass.intent(operationID)
	if err != nil {
		return nil, err
	}
	if retainIndex >= 0 {
		if retainIndex >= len(intent.Items) {
			return nil, storageError("index")
		}
		pass.retainDestination = intent.Items[retainIndex].Destination
	}
	completed, err := pass.completion(operationID, intent)
	if err != nil {
		return nil, err
	}
	pass.result = ArchiveOperationInspection{OperationID: operationID, CompletionRecorded: completed,
		Items: make([]ArchiveOperationInspectionItem, 0, len(intent.Items))}
	for _, item := range intent.Items {
		target, err := pass.read(item.Destination, MaxTotalBytes, false)
		if err != nil {
			return nil, err
		}
		proof, present, err := pass.proof(item)
		if err != nil {
			return nil, err
		}
		observed := ArchiveOperationInspectionItem{Index: item.Index, ArchiveID: item.ArchiveID,
			Disposition: item.Disposition, State: "absent"}
		if target.observation.Present {
			observed.State = "unverified_present"
			if present {
				// I3 identity/hash predicate omission target: remove only these
				// current-byte/physical comparisons and the delivered changed-byte
				// and equal-byte distinct-inode ownership controls must turn RED.
				if target.observation.Identity == proof.Identity && target.observation.Hash == proof.ContentHash && target.observation.Hash == item.ContentHash {
					observed.State, observed.OwnershipOperationID = "owned_matching", proof.OperationID
				}
			}
		}
		pass.result.Items = append(pass.result.Items, observed)
	}
	if ctx.Err() != nil {
		return nil, storageError("cancelled")
	}
	return pass, nil
}
