package checks

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzLoadStoreAt drives the check_state.json read-and-USE path. check_state.json
// is loaded by the KeepAlive daemon at startup, so a panic here crash-loops the
// daemon -- the exact failure the quarantine policy exists to prevent. The decode
// is json.Unmarshal (panic-safe) and invalid JSON is quarantined; the risk is
// VALID JSON that decodes to a hostile shape (e.g. a null report), then panics in
// post-decode use. So this loads arbitrary bytes and then exercises Get + Save
// (Save deep-copies every *Report), asserting none of it panics.
//
//	go test ./internal/checks -run x -fuzz FuzzLoadStoreAt
func FuzzLoadStoreAt(f *testing.F) {
	dir, err := os.MkdirTemp("", "checksfuzz")
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "check_state.json")

	f.Add([]byte(""))
	f.Add([]byte("{}"))
	f.Add([]byte("not json"))
	f.Add([]byte(`{"schema_version":1,"reports":{}}`))
	f.Add([]byte(`{"reports":{"proj":{"results":[{"name":"build","ok":true}]}}}`))
	f.Add([]byte(`{"reports":{"proj":null}}`))             // null report -> nil *Report
	f.Add([]byte(`{"reports":{"a":null,"b":{}}}`))         // mixed
	f.Add([]byte(`{"schema_version":99999,"reports":{}}`)) // future schema

	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Skip()
		}
		defer os.Remove(path + ".corrupt")

		s, err := LoadStoreAt(path)
		if err != nil {
			t.Fatalf("LoadStoreAt errored on a readable file: %v", err)
		}
		if s == nil {
			t.Fatal("nil store with nil error")
		}
		_ = s.Get("proj")
		// Save deep-copies every stored *Report -- a nil entry would panic here.
		_ = s.Save()
	})
}
