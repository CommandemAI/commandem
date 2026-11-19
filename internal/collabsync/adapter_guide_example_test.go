package collabsync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// This example uses only exported contract APIs and fictional, temporary data.
// It is a contributor fixture, not an adapter registration or plugin loader.
func ExampleRunConformance_adapterGuide() {
	dir, err := os.MkdirTemp("", "commandem-adapter-guide-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	fixture, err := adapterGuideFixture(dir)
	if err != nil {
		panic(err)
	}
	report := collabsync.RunConformance(context.Background(), fixture)
	fmt.Println("checks passed:", report.Passed())
	for _, gap := range report.Open {
		fmt.Println("uncertified:", gap.Name)
	}
	// Output:
	// checks passed: true
	// uncertified: live_provider_round_trip
}

// The clock advances leases and backoff without sleeping or using wall time.
type adapterGuideClock struct{ now time.Time }

func (c *adapterGuideClock) Now() time.Time          { return c.now }
func (c *adapterGuideClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func adapterGuideFixture(dir string) (collabsync.ConformanceFixture, error) {
	clock := &adapterGuideClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	root := filepath.Join(dir, "markdown")
	driver, err := collabsync.NewLocalMarkdownConformanceDriver(root)
	if err != nil {
		return collabsync.ConformanceFixture{}, err
	}
	connection := collabsync.ConnectionRef{
		Provider: collabsync.LocalMarkdownProvider, Account: "local", Profile: "example",
	}
	binding := collabsync.Binding{
		ID: "binding-example", Connection: connection,
		LocalProjectID: "project-example", RemoteContainer: root,
		Direction: collabsync.DirectionBoth, Authority: collabsync.AuthorityLocalPrimary,
		Mapping: collabsync.LocalMarkdownMapping(),
	}
	target := collabsync.TargetRef{
		Kind: collabsync.TargetProject, ProjectID: binding.LocalProjectID, ObjectID: binding.LocalProjectID,
	}
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "example-author"}
	thread := collabsync.CommentThread{
		ID: "thread-example", Target: target, Visibility: collabsync.VisibilityProject,
	}
	comment := collabsync.CommentEntry{
		ID: "comment-example", ThreadID: thread.ID, Revision: "comment-r1",
		Body: "Fictional review criteria.", Author: author, CreatedAt: clock.Now(),
		Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
	}
	note := func(revision, parent, body string) collabsync.CanonicalChange {
		document := collabsync.NoteDocument{
			ID: "note-example", Target: target, Title: "Fictional note",
			CurrentRevision: revision, Visibility: collabsync.VisibilityProject,
			CreatedBy: author, CreatedAt: clock.Now(),
		}
		hash := sha256.Sum256([]byte(body))
		record := collabsync.NoteRevision{
			ID: revision, DocumentID: document.ID, ParentRevision: parent,
			Body: body, BodyHash: "sha256:" + hex.EncodeToString(hash[:]),
			Author: author, CreatedAt: clock.Now(),
			Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
		}
		return collabsync.CanonicalChange{NoteDocument: &document, NoteRevision: &record}
	}
	return collabsync.ConformanceFixture{
		Name:   "adapter-guide-local-reference",
		Store:  collabsync.NewOperationsStore(filepath.Join(dir, "operations.json"), clock),
		Native: collabsync.NewNativeStore(filepath.Join(dir, "native.json")), Clock: clock,
		Adapter: driver, Binding: binding, Capabilities: collabsync.LocalMarkdownCapabilities(),
		// Files have no provider credential. The Profile is still bound exactly.
		Credential: collabsync.CredentialReference{Profile: connection.Profile},
		Comment:    collabsync.CanonicalChange{Thread: &thread, Comment: &comment},
		NoteBase:   note("note-r1", "", "base"),
		NoteLocal:  note("note-r2-local", "note-r1", "local edit"),
		NoteRemote: note("note-r2-remote", "note-r1", "remote edit"),
	}, nil
}
