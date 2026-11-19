package privacygate

import (
	"github.com/CommandemAI/commandem/internal/privacy"
	"testing"
)

func TestOverrideLegacyDiskCacheCannotBecomeClassOnly(t *testing.T) {
	policy := privacy.ProjectPolicy{Classification: privacy.ClassificationRestricted}
	dir := writeManifest(t, "[privacy]\nclassification = \"restricted\"\n")
	key := workspaceCacheKey(dir, policy)
	workspaceMemo.Delete(key)
	t.Cleanup(func() { workspaceMemo.Delete(key) })
	// Source-less true is the actual old cache encoding. The synthetic byte
	// counter is a witness that Decide consumed this cache, not a fresh scan.
	writeWorkspaceCache(key, privacy.ScanResult{SchemaVersion: 1, RestrictedContext: true, BytesScanned: 123456})
	_, supported := workspaceCacheOpenFlags()
	if !supported {
		t.Skip("derived disk cache intentionally unavailable on this platform; authoritative scan remains active")
	}
	got, err := Decide(Request{WorkingDir: dir, Provider: "local", OpaqueWorkspace: true})
	if err != nil || got.Scan.BytesScanned != 123456 || !got.Scan.RestrictedContext {
		t.Fatalf("CONTROL_INVALID legacy cache not delivered: %+v %v", got.Scan, err)
	}
	if origin := scanOrigin(t, got.Scan); origin != 12 {
		t.Fatalf("legacy cache lost unknown origin: %v", origin)
	}
	assessment, err := privacy.AssessOverride(policy, privacy.StatusUnknown, got.Scan, privacy.ModeStandard)
	if err != nil || assessment.DeniedBy&privacy.DenyRestrictedContext == 0 || assessment.Selected(privacy.OverrideSelection{ClassifiedPosture: true}) {
		t.Fatalf("legacy cache acquired classified override eligibility: %+v %v", assessment, err)
	}
}
