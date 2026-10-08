package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfiguredObsidianFactoryRejectsIncompatibleDurableEvidence(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*CapabilityBinding, *SavedLocalMarkdownCommentRequest)
	}{
		{"unknown provider", func(b *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			savedCommentRewriteContract615(t, b, r, func(c *Binding) { c.Connection.Provider = "future_vault_provider" })
		}},
		{"directory provider with vault evidence", func(b *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			savedCommentRewriteContract615(t, b, r, func(c *Binding) { c.Connection.Provider = LocalMarkdownProvider })
		}},
		{"directory mapping with vault provider", func(b *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			savedCommentRewriteContract615(t, b, r, func(c *Binding) { c.Mapping = LocalMarkdownMapping() })
		}},
		{"directory capability evidence", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.CapabilityRevision = LocalMarkdownEvidenceRevision
		}},
		{"wrong namespace", func(b *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			savedCommentRewriteContract615(t, b, r, func(c *Binding) { c.RemoteContainer = filepath.Join(filepath.Dir(c.RemoteContainer), "ordinary-notes") })
		}},
		{"unclean namespace", func(b *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			savedCommentRewriteContract615(t, b, r, func(c *Binding) { c.RemoteContainer += "/../Commandem" })
		}},
		{"runtime account disagreement", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.Account = "other-account" }},
		{"runtime direction disagreement", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.PullEnabled = true }},
		{"credential override", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.Credential.Reference = "FIXTURE_CREDENTIAL_REF"
		}},
		{"unsupported contract member", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.Contract = append(append([]byte{}, bytes.TrimSpace(b.Contract)[:len(bytes.TrimSpace(b.Contract))-1]...), []byte(`,"future_vault_authorization":"CANARY_610"}`)...)
			b.ContractDigest = rawDigest(b.Contract)
		}},
		{"duplicate contract member", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.Contract = append(append([]byte{}, bytes.TrimSpace(b.Contract)[:len(bytes.TrimSpace(b.Contract))-1]...), []byte(`,"direction":"push"}`)...)
			b.ContractDigest = rawDigest(b.Contract)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			vault, store, _, _, binding, request := durableVaultSetupFixture(t)
			test.change(&binding, &request)
			before := savedCommentTree615(t, vault)
			bytesBefore := BindingSetupReadStoreBytes(t, store)
			if _, err := NewConfiguredMarkdownAdapter(binding); err == nil || strings.Contains(err.Error(), "CANARY_610") {
				t.Fatal("unsupported authorization evidence was accepted or echoed", err)
			}
			savedCommentAssertTree615(t, vault, before)
			if !bytes.Equal(bytesBefore, BindingSetupReadStoreBytes(t, store)) {
				t.Fatal("factory mutated durable state")
			}
		})
	}
}

func TestConfiguredObsidianFactoryRechecksRealVaultBeforeMutation(t *testing.T) {
	for _, name := range []string{"missing config", "symlink config", "symlink namespace", "moved vault", "changed canonical root"} {
		t.Run(name, func(t *testing.T) {
			vault, store, _, _, binding, request := durableVaultSetupFixture(t)
			plan, err := InspectSavedLocalMarkdownCommentDelivery(store, request)
			if err != nil {
				t.Fatal(err)
			}
			adapter, err := NewConfiguredMarkdownAdapter(binding)
			if err != nil {
				t.Fatal(err)
			}
			root := vault
			switch name {
			case "missing config", "symlink config":
				if err := os.Rename(filepath.Join(vault, ".obsidian"), filepath.Join(vault, "config-held")); err != nil {
					t.Fatal(err)
				}
				if name == "symlink config" {
					if err := os.Symlink(filepath.Join(vault, "config-held"), filepath.Join(vault, ".obsidian")); err != nil {
						t.Fatal(err)
					}
				}
			case "symlink namespace":
				if err := os.Symlink(t.TempDir(), binding.RemoteContainer); err != nil {
					t.Fatal(err)
				}
			case "moved vault":
				root = filepath.Join(t.TempDir(), "held-vault")
				if err := os.Rename(vault, root); err != nil {
					t.Fatal(err)
				}
			case "changed canonical root":
				root = filepath.Join(t.TempDir(), "held-vault")
				if err := os.Rename(vault, root); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(root, vault); err != nil {
					t.Fatal(err)
				}
			}
			before := savedCommentTree615(t, root)
			if _, err := NewConfiguredMarkdownAdapter(binding); err == nil {
				t.Fatal("reopened factory accepted damaged vault evidence")
			}
			payload, err := json.Marshal(plan.Inspection.Preview)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := adapter.PushCapability(context.Background(), CapabilityPushRequest{Binding: binding, IdempotencyKey: "exact-vault-control", PreviewDigest: plan.Inspection.Preview.Digest, ReviewDigest: plan.Inspection.Review.Digest, Payload: payload}); err == nil {
				t.Fatal("existing adapter skipped the vault recheck before write")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
}

func TestConfiguredObsidianProviderCannotFallBackToLegacyDirectory(t *testing.T) {
	vault, store, _, _, binding, request := durableVaultSetupFixture(t)
	plan, err := InspectSavedLocalMarkdownCommentDelivery(store, request)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(plan.Inspection.Preview)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := NewLocalMarkdownAdapter(binding.RemoteContainer)
	if err != nil {
		t.Fatal(err)
	}
	before := savedCommentTree615(t, vault)
	if _, err := legacy.Describe(context.Background(), plan.Inspection.Preview.Connection); err == nil {
		t.Fatal("legacy directory discovery accepted the configured vault provider")
	}
	if _, err := legacy.PushCapability(context.Background(), CapabilityPushRequest{Binding: binding, IdempotencyKey: "no-directory-fallback", PreviewDigest: plan.Inspection.Preview.Digest, ReviewDigest: plan.Inspection.Review.Digest, Payload: payload}); err == nil {
		t.Fatal("legacy directory write silently dropped the vault precondition")
	}
	savedCommentAssertTree615(t, vault, before)
	caps := ObsidianVaultFilesCapabilities()
	for _, resource := range caps.Resources {
		if resource.Features[FeatureWatchers].Support != SupportUnsupported || resource.Features[FeatureWatchers].Reason == "" {
			t.Fatal("configured vault advertised unimplemented automatic watching")
		}
	}
	// The unchanged selector in older watch managers requires local_markdown;
	// a configured vault cannot satisfy that guard even when pull is enabled.
	if binding.Provider == LocalMarkdownProvider {
		t.Fatal("new provider would be selected by the legacy watcher")
	}
}

func TestConfiguredObsidianSurfaceProjectsExactProviderWithoutWatcherClaim(t *testing.T) {
	_, store, clock, _, binding, _ := durableVaultSetupFixture(t)
	state := savedCommentDeliveryState615(t, store)
	snapshot, err := CollaborationSurfaceFromState(state, clock.Now())
	if err != nil || len(snapshot.Bindings) != 1 || snapshot.Bindings[0].Binding.ID != binding.ID || snapshot.Bindings[0].Binding.Connection.Provider != ObsidianVaultFilesProvider || snapshot.Bindings[0].Binding.Mapping.Version != ObsidianVaultFilesEvidenceRevision {
		t.Fatal("provider-neutral read model lost the explicit configured vault", err)
	}
	if len(snapshot.Health) != 1 || snapshot.Health[0].WatcherState != "" || snapshot.Health[0].WatcherFailureCode != "" {
		t.Fatal("configured provider acquired a watcher health claim")
	}
}

func TestConfiguredObsidianPassesReusableConformanceThroughValidatedConstructor(t *testing.T) {
	fixture := localMarkdownConformanceFixture(t)
	vault := obsidianFixture(t)
	inspection, err := InspectObsidianVault(vault)
	if err != nil {
		t.Fatal(err)
	}
	fixture.Name = "configured-obsidian-vault-files"
	fixture.Binding.Connection.Provider = ObsidianVaultFilesProvider
	fixture.Binding.RemoteContainer = inspection.ManagedDirectory
	fixture.Binding.Mapping = ObsidianVaultFilesMapping()
	fixture.Capabilities = ObsidianVaultFilesCapabilities()
	binding, err := capabilityBindingFromRuntime(RuntimeBinding{Binding: fixture.Binding, Credential: fixture.Credential, CapabilityRevision: fixture.Capabilities.EvidenceRevision})
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewConfiguredMarkdownAdapter(binding)
	if err != nil {
		t.Fatal(err)
	}
	fixture.Adapter = &LocalMarkdownConformanceDriver{adapter: adapter}
	before := obsidianUnrelatedBytes(t, vault)
	report := RunConformance(context.Background(), fixture)
	if !report.Passed() || report.Provider != ObsidianVaultFilesProvider || len(report.Checks) != 13 || len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" {
		t.Fatalf("configured vault conformance failed or overclaimed: %+v", report)
	}
	assertObsidianUnrelatedBytes(t, vault, before)
	if !reflect.DeepEqual(fixture.Capabilities, ObsidianVaultFilesCapabilities()) {
		t.Fatal("conformance changed advertised capabilities")
	}
}
