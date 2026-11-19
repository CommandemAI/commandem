package collabsync

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const LocalMarkdownBindingSetupSchemaVersion = 1

// LocalMarkdownBindingSetupRequest configures an existing directory, not a
// content operation. Account and Profile are logical references, not proof of
// authentication, filesystem access or collaborator privacy.
type LocalMarkdownBindingSetupRequest struct {
	SchemaVersion int          `json:"schema_version"`
	BindingID     string       `json:"binding_id"`
	Account       string       `json:"account"`
	Profile       string       `json:"profile"`
	ProjectID     string       `json:"project_id"`
	Directory     string       `json:"directory"`
	ObsidianVault string       `json:"obsidian_vault,omitempty"`
	PrivacyMode   privacy.Mode `json:"privacy_mode,omitempty"`
	Acknowledged  bool         `json:"acknowledged"`
}

// LocalMarkdownBindingSetupPlan is an in-memory configuration review. It has
// no Source, outbound content approval or delivery operation. Its digest does
// not authorize exporting any future Note or Comment.
type LocalMarkdownBindingSetupPlan struct {
	SchemaVersion      int                              `json:"schema_version"`
	Request            LocalMarkdownBindingSetupRequest `json:"request"`
	Binding            Binding                          `json:"binding"`
	Credential         CredentialReference              `json:"credential"`
	CapabilityEvidence string                           `json:"capability_evidence"`
	FileMode           string                           `json:"file_mode"`
	Retention          ProviderRetention                `json:"retention"`
	Disclosures        []string                         `json:"disclosures"`
	Allowed            bool                             `json:"allowed"`
	Denials            []string                         `json:"denials"`
	Digest             string                           `json:"digest"`
}

type LocalMarkdownBindingSetupResult struct {
	SchemaVersion int    `json:"schema_version"`
	BindingID     string `json:"binding_id"`
	ReviewDigest  string `json:"review_digest"`
	Created       bool   `json:"created"`
}

// PrepareLocalMarkdownBindingSetup only inspects directory identity. It never
// acquires an operations lock, creates a directory or reads note contents.
func PrepareLocalMarkdownBindingSetup(request LocalMarkdownBindingSetupRequest) (LocalMarkdownBindingSetupPlan, error) {
	if request.SchemaVersion != LocalMarkdownBindingSetupSchemaVersion {
		return LocalMarkdownBindingSetupPlan{}, fmt.Errorf("unsupported Local Markdown binding setup schema version %d", request.SchemaVersion)
	}
	for _, field := range []struct{ name, value string }{
		{"binding id", request.BindingID}, {"account", request.Account},
		{"Profile", request.Profile}, {"project id", request.ProjectID},
	} {
		if !validLocalMarkdownSetupIdentity(field.value) {
			return LocalMarkdownBindingSetupPlan{}, fmt.Errorf("%s must be nonempty valid UTF-8 without padding or control characters", field.name)
		}
	}
	if (request.Directory == "") == (request.ObsidianVault == "") {
		return LocalMarkdownBindingSetupPlan{}, errors.New("Local Markdown setup requires exactly one directory or Obsidian vault")
	}
	selected := request.Directory
	if request.ObsidianVault != "" {
		selected = request.ObsidianVault
	}
	if !validLocalMarkdownSetupIdentity(selected) {
		return LocalMarkdownBindingSetupPlan{}, errors.New("directory or vault must be nonempty valid UTF-8 without padding or control characters")
	}
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return LocalMarkdownBindingSetupPlan{}, err
	}
	provider, fileMode := LocalMarkdownProvider, "directory"
	root := ""
	if request.ObsidianVault != "" {
		inspection, err := InspectObsidianVault(request.ObsidianVault)
		if err != nil {
			return LocalMarkdownBindingSetupPlan{}, errors.New("Local Markdown setup requires an existing valid Obsidian vault")
		}
		root = inspection.ManagedDirectory
		request.ObsidianVault = filepath.Dir(root)
		provider, fileMode = ObsidianVaultFilesProvider, "obsidian_vault"
	} else {
		root, err = filepath.Abs(request.Directory)
		if err != nil || refuseDirectorySymlink(root) != nil {
			return LocalMarkdownBindingSetupPlan{}, errors.New("Local Markdown setup requires an existing real directory")
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return LocalMarkdownBindingSetupPlan{}, errors.New("Local Markdown setup directory identity cannot be resolved")
		}
		request.Directory = filepath.Clean(root)
	}
	request.PrivacyMode = mode
	caps, mapping, err := markdownFileCapabilities(provider)
	if err != nil {
		return LocalMarkdownBindingSetupPlan{}, err
	}
	binding := Binding{
		ID:             request.BindingID,
		Connection:     ConnectionRef{Provider: provider, Account: request.Account, Profile: request.Profile},
		LocalProjectID: request.ProjectID, RemoteContainer: root,
		Direction: DirectionPush, Authority: AuthorityLocalPrimary, Mapping: mapping,
	}
	if err := ValidateBinding(binding); err != nil {
		return LocalMarkdownBindingSetupPlan{}, err
	}
	plan := LocalMarkdownBindingSetupPlan{
		SchemaVersion: LocalMarkdownBindingSetupSchemaVersion, Request: request,
		Binding: binding, Credential: CredentialReference{Profile: request.Profile},
		CapabilityEvidence: caps.EvidenceRevision,
		FileMode:           fileMode, Retention: RetentionLocalFilesystem,
		Disclosures: []string{
			"Configuration only: no Note or Comment is saved, queued or exported by setup.",
			"Push-only and local-primary; setup does not import, watch or change destination defaults.",
			"Future content exports require their own exact operation and privacy approval.",
			"An existing real directory is required; setup does not create destination files.",
			"Filesystem permissions and external replication are not verified; collaborator ACLs are not modeled.",
			"Current Markdown and tombstones, not immutable history, editor certification or Obsidian Sync.",
		},
		Denials: []string{},
	}
	if fileMode == "obsidian_vault" {
		plan.Disclosures[3] = "An existing real Obsidian vault and .obsidian directory are required; the dedicated Commandem namespace is not created by setup."
		plan.Disclosures = append(plan.Disclosures, "The saved vault scope is rechecked for explicit delivery/retry; automatic file watching and Obsidian Sync are not enabled.")
	}
	if !request.Acknowledged {
		plan.Denials = append(plan.Denials, "standalone destination configuration requires explicit acknowledgement")
	}
	if mode == privacy.ModeIncognito {
		plan.Denials = append(plan.Denials, "Incognito refuses persistent collaboration destination setup")
	}
	plan.Allowed = len(plan.Denials) == 0
	raw, err := json.Marshal(plan)
	if err != nil {
		return LocalMarkdownBindingSetupPlan{}, err
	}
	plan.Digest = rawDigest(raw)
	return plan, nil
}

// ApplyLocalMarkdownBindingSetup creates metadata only. It never upserts an
// existing destination and never calls the content writer or adapter.
func ApplyLocalMarkdownBindingSetup(store *OperationsStore, plan LocalMarkdownBindingSetupPlan, approvedDigest string) (LocalMarkdownBindingSetupResult, error) {
	recomputed, err := PrepareLocalMarkdownBindingSetup(plan.Request)
	if err != nil {
		return LocalMarkdownBindingSetupResult{}, err
	}
	// Go string equality is byte-exact. Deep comparison also rejects invalid
	// UTF-8 in substituted fields that JSON encoding would otherwise replace.
	if !reflect.DeepEqual(recomputed, plan) {
		return LocalMarkdownBindingSetupResult{}, errors.New("Local Markdown setup plan no longer matches its reviewed request")
	}
	if !plan.Allowed {
		return LocalMarkdownBindingSetupResult{}, fmt.Errorf("Local Markdown setup is blocked: %s", strings.Join(plan.Denials, "; "))
	}
	if !validProofDigest(approvedDigest) || subtle.ConstantTimeCompare([]byte(plan.Digest), []byte(approvedDigest)) != 1 {
		return LocalMarkdownBindingSetupResult{}, errors.New("Local Markdown setup approval digest does not match the reviewed plan")
	}
	if store == nil || strings.TrimSpace(store.Path()) == "" {
		return LocalMarkdownBindingSetupResult{}, errors.New("collaboration operations store path is required")
	}
	scopeDirectory := plan.Binding.RemoteContainer
	if plan.Request.ObsidianVault != "" {
		scopeDirectory = plan.Request.ObsidianVault
	}
	statePath, err := localMarkdownSetupStatePath(store.Path(), scopeDirectory)
	if err != nil {
		return LocalMarkdownBindingSetupResult{}, err
	}
	contract, err := json.Marshal(recomputed.Binding)
	if err != nil {
		return LocalMarkdownBindingSetupResult{}, err
	}
	binding := CapabilityBinding{
		ID: recomputed.Binding.ID, Capability: CollaborationCapability,
		Provider: recomputed.Binding.Connection.Provider, Account: recomputed.Binding.Connection.Account,
		Profile: recomputed.Binding.Connection.Profile, LocalProject: recomputed.Binding.LocalProjectID,
		RemoteContainer: recomputed.Binding.RemoteContainer, Direction: string(DirectionPush),
		Authority: string(AuthorityLocalPrimary), PushEnabled: true, PullEnabled: false,
		MappingVersion: recomputed.Binding.Mapping.Version, CapabilityRevision: recomputed.CapabilityEvidence,
		Credential: recomputed.Credential, Contract: contract,
	}
	// Use the resolved state path, not an alias that could subsequently point
	// into the reviewed export directory. This is not an inode/sandbox proof.
	created, err := NewOperationsStore(statePath, store.clock).CreateCapabilityBinding(binding)
	if err != nil {
		return LocalMarkdownBindingSetupResult{}, err
	}
	return LocalMarkdownBindingSetupResult{SchemaVersion: LocalMarkdownBindingSetupSchemaVersion, BindingID: binding.ID, ReviewDigest: plan.Digest, Created: created}, nil
}

func validLocalMarkdownSetupIdentity(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Resolve a possibly absent state file through its existing ancestors without
// creating them. Neither its file nor its ordinary lock may live in the
// selected export subtree: acquiring a store lock there is itself a write.
func localMarkdownSetupStatePath(path, directory string) (string, error) {
	if err := refuseDirectorySymlink(directory); err != nil {
		return "", errors.New("Local Markdown setup destination is no longer a real directory")
	}
	directoryInfo, err := os.Stat(directory)
	if err != nil {
		return "", errors.New("Local Markdown setup destination cannot be inspected")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errors.New("collaboration setup state path is invalid")
	}
	ancestor := abs
	tail := []string{}
	for {
		info, statErr := os.Lstat(ancestor)
		if statErr == nil {
			if ancestor == abs && !info.Mode().IsRegular() {
				return "", errors.New("collaboration setup state must be a regular file or an absent file")
			}
			if len(tail) > 0 && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				return "", errors.New("collaboration setup state parent must be a directory")
			}
			resolved, resolveErr := filepath.EvalSymlinks(ancestor)
			if resolveErr != nil {
				return "", errors.New("collaboration setup state identity cannot be resolved")
			}
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			for _, candidate := range []string{resolved, resolved + ".lck", resolved + ".tmp"} {
				if candidate != resolved {
					auxiliary, auxiliaryErr := os.Lstat(candidate)
					if auxiliaryErr == nil {
						if !auxiliary.Mode().IsRegular() {
							return "", errors.New("collaboration setup refuses nonregular temporary state or lock entries")
						}
					} else if !os.IsNotExist(auxiliaryErr) {
						return "", errors.New("collaboration setup auxiliary state path cannot be inspected")
					}
				}
				relative, relErr := filepath.Rel(directory, candidate)
				if relErr != nil || relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))) {
					return "", errors.New("collaboration setup state and lock must be outside the destination directory")
				}
				// EvalSymlinks does not normalize case or Unicode aliases on
				// every filesystem. Compare actual ancestor identities too.
				for physical := candidate; ; physical = filepath.Dir(physical) {
					entry, physicalErr := os.Stat(physical)
					if physicalErr == nil && os.SameFile(directoryInfo, entry) {
						return "", errors.New("collaboration setup state and lock must be outside the physical destination directory")
					}
					if physicalErr != nil && !os.IsNotExist(physicalErr) {
						return "", errors.New("collaboration setup physical state path cannot be inspected")
					}
					if filepath.Dir(physical) == physical {
						break
					}
				}
			}
			return resolved, nil
		}
		if !os.IsNotExist(statErr) {
			return "", errors.New("collaboration setup state path cannot be inspected")
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", errors.New("collaboration setup state ancestor cannot be resolved")
		}
		tail, ancestor = append(tail, filepath.Base(ancestor)), parent
	}
}
