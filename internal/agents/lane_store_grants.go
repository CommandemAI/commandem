package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

// laneStoreGrants is the shared write grant for sandboxed lane agents so the
// lane verbs (tell, announce, squadron, slot run, workbench take, receipts)
// can reach their stores. The Claude chat sandbox and the Antigravity worker
// seatbelt (antigravity_worker.go) both use it. Every entry is
// one store directory or one exact file under the Commandem support directory.
// Together with the roadmap lock files and orchestration/evidence (addLanePaths)
// these are the ONLY support-folder writes a Claude chat floor grants: the
// support root itself is not a root, so policy, settings, accounts (including
// other accounts' homes) and approvals stay unwritable. An account's OWN home
// is writable through the separate provider-state root, not through this list.
// Mission evidence is not on this list. workbench land writes review and
// landing receipts outside the chat sandbox. Granting missions/ would let any
// lane replace any Mission's evidence, and Antigravity uses this same list.
type laneStoreGrants struct {
	Dirs  []string // canonical directories, created if missing
	Files []string // exact files (and their .lck lock files) with a canonical parent
}

// laneStoreGrantList resolves the grants under the support directory. The
// directories are created with 0700 so seatbelt's canonical-path check passes.
func laneStoreGrantList() (laneStoreGrants, error) {
	root := support.Dir()
	if root == "" {
		return laneStoreGrants{}, fmt.Errorf("resolve lane store grants: no support directory")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return laneStoreGrants{}, fmt.Errorf("canonicalize lane store root: %w", err)
	}
	var out laneStoreGrants
	for _, dir := range []string{
		announce.Dir(), announce.AckDir(), announce.NamedDir(), squadron.DefaultDir(), buildslot.Dir(),
		filepath.Join(root, "workbench-reservations"), filepath.Join(root, "workbenches"), filepath.Join(root, "board"),
	} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return laneStoreGrants{}, fmt.Errorf("create lane store %s: %w", dir, err)
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return laneStoreGrants{}, fmt.Errorf("resolve lane store %s: %w", dir, err)
		}
		out.Dirs = append(out.Dirs, resolved)
	}
	for _, name := range []string{"receipts.jsonl", "announce_refusals.jsonl"} {
		out.Files = append(out.Files, filepath.Join(root, name), filepath.Join(root, name+".lck"))
	}
	return out, nil
}

// laneReadDenials are the private paths a sandboxed lane agent must not read:
// the terminal-session records Antigravity already hides, the owner's ssh
// keys and cloud/CLI credentials (codex, aws, gh), and every OTHER managed account home (its credentials), re-allowing only
// that home's transcript folders (accountTranscriptSubpaths). own is the
// agent's own provider home, which stays readable.
func laneReadDenials(home, own string) []string {
	denials := terminalSandboxReadDenials()
	if home != "" {
		denials = append(denials, filepath.Join(home, ".ssh"), filepath.Join(home, ".codex", "auth.json"),
			filepath.Join(home, ".aws", "credentials"), filepath.Join(home, ".config", "gh", "hosts.yml"),
			// Credentials that claude itself never reads. Not listed on purpose:
			// the login keychain, ~/.claude/.credentials.json and
			// ~/.gemini/oauth_creds.json, because claude (or a sibling agent) reads
			// its own sign-in there and denying them could break it; that could not
			// be verified without a real sign-in.
			filepath.Join(home, ".netrc"), filepath.Join(home, ".git-credentials"), filepath.Join(home, ".npmrc"),
			filepath.Join(home, ".gnupg", "private-keys-v1.d"), filepath.Join(home, ".aws", "sso", "cache"),
			filepath.Join(home, ".aws", "config"), filepath.Join(home, ".config", "gcloud"),
			filepath.Join(home, ".kube", "config"), filepath.Join(home, ".docker", "config.json"))
	}
	if root := support.Dir(); root != "" {
		denials = append(denials, filepath.Join(root, "agent-accounts.toml"))
	}
	accounts := support.Path("agent-accounts")
	providers, _ := os.ReadDir(accounts)
	for _, provider := range providers {
		if !provider.IsDir() {
			continue
		}
		homes, _ := os.ReadDir(filepath.Join(accounts, provider.Name()))
		for _, account := range homes {
			path := filepath.Join(accounts, provider.Name(), account.Name())
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil || !account.IsDir() || strings.EqualFold(resolved, own) || strings.EqualFold(path, own) {
				continue
			}
			denials = append(denials, path)
			for _, sub := range accountTranscriptSubpaths[provider.Name()] {
				denials = append(denials, sandbox.ReadReallowPrefix+filepath.Join(path, sub))
			}
		}
	}
	return denials
}

// accountTranscriptSubpaths are the only folders re-allowed inside ANOTHER
// account's denied home: its chat transcripts, so a lane can read the previous
// account's chat after an account switch. Credentials (.credentials.json,
// auth.json, oauth_creds.json), settings and everything else stay denied.
// Owner decision 2026-12-09.
var accountTranscriptSubpaths = map[string][]string{
	"claude": {"projects"},
	"codex":  {"sessions", "archived_sessions"},
}
