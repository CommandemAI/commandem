//go:build darwin || linux

package chatarchiveauthority

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedConstructorNamespaceContract(t *testing.T) {
	f := makeFixture(t)
	leaf := "chat-archive-host-policy-v2-" + strings.Repeat("a", 64)
	for _, namespace := range []string{"", statePurpose, "chat-archive-host-policy-v1-" + strings.Repeat("a", 64), "/" + leaf, leaf + "/nested", "../" + leaf, "chat-archive-host-policy-v2-" + strings.Repeat("A", 64), "chat-archive-host-policy-v2-" + strings.Repeat("a", 63)} {
		if r, err := NewScoped(Config{TrustedStateParent: f.support, TrustedPrivacy: f.reader.trustedPrivacy}, namespace); err == nil || r != nil {
			t.Fatalf("invalid namespace accepted: %q", namespace)
		}
	}
	r, err := NewScoped(Config{TrustedStateParent: f.support, TrustedPrivacy: f.reader.trustedPrivacy}, leaf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(f.support, leaf)); !os.IsNotExist(err) {
		t.Fatal("constructor created namespace")
	}
	scope, err := r.resolve(context.Background(), f.request)
	if err != nil || scope.PolicyVersion != policyVersion+":"+leaf {
		t.Fatal("explicit context not in scope", err)
	}
	generic, err := f.reader.resolve(context.Background(), f.request)
	if err != nil || generic.PolicyVersion != policyVersion {
		t.Fatal("generic policy version changed", err)
	}
	p, err := f.reader.ReadPage(context.Background(), f.request)
	if err != nil || p.OlderCursor == "" {
		t.Fatal("generic healthy failed", err)
	}
	if _, err = os.Stat(filepath.Join(f.support, statePurpose, "cursor-key-v1")); err != nil {
		t.Fatal("generic state path changed", err)
	}
	f.request.Cursor = p.OlderCursor
	p, err = r.ReadPage(context.Background(), f.request)
	if err == nil || len(p.Messages) != 0 || p.OlderCursor != "" {
		t.Fatal("generic cursor accepted by scoped reader")
	}
}
