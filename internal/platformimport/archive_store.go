package platformimport

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
)

const (
	archiveOperationNamespace = PrivateArchiveNamespace + "/_operations"
	archiveProofNamespace     = PrivateArchiveNamespace + "/_proofs"
	archiveStageNamespace     = PrivateArchiveNamespace + "/_staging"
	archiveLockName           = ".platform-import.lock"
	archiveJournalLimit       = 512 << 10
	archiveProofLimit         = 8 << 10
	archiveStorageVersion     = 1
)

type archiveIdentity struct {
	Device   uint64 `json:"device"`
	Inode    uint64 `json:"inode"`
	Modified int64  `json:"modified"`
}

// ArchiveStore is an explicitly selected, existing private directory. Creating
// the handle performs read-only admission and freezes its identity. It neither
// chooses nor migrates a support directory. Imported archives have no native
// session, rule activation, Memory, provider or project-registry side effects.
type ArchiveStore struct {
	path      string
	identity  archiveIdentity
	testFault func(stage string, index int) error
}

// NewArchiveStore requires a canonical absolute root with ordinary ancestors,
// outside Git, owned by the current user with exact 0700 permissions. Missing,
// aliased and unsupported roots refuse without creating anything.
func NewArchiveStore(root string) (*ArchiveStore, error) {
	f, err := openPrivateArchiveFS(root)
	if err != nil {
		return nil, err
	}
	defer f.close()
	return &ArchiveStore{path: root, identity: f.identity}, nil
}

func (s *ArchiveStore) open() (*privateArchiveFS, error) {
	if s == nil {
		return nil, storageError("root")
	}
	f, err := openPrivateArchiveFS(s.path)
	if err != nil {
		return nil, err
	}
	if f.identity != s.identity {
		f.close()
		return nil, storageError("root_changed")
	}
	return f, nil
}

type archiveIntentItem struct {
	Index       int    `json:"index"`
	ArchiveID   string `json:"archive_id"`
	Destination string `json:"destination"`
	ContentHash string `json:"content_hash"`
	Disposition string `json:"disposition"`
}

type archiveIntent struct {
	Version     int                 `json:"version"`
	OperationID string              `json:"operation_id"`
	Root        archiveIdentity     `json:"root"`
	Items       []archiveIntentItem `json:"items"`
}

type archiveProof struct {
	Version     int             `json:"version"`
	OperationID string          `json:"operation_id"`
	Index       int             `json:"index"`
	ArchiveID   string          `json:"archive_id"`
	Destination string          `json:"destination"`
	ContentHash string          `json:"content_hash"`
	Identity    archiveIdentity `json:"identity"`
}

func storageError(category string) error { return invalid("storage_"+category, "/storage") }

func proofName(destination string) string {
	return archiveProofNamespace + "/" + previewHash([]byte(destination)) + ".json"
}

func operationName(digest string) string { return archiveOperationNamespace + "/" + digest }

func decodeStorage(data []byte, target any) error {
	if checkJSON(data) != nil || shape(data, reflect.TypeOf(target).Elem(), "/") != nil || json.Unmarshal(data, target) != nil {
		return storageError("journal")
	}
	return nil
}

func validArchiveDestination(value, id string) bool {
	const prefix = PrivateArchiveNamespace + "/"
	if !hash.MatchString(id) || len(value) != len(prefix)+64+1+64+5 || value[:len(prefix)] != prefix {
		return false
	}
	return hash.MatchString(value[len(prefix):len(prefix)+64]) && value[len(prefix)+64:] == "/"+id+".json"
}

func readArchiveIntent(f *privateArchiveFS, digest string, limit int) (archiveIntent, int, error) {
	var intent archiveIntent
	if !hash.MatchString(digest) {
		return intent, 0, storageError("journal")
	}
	if limit <= 0 {
		return intent, 0, storageError("bytes")
	}
	data, _, err := f.readFile(operationName(digest)+"/intent.json", min(archiveJournalLimit, limit))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return intent, 0, storageError("journal")
		}
		return intent, 0, err
	}
	if decodeStorage(data, &intent) != nil || intent.Version != archiveStorageVersion || intent.OperationID != digest || intent.Root != f.identity || len(intent.Items) == 0 || len(intent.Items) > MaxEntries {
		return archiveIntent{}, len(data), storageError("journal")
	}
	for i, item := range intent.Items {
		if item.Index != i || !validArchiveDestination(item.Destination, item.ArchiveID) || !hash.MatchString(item.ContentHash) || !oneOf(item.Disposition, "create", "already_present", "duplicate") {
			return archiveIntent{}, len(data), storageError("journal")
		}
	}
	return intent, len(data), nil
}

// Observe reads only the selected generated targets and their bounded ownership
// evidence. It creates no directories, lock, journal or source copies. The
// revision binds root/file/proof identities, not unauthenticated owner strings.
// A concurrent or pending write may refuse; this is not a writer authorization.
func (s *ArchiveStore) Observe(a Artifact, selection Selection) (DestinationSnapshot, error) {
	targets, err := ProposedTargets(a, selection)
	if err != nil {
		return DestinationSnapshot{}, err
	}
	f, err := s.open()
	if err != nil {
		return DestinationSnapshot{}, err
	}
	defer f.close()
	return observeArchives(f, a, targets)
}

func observeArchives(f *privateArchiveFS, a Artifact, targets []PreviewTarget) (DestinationSnapshot, error) {
	type observation struct {
		Destination string          `json:"destination"`
		Identity    archiveIdentity `json:"identity"`
		ContentHash string          `json:"content_hash"`
		ProofID     archiveIdentity `json:"proof_identity"`
		ProofHash   string          `json:"proof_hash"`
	}
	bindings := make([]observation, 0, len(targets))
	result := DestinationSnapshot{Entries: make([]DestinationState, 0, len(targets))}
	remaining := MaxTotalBytes
	metadataRemaining := MaxTotalBytes
	intents := make(map[string]archiveIntent)
	cachedBindings := make(map[string]observation)
	cachedStates := make(map[string]DestinationState)
	for _, target := range targets {
		itemID := ""
		if target.Index < len(a.Conversations) {
			itemID = a.Conversations[target.Index].ID
		} else {
			itemID = a.Rules[target.Index-len(a.Conversations)].ID
		}
		state := DestinationState{ItemID: itemID}
		if cached, ok := cachedStates[target.Destination]; ok {
			cached.ItemID = itemID
			result.Entries = append(result.Entries, cached)
			bindings = append(bindings, cachedBindings[target.Destination])
			continue
		}
		binding := observation{Destination: target.Destination}
		data, identity, err := f.readFile(target.Destination, max(1, remaining))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return DestinationSnapshot{}, err
		}
		proofData, proofID, proofErr := f.readFile(proofName(target.Destination), min(archiveProofLimit, max(1, metadataRemaining)))
		if proofErr != nil && !errors.Is(proofErr, os.ErrNotExist) {
			return DestinationSnapshot{}, proofErr
		}
		if errors.Is(err, os.ErrNotExist) {
			if proofErr == nil {
				return DestinationSnapshot{}, storageError("pending")
			}
		} else {
			remaining -= len(data)
			if remaining < 0 {
				return DestinationSnapshot{}, storageError("bytes")
			}
			state.Present, state.ContentSHA256 = true, previewHash(data)
			binding.Identity, binding.ContentHash = identity, state.ContentSHA256
			if proofErr == nil {
				metadataRemaining -= len(proofData)
				if metadataRemaining < 0 {
					return DestinationSnapshot{}, storageError("bytes")
				}
				var proof archiveProof
				if decodeStorage(proofData, &proof) != nil || proof.Version != archiveStorageVersion || proof.Destination != target.Destination || proof.ArchiveID != target.ArchiveID || !hash.MatchString(proof.ContentHash) || proof.Index < 0 {
					return DestinationSnapshot{}, storageError("journal")
				}
				intent, known := intents[proof.OperationID]
				if !known {
					var intentBytes int
					intent, intentBytes, err = readArchiveIntent(f, proof.OperationID, metadataRemaining)
					if err != nil {
						return DestinationSnapshot{}, err
					}
					// Charge bytes actually delivered by the filesystem, including
					// legal JSON whitespace, once per operation rather than alias.
					metadataRemaining -= intentBytes
					if metadataRemaining < 0 {
						return DestinationSnapshot{}, storageError("bytes")
					}
					intents[proof.OperationID] = intent
				}
				if proof.Index >= len(intent.Items) {
					return DestinationSnapshot{}, storageError("journal")
				}
				item := intent.Items[proof.Index]
				if item.Disposition != "create" || item.Destination != proof.Destination || item.ArchiveID != proof.ArchiveID || item.ContentHash != proof.ContentHash {
					return DestinationSnapshot{}, storageError("journal")
				}
				binding.ProofID, binding.ProofHash = proofID, previewHash(proofData)
				if proof.Identity == identity && proof.ContentHash == state.ContentSHA256 {
					state.Owner, state.ArchiveID = ArchiveOwner, target.ArchiveID
				}
			}
		}
		result.Entries = append(result.Entries, state)
		bindings = append(bindings, binding)
		cachedStates[target.Destination], cachedBindings[target.Destination] = state, binding
	}
	if err := f.checkRoot(); err != nil {
		return DestinationSnapshot{}, err
	}
	encoded, _ := json.Marshal(struct {
		Root  archiveIdentity `json:"root"`
		Items []observation   `json:"items"`
	}{f.identity, bindings})
	result.Revision = previewHash(encoded)
	return result, nil
}
