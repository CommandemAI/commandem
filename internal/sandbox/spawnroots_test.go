package sandbox

import (
	"context"
	"testing"
)

func TestApprovedSpawnRootsRequiresExplicitContextAndCopies(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "/env/would-be-root")
	if roots, ok := ApprovedSpawnRoots(ctx); ok || len(roots) != 0 {
		t.Fatalf("ambient roots were treated as approved: %v", roots)
	}
	input := []string{"/owner/root"}
	scoped := WithApprovedSpawnRoots(ctx, input)
	input[0] = "/changed/input"
	got, ok := ApprovedSpawnRoots(scoped)
	if !ok || len(got) != 1 || got[0] != "/owner/root" {
		t.Fatalf("explicit context lost its owner decision: %v, %t", got, ok)
	}
	got[0] = "/changed/output"
	if gotAgain, ok := ApprovedSpawnRoots(scoped); !ok || gotAgain[0] != "/owner/root" {
		t.Fatalf("caller mutated the recorded roots: %v, %t", gotAgain, ok)
	}
	if roots, ok := ApprovedSpawnRoots(WithApprovedSpawnRoots(ctx, nil)); !ok || len(roots) != 0 {
		t.Fatalf("explicit empty approval lost: %v, %t", roots, ok)
	}
}
