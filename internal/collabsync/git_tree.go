package collabsync

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func validGitCommitID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func (a *GitAdapter) gitArtifactPathValid(relative string) bool {
	if relative == "" || filepath.IsAbs(relative) || filepath.ToSlash(filepath.Clean(filepath.FromSlash(relative))) != relative || strings.Contains(relative, "\\") || hasGitInspectionControl(relative) {
		return false
	}
	return (strings.HasPrefix(relative, "notes/") || strings.HasPrefix(relative, "comments/")) && strings.HasSuffix(relative, ".md") && !strings.Contains(relative, "/../")
}

func (a *GitAdapter) readGitDocuments(ctx context.Context, git gitSyncRunner, tip string, index gitSyncIndex, binding CapabilityBinding) (map[string]localMarkdownDocument, error) {
	documents := map[string]localMarkdownDocument{}
	if tip == "" {
		return documents, nil
	}
	if !validGitCommitID(tip) {
		return nil, errors.New("Git snapshot commit is invalid")
	}
	listing, err := git.run(ctx, gitSyncCommandTimeout, "ls-tree", "-r", "-z", tip, "--", a.repoRelative("notes"), a.repoRelative("comments"))
	if err != nil {
		return nil, errors.New("Git managed tree could not be inspected")
	}
	for _, item := range strings.Split(string(listing), "\x00") {
		if item == "" {
			continue
		}
		parts := strings.SplitN(item, "\t", 2)
		if len(parts) != 2 {
			return nil, errors.New("Git managed tree entry is invalid")
		}
		path := parts[1]
		relative := strings.TrimPrefix(path, a.namespace+"/")
		if !strings.HasSuffix(relative, ".md") {
			continue
		}
		if !a.gitArtifactPathValid(relative) || !strings.HasPrefix(parts[0], "100644 blob ") && !strings.HasPrefix(parts[0], "100755 blob ") {
			return nil, errors.New("Git managed artifact must be a tracked regular Markdown file")
		}
		raw, err := git.run(ctx, gitSyncCommandTimeout, "show", "--no-textconv", tip+":"+path)
		if err != nil || len(raw) > gitSyncMaxFileBytes {
			return nil, errors.New("Git managed artifact could not be read within its limit")
		}
		metadata, body, managed, err := parseLocalMarkdown(raw)
		if err != nil {
			return nil, errors.New("Git managed Markdown metadata is invalid")
		}
		if !managed || metadata.BindingID != binding.ID {
			continue
		}
		if validateGitMetadata(metadata, binding) != nil {
			return nil, errors.New("Git managed artifact identity does not match its binding")
		}
		if _, duplicate := documents[metadata.RemoteID]; duplicate {
			return nil, errors.New("Git managed identity occurs in multiple files")
		}
		commit, err := git.run(ctx, gitSyncCommandTimeout, "log", "-1", "--format=%H", tip, "--", path)
		if err != nil || !validGitCommitID(strings.TrimSpace(string(commit))) {
			return nil, errors.New("Git artifact changing commit could not be read")
		}
		documents[metadata.RemoteID] = localMarkdownDocument{metadata: metadata, body: body, relativePath: relative, remoteRevision: strings.TrimSpace(string(commit))}
		if len(documents) > localMarkdownMaxFiles {
			return nil, errors.New("Git managed artifact count exceeds its limit")
		}
	}
	for remoteID, entry := range index.Entries {
		if entry.RemoteID != remoteID || entry.BindingID != entry.Metadata.BindingID || !a.gitArtifactPathValid(entry.RelativePath) || entry.Sequence > index.Sequence || entry.Metadata.RemoteID != remoteID {
			return nil, errors.New("Git sidecar entry identity, path or sequence is invalid")
		}
		if entry.BindingID != binding.ID {
			continue
		}
		if validateGitMetadata(entry.Metadata, binding) != nil || !validGitCommitID(entry.CommitSHA) {
			return nil, errors.New("Git sidecar artifact metadata or provenance is invalid")
		}
		if _, exists := documents[remoteID]; exists {
			if entry.Metadata.Tombstone {
				return nil, errors.New("Git tombstone conflicts with an extant managed artifact")
			}
			continue
		}
		// Actual tracked deletion is an observed tombstone, using the commit
		// that removed the path. Explicit sidecar tombstones retain their own
		// content commit and do not acquire every bookkeeping commit's revision.
		revision := entry.CommitSHA
		if !entry.Metadata.Tombstone {
			out, err := git.run(ctx, gitSyncCommandTimeout, "log", "-1", "--format=%H", tip, "--", a.repoRelative(entry.RelativePath))
			if err != nil || !validGitCommitID(strings.TrimSpace(string(out))) {
				return nil, errors.New("Git artifact deletion commit could not be read")
			}
			revision = strings.TrimSpace(string(out))
		}
		metadata := localMarkdownTombstoneMetadata(entry.Metadata)
		documents[remoteID] = localMarkdownDocument{metadata: metadata, remoteRevision: revision, relativePath: entry.RelativePath}
	}
	return documents, nil
}

// Commit cursors observe ordinary Git writers without requiring them to edit
// Commandem's sidecar sequence. An incomplete page freezes its tip so a new
// remote edit cannot alter its remaining events between page requests.
type gitTreeCursor struct {
	base, tip string
	offset    int
}

func parseGitTreeCursor(value string) (gitTreeCursor, error) {
	if value == "" {
		return gitTreeCursor{}, nil
	}
	parts := strings.Split(value, ":")
	if len(parts) == 2 && parts[0] == "git2" && (parts[1] == "unborn" || validGitCommitID(parts[1])) {
		base := parts[1]
		if base == "unborn" {
			base = ""
		}
		return gitTreeCursor{base: base}, nil
	}
	if len(parts) == 4 && parts[0] == "git2" && (parts[1] == "" || validGitCommitID(parts[1])) && validGitCommitID(parts[2]) {
		offset, err := strconv.Atoi(parts[3])
		if err == nil && offset >= 0 && offset <= localMarkdownMaxFiles {
			return gitTreeCursor{base: parts[1], tip: parts[2], offset: offset}, nil
		}
	}
	return gitTreeCursor{}, errors.New("Git pull cursor is invalid or uses the unsupported old sequence protocol")
}

func completedGitTreeCursor(tip string) string {
	if tip == "" {
		tip = "unborn"
	}
	return "git2:" + tip
}

func (a *GitAdapter) pullGitTree(ctx context.Context, request CapabilityPullRequest, git gitSyncRunner, currentTip string, cursor gitTreeCursor) (CapabilityPullPage, error) {
	tip := currentTip
	if cursor.tip != "" {
		tip = cursor.tip
	}
	if tip == "" {
		if cursor.base != "" {
			return CapabilityPullPage{}, errors.New("Git selected branch was deleted after its recorded cursor")
		}
		return CapabilityPullPage{Events: []CapabilityRemoteEvent{}, Complete: true, NextCursor: completedGitTreeCursor("")}, nil
	}
	for _, ancestor := range []string{cursor.base, cursor.tip} {
		if ancestor == "" || ancestor == currentTip {
			continue
		}
		if _, err := git.run(ctx, gitSyncCommandTimeout, "merge-base", "--is-ancestor", ancestor, currentTip); err != nil {
			return CapabilityPullPage{}, errors.New("Git cursor is not in the selected branch history; explicit reconciliation is required")
		}
	}
	if tip != currentTip {
		if _, err := git.run(ctx, gitSyncCommandTimeout, "reset", "--hard", "--quiet", tip); err != nil {
			return CapabilityPullPage{}, errors.New("Git frozen pull snapshot could not be restored")
		}
	}
	index, err := a.loadIndex()
	if err != nil {
		return CapabilityPullPage{}, err
	}
	docs, err := a.readGitDocuments(ctx, git, tip, index, request.Binding)
	if err != nil {
		return CapabilityPullPage{}, err
	}
	previous := map[string]localMarkdownDocument{}
	if cursor.base != "" && cursor.base != tip {
		// Read the historical sidecar directly, without changing the checked-out
		// current snapshot and without falling back on a caller-supplied path.
		priorIndex := emptyGitSyncIndex()
		raw, readErr := git.run(ctx, gitSyncCommandTimeout, "show", "--no-textconv", cursor.base+":"+a.repoRelative(gitSyncIndexName))
		if readErr == nil && decodeOwnedMarkdownJSON(raw, &priorIndex) != nil {
			return CapabilityPullPage{}, errors.New("Git historical sidecar is invalid")
		}
		previous, err = a.readGitDocuments(ctx, git, cursor.base, priorIndex, request.Binding)
		if err != nil {
			return CapabilityPullPage{}, err
		}
	} else if cursor.base == tip {
		previous = docs
	}
	ids := make([]string, 0, len(docs))
	for id, document := range docs {
		prior, exists := previous[id]
		if !exists || prior.remoteRevision != document.remoteRevision || prior.metadata.Tombstone != document.metadata.Tombstone {
			ids = append(ids, id)
		}
	}
	// A direct deletion of a newly authored managed file has no sidecar entry.
	for id, prior := range previous {
		if _, exists := docs[id]; exists {
			continue
		}
		out, err := git.run(ctx, gitSyncCommandTimeout, "log", "-1", "--format=%H", tip, "--", a.repoRelative(prior.relativePath))
		if err != nil || !validGitCommitID(strings.TrimSpace(string(out))) {
			return CapabilityPullPage{}, errors.New("Git direct deletion provenance is invalid")
		}
		prior.metadata, prior.body, prior.remoteRevision = localMarkdownTombstoneMetadata(prior.metadata), "", strings.TrimSpace(string(out))
		docs[id] = prior
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if cursor.offset > len(ids) {
		return CapabilityPullPage{}, errors.New("Git pull cursor offset exceeds its snapshot")
	}
	end := cursor.offset + request.Limit
	if end > len(ids) {
		end = len(ids)
	}
	page := CapabilityPullPage{Events: []CapabilityRemoteEvent{}, Complete: end == len(ids)}
	for _, id := range ids[cursor.offset:end] {
		event, err := gitSyncEvent(docs[id], request.Binding)
		if err != nil {
			return CapabilityPullPage{}, err
		}
		page.Events = append(page.Events, event)
	}
	if page.Complete {
		page.NextCursor = completedGitTreeCursor(tip)
	} else {
		page.NextCursor = fmt.Sprintf("git2:%s:%s:%d", cursor.base, tip, end)
	}
	return page, nil
}
