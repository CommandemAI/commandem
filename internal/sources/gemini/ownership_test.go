package gemini

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckOwnershipAttribution(t *testing.T) {
	for _, state := range []string{"own", "foreign", "missing", "empty-id", "malformed", "wrong-id", "blank-cwd", "relative-cwd", "duplicate-own", "malformed-before-foreign", "alias", "tmp-mapping", "conflicting-mapping", "json-transcript"} {
		t.Run(state, func(t *testing.T) {
			root := t.TempDir()
			home, mine, other := filepath.Join(root, "selected"), filepath.Join(root, "mine"), filepath.Join(root, "other")
			for _, p := range []string{mine, other} {
				if err := os.MkdirAll(p, 0700); err != nil {
					t.Fatal(err)
				}
			}
			const id = "owned-id"
			mapping := func(base, key, cwd string) {
				t.Helper()
				p := filepath.Join(home, ".gemini", base, key, ".project_root")
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(cwd), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write := func(key, recordID, cwd, ext string) string {
				t.Helper()
				mapping("history", key, cwd)
				p := filepath.Join(home, ".gemini", "tmp", key, "chats", "session-fixture."+ext)
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(map[string]string{"sessionId": recordID})
				if err := os.WriteFile(p, append(data, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
				return p
			}
			want, lookupID, owner := OwnershipUnknown, id, ""
			switch state {
			case "own":
				write("a", id, mine, "jsonl")
				want, owner = OwnershipAllowed, mine
			case "foreign":
				write("a", id, other, "jsonl")
				want, owner = OwnershipForeign, other
			case "missing":
				want = OwnershipMissing
			case "empty-id":
				lookupID = ""
			case "wrong-id":
				write("a", "different-id", other, "jsonl")
				want = OwnershipMissing
			case "blank-cwd":
				write("a", id, "", "jsonl")
			case "relative-cwd":
				write("a", id, "relative/project", "jsonl")
			case "malformed":
				p := write("a", id, other, "jsonl")
				if err := os.WriteFile(p, []byte("{bad\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "duplicate-own":
				write("a", id, other, "jsonl")
				write("z", id, mine, "jsonl")
				want, owner = OwnershipAllowed, mine
			case "malformed-before-foreign":
				p := write("a", id, other, "jsonl")
				if err := os.WriteFile(p, []byte("{bad\n"), 0600); err != nil {
					t.Fatal(err)
				}
				write("z", id, other, "jsonl")
				want, owner = OwnershipForeign, other
			case "alias":
				alias := filepath.Join(root, "alias")
				if err := os.Symlink(mine, alias); err != nil {
					t.Fatal(err)
				}
				write("a", id, alias, "jsonl")
				want, owner = OwnershipAllowed, alias
			case "tmp-mapping":
				write("a", id, other, "jsonl")
				if err := os.Remove(filepath.Join(home, ".gemini", "history", "a", ".project_root")); err != nil {
					t.Fatal(err)
				}
				mapping("tmp", "a", other)
				want, owner = OwnershipForeign, other
			case "conflicting-mapping":
				write("a", id, other, "jsonl")
				mapping("tmp", "a", mine)
			case "json-transcript":
				write("a", id, other, "json")
				want, owner = OwnershipForeign, other
			}
			got, dir := CheckOwnership(home, []string{mine}, lookupID)
			if got != want || dir != owner {
				t.Fatalf("got %s owner=%q; want %s owner=%q", got, dir, want, owner)
			}
		})
	}
}
