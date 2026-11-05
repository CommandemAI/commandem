package tokens

import "testing"

func TestArchiveAttributionRefusesAmbiguousRepositoryOwner(t *testing.T) {
	f := newArchiveFixture(t)
	// Two actual base registrations point at the same repository. A lane's
	// common git directory cannot distinguish them, regardless of list order.
	projects := append(f.projects, ArchiveProject{Name: "Other", WorkingDir: f.alpha})
	for _, ps := range [][]ArchiveProject{projects, {projects[3], projects[2], projects[1], projects[0]}} {
		got := newAttrResolver(ps).resolve(f.lane)
		if got.Project != "" || got.Reason == "" {
			t.Errorf("ambiguous common repository picked an owner: %+v", got)
		}
	}
}

func TestReceiptOwnersUseRecordedDirectoryRatherThanNameGuess(t *testing.T) {
	f := newArchiveFixture(t)
	f.projects = append(f.projects, ArchiveProject{Name: "Unrelated-lane", WorkingDir: f.lane, Tags: []string{"agent-worktree"}})
	got := ReceiptProjectOwners(f.projects)
	for _, name := range []string{"Alpha", "Alpha-lane", "Unrelated-lane"} {
		if got[name].Project != "Alpha" {
			t.Errorf("%s owner = %+v", name, got[name])
		}
	}
	if got["Beta"].Project != "Beta" {
		t.Errorf("distinct repository lost identity: %+v", got["Beta"])
	}
	f.projects = append(f.projects, ArchiveProject{Name: "Other", WorkingDir: f.alpha})
	got = ReceiptProjectOwners(f.projects)
	if got["Alpha-lane"].Project != "" || !got["Alpha-lane"].Ambiguous {
		t.Errorf("ambiguous receipt owner must be counted: %+v", got["Alpha-lane"])
	}
}
