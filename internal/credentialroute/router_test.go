package credentialroute

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectGrantPrecedesReaderAndRevokeBlocksUse(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	work := t.TempDir()
	calls := 0
	secret := "fixture-value-not-for-output"
	s := Store{Root: root, Read: func(context.Context, string) (string, error) { calls++; return secret, nil }}
	if err := s.Add("fixture", "keychain:item"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check(context.Background(), "fixture", "P", work); err == nil || calls != 0 {
		t.Fatal("ungranted read reached backend")
	}
	if err := s.Grant("fixture", "P", work, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.Check(context.Background(), "fixture", "P", work)
	if err != nil || got.Status != "resolved" || calls != 1 {
		t.Fatalf("granted: %+v %v", got, err)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), secret) {
		t.Fatal("value in access result")
	}
	if _, err := s.Check(context.Background(), "fixture", "P", t.TempDir()); err == nil || calls != 1 {
		t.Fatal("changed root inherited grant")
	}
	if err := s.Grant("fixture", "P", work, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check(context.Background(), "fixture", "P", work); err == nil || calls != 1 {
		t.Fatal("revoked read reached backend")
	}
	receipts, err := os.ReadDir(filepath.Join(root, "access"))
	if err != nil || len(receipts) != 4 {
		t.Fatalf("access receipts %d %v", len(receipts), err)
	}
	for _, entry := range receipts {
		b, err := os.ReadFile(filepath.Join(root, "access", entry.Name()))
		if err != nil || strings.Contains(string(b), secret) {
			t.Fatal("value escaped in receipt")
		}
	}
}
func TestReaderErrorsAndMalformedReferencesNeverEscapeValues(t *testing.T) {
	s := Store{Root: filepath.Join(t.TempDir(), "state"), Read: func(context.Context, string) (string, error) { return "fixture-private", errors.New("fixture-private") }}
	for _, ref := range []string{"raw-secret", "op://vault/item/password?token=value", "bitwarden:--help", "keychain:-w", "keychain:item\nvalue"} {
		if err := s.Add("fixture", ref); err == nil {
			t.Fatalf("invalid reference accepted: %q", ref)
		}
	}
	if err := s.Add("fixture", "op://vault/item/password"); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := s.Grant("fixture", "P", work, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.Check(context.Background(), "fixture", "P", work)
	b, _ := json.Marshal(got)
	if err == nil || strings.Contains(err.Error(), "fixture-private") || strings.Contains(string(b), "fixture-private") {
		t.Fatal("reader diagnostic/value escaped")
	}
}
