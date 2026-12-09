package floor

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestWrapRefusesNilAndLifted(t *testing.T) {
	var nilFloor *Floor
	if _, _, err := nilFloor.Wrap("true", nil); !errors.Is(err, ErrNoFloor) {
		t.Fatalf("nil floor: err = %v, want ErrNoFloor", err)
	}
	if _, _, err := (&Floor{Lifted: true}).Wrap("true", nil); !errors.Is(err, ErrNoFloor) {
		t.Fatalf("lifted floor: err = %v, want ErrNoFloor", err)
	}
}

func TestEnvPinsTempAndProxy(t *testing.T) {
	f := &Floor{Temp: "/scratch", Network: NetworkPin{ProxyAddr: "127.0.0.1:9", ProxyCred: "c"}}
	env := f.Env()
	if !slices.Contains(env, "TMPDIR=/scratch") || !slices.Contains(env, "HTTPS_PROXY=http://commandem:c@127.0.0.1:9") {
		t.Fatalf("env missing pins: %v", env)
	}
	if (*Floor)(nil).Env() != nil {
		t.Fatal("nil floor must pin nothing")
	}
}

func TestDisclosureNeverOverclaims(t *testing.T) {
	if got := (*Floor)(nil).Disclosure("grok")[0]; !strings.HasPrefix(got, "sandbox: none") {
		t.Fatalf("nil floor disclosure = %q", got)
	}
	if got := (&Floor{Lifted: true, Setting: SandboxSetting{Source: "policy.toml"}}).Disclosure("grok")[0]; got != "sandbox: OFF (owner setting policy.toml)" {
		t.Fatalf("lifted disclosure = %q", got)
	}
	got := (&Floor{Roots: []string{"/a"}}).Disclosure("grok")[0]
	for _, want := range []string{"seatbelt (Commandem), grok native sandbox off", "mode: ask", "writes: 1 root", "network: off"} {
		if !strings.Contains(got, want) {
			t.Errorf("disclosure %q missing %q", got, want)
		}
	}
}

func TestPrepareRequiresAudit(t *testing.T) {
	_, f, _, err := Prepare(context.Background(), Input{Engine: "grok", WorkingDir: t.TempDir()})
	if err == nil || f != nil {
		t.Fatalf("Prepare without Audit = (%v, %v), want refusal", f, err)
	}
}
