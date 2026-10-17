package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckOwnershipAttribution(t *testing.T) {
	for _, state := range []string{"own", "foreign", "missing", "empty-id", "malformed", "filename-only", "blank-cwd", "relative-cwd", "duplicate-own", "malformed-before-foreign", "alias"} {
		t.Run(state, func(t *testing.T) {
			root := t.TempDir()
			home, mine, other := filepath.Join(root, "selected"), filepath.Join(root, "mine"), filepath.Join(root, "other")
			for _, p := range []string{mine, other} {
				if err := os.MkdirAll(p, 0700); err != nil {
					t.Fatal(err)
				}
			}
			const id = "owned-id"
			write := func(key, recordID, cwd string) string {
				t.Helper()
				p := filepath.Join(home, "sessions", key, "rollout-"+id+".jsonl")
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": recordID, "cwd": cwd}})
				if err := os.WriteFile(p, append(data, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
				return p
			}
			want := OwnershipUnknown
			lookupID, owner := id, ""
			switch state {
			case "own":
				write("a", id, mine)
				want, owner = OwnershipAllowed, mine
			case "foreign":
				write("a", id, other)
				want, owner = OwnershipForeign, other
			case "missing":
				want = OwnershipMissing
			case "empty-id":
				lookupID = ""
			case "filename-only":
				write("a", "other-id", other)
			case "blank-cwd":
				write("a", id, "")
			case "relative-cwd":
				write("a", id, "relative/project")
			case "malformed":
				p := write("a", id, other)
				if err := os.WriteFile(p, []byte("{bad\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "duplicate-own":
				write("a", id, other)
				write("z", id, mine)
				want, owner = OwnershipAllowed, mine
			case "malformed-before-foreign":
				p := write("a", id, other)
				if err := os.WriteFile(p, []byte("{bad\n"), 0600); err != nil {
					t.Fatal(err)
				}
				write("z", id, other)
				want, owner = OwnershipForeign, other
			case "alias":
				alias := filepath.Join(root, "alias")
				if err := os.Symlink(mine, alias); err != nil {
					t.Fatal(err)
				}
				write("a", id, alias)
				want, owner = OwnershipAllowed, alias
			}
			got, dir := CheckOwnership(home, []string{mine}, lookupID)
			if got != want || dir != owner {
				t.Fatalf("got %s owner=%q; want %s owner=%q", got, dir, want, owner)
			}
		})
	}
}
