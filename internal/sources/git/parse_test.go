package git

import (
	"testing"
)

// TestParseStatus covers the happy path of the porcelain v2 --branch parse now
// that it's a pure function (it was previously only reachable by spawning git).
func TestParseStatus(t *testing.T) {
	out := "# branch.oid abc123\n" +
		"# branch.head feature/x\n" +
		"# branch.upstream origin/feature/x\n" +
		"# branch.ab +2 -3\n" +
		"1 .M N... 100644 100644 100644 aaa bbb file.go\n" +
		"? untracked.txt\n"
	gs := ParseStatus([]byte(out))
	if gs.Branch != "feature/x" {
		t.Errorf("Branch = %q, want feature/x", gs.Branch)
	}
	if gs.Ahead != 2 || gs.Behind != 3 {
		t.Errorf("Ahead/Behind = %d/%d, want 2/3", gs.Ahead, gs.Behind)
	}
	if !gs.Dirty || gs.DirtyFileCount != 2 {
		t.Errorf("Dirty/Count = %v/%d, want true/2", gs.Dirty, gs.DirtyFileCount)
	}
}

func TestParseStatusClean(t *testing.T) {
	out := "# branch.head main\n# branch.ab +0 -0\n"
	gs := ParseStatus([]byte(out))
	if gs.Branch != "main" {
		t.Errorf("Branch = %q, want main", gs.Branch)
	}
	if gs.Dirty || gs.DirtyFileCount != 0 {
		t.Errorf("expected clean, got Dirty=%v Count=%d", gs.Dirty, gs.DirtyFileCount)
	}
}

// FuzzParseStatus asserts the parser is total: arbitrary bytes (truncated,
// garbage, partial-header, embedded NULs) never panic, and the dirty flag stays
// consistent with the dirty-file count. Run the real fuzzer with:
//
//	go test ./internal/sources/git -run x -fuzz FuzzParseStatus
func FuzzParseStatus(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("\n"))
	f.Add([]byte("# branch.head main\n# branch.ab +1 -2\n? a.txt\n"))
	f.Add([]byte("# branch.ab not numbers here\n"))
	f.Add([]byte("# branch.ab +9\n"))                       // only one field
	f.Add([]byte("# branch.head \n"))                       // empty branch
	f.Add([]byte("1 M\n2 R\n? x\n\n# branch.head x"))       // mixed + blank
	f.Add([]byte("# branch.ab +99999999999999999999 -1\n")) // overflow magnitude
	f.Add([]byte("\x00\xff\x00garbage\nmore\x00"))          // binary noise
	f.Fuzz(func(t *testing.T, in []byte) {
		gs := ParseStatus(in)
		if gs.DirtyFileCount < 0 {
			t.Fatalf("negative dirty count %d", gs.DirtyFileCount)
		}
		if (gs.DirtyFileCount > 0) != gs.Dirty {
			t.Fatalf("Dirty=%v but DirtyFileCount=%d (must agree)", gs.Dirty, gs.DirtyFileCount)
		}
	})
}
