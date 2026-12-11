//go:build !windows

package agents

import (
	"os"
	"testing"
)

func TestOwnedByCurrentUser(t *testing.T) {
	info, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !ownedByCurrentUser(info) {
		t.Fatal("a directory this user just created must count as owned")
	}
}
