package squadron

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSquadronMutationsRequireWorkingLock(t *testing.T) {
	st := OpenAt(t.TempDir())
	board := New("Locked fixture", "fixture", t0)
	path := filepath.Join(st.Dir(), board.ID+".json")
	if err := os.Mkdir(path+".lck", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := st.Create(board); err == nil {
		t.Error("created a record without acquiring its lock")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("lock failure created a record: stat error %v", err)
	}

	prior := []byte(`{"schema_version":5,"id":"` + board.ID + `","title":"fixture","handle":"fixture","members":[]}`)
	if err := os.WriteFile(path, prior, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(board.ID, func(s *Squadron) error {
		t.Error("lock failure ran the mutation callback")
		s.Title = "changed"
		return nil
	}); err == nil {
		t.Error("updated the record without acquiring its lock")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(prior, after) {
		t.Errorf("lock failure changed record bytes: %s, %v", after, err)
	}
}
