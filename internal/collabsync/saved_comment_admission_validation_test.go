package collabsync

import (
	"context"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/privacy"
	"strings"
	"testing"
)

func admissionClone615[T any](t *testing.T, value T) T {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var copy T
	if err = json.Unmarshal(raw, &copy); err != nil {
		t.Fatal(err)
	}
	return copy
}
func admissionErrorText615(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
func admissionUnchanged615(t *testing.T, before []byte, value any) {
	t.Helper()
	after, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("admission mutated captured request or plan")
	}
}

func TestSavedCommentAdmissionRequestWrapperParity615(t *testing.T) {
	_, base := savedCommentFixture615(t)
	cases := []struct {
		name   string
		mutate func(*SavedLocalMarkdownCommentRequest)
		want   string
	}{
		{"valid", func(*SavedLocalMarkdownCommentRequest) {}, ""},
		{"utf8-before-mode", func(r *SavedLocalMarkdownCommentRequest) {
			r.BindingID = string([]byte{0xff})
			r.PrivacyMode = privacy.Mode("not-a-mode")
			r.SchemaVersion = 999
		}, "saved Local Markdown Comment preview request contains invalid UTF-8"},
		{"mode-before-schema", func(r *SavedLocalMarkdownCommentRequest) {
			r.PrivacyMode = privacy.Mode("not-a-mode")
			r.SchemaVersion = 999
		}, "saved Local Markdown Comment preview privacy mode is invalid"},
		{"incognito-before-schema", func(r *SavedLocalMarkdownCommentRequest) {
			r.PrivacyMode = privacy.ModeIncognito
			r.SchemaVersion = 999
		}, "Incognito refuses saved Local Markdown Comment preview before persistent state is read"},
		{"schema-before-binding", func(r *SavedLocalMarkdownCommentRequest) { r.SchemaVersion = 999; r.BindingID = "" }, "unsupported saved Local Markdown Comment preview request schema"},
		{"binding-before-source", func(r *SavedLocalMarkdownCommentRequest) { r.BindingID = ""; r.Source.ParentID = "synthetic-parent" }, "saved Local Markdown Comment preview requires exact binding identity and stored contract digest"},
		{"source", func(r *SavedLocalMarkdownCommentRequest) { r.Source.ParentID = "parent" }, "saved Local Markdown Comment preview requires a valid local top-level non-tombstone Comment create"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			request := admissionClone615(t, base)
			c.mutate(&request)
			// Invalid UTF-8 is deliberately lossy under JSON marshaling, so equality
			// before/after is a nonmutation check, not a raw-original-byte assertion.
			before, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			beforeBindingID := request.BindingID
			actual := ValidateSavedLocalMarkdownCommentRequest(request)
			_, existing := validateSavedLocalMarkdownCommentRequest(request)
			if admissionErrorText615(actual) != c.want || admissionErrorText615(existing) != c.want {
				t.Fatalf("exact delegated rule: wrapper=%v existing=%v want=%q", actual, existing, c.want)
			}
			admissionUnchanged615(t, before, request)
			if request.BindingID != beforeBindingID {
				t.Fatal("admission mutated exact invalid UTF-8 binding bytes")
			}
		})
	}
}

func TestSavedCommentAdmissionDeliveryApprovalPrefix615(t *testing.T) {
	root, _, _, _, _, base := savedCommentDeliveryFixture615(t)
	tree := savedCommentTree615(t, root)
	if err := validateSavedLocalMarkdownCommentDeliveryPlan(base); err != nil {
		t.Fatal("INVALID_MATCHING_FIXTURE_615: full base plan invalid", err)
	}
	other := "sha256:" + strings.Repeat("0", 64)
	if other == base.Digest {
		other = "sha256:" + strings.Repeat("1", 64)
	}
	if !validProofDigest(other) || other == base.Digest {
		t.Fatal("invalid differing valid-shaped approval control")
	}
	cases := []struct {
		name           string
		plan           SavedLocalMarkdownCommentDeliveryPlan
		approval, want string
	}{
		{"valid-captured-plan", base, base.Digest, ""},
		{"grammar-before-schema", SavedLocalMarkdownCommentDeliveryPlan{}, "not-a-proof", "saved Local Markdown Comment delivery requires an explicit delivery approval digest"},
		{"schema-before-equality", SavedLocalMarkdownCommentDeliveryPlan{}, other, "unsupported saved Local Markdown Comment delivery plan"},
		{"complete-plan-different-valid-shaped-approval", base, other, "saved Local Markdown Comment delivery approval does not match the complete delivery plan"},
	}
	incognito := admissionClone615(t, base)
	incognito.Inspection.Request.PrivacyMode = privacy.ModeIncognito
	incognito.Inspection.Request.SchemaVersion = 999
	cases = append(cases, struct {
		name           string
		plan           SavedLocalMarkdownCommentDeliveryPlan
		approval, want string
	}{"incognito-before-evidence", incognito, other, "Incognito refuses saved Local Markdown Comment preview before persistent state is read"})
	tampered := admissionClone615(t, base)
	tampered.Disclosures = append(tampered.Disclosures, "synthetic changed captured disclosure")
	cases = append(cases, struct {
		name           string
		plan           SavedLocalMarkdownCommentDeliveryPlan
		approval, want string
	}{"full-evidence-before-equality", tampered, other, "saved Local Markdown Comment delivery plan no longer matches its captured evidence"})
	oversized := admissionClone615(t, base)
	oversized.Disclosures = []string{strings.Repeat("x", SavedLocalMarkdownCommentDeliveryMaxBytes)}
	malformedContract := admissionClone615(t, base)
	malformedContract.Inspection.Binding.Contract = json.RawMessage(`[]`)
	cases = append(cases,
		struct {
			name           string
			plan           SavedLocalMarkdownCommentDeliveryPlan
			approval, want string
		}{"oversize-before-equality", oversized, other, "saved Local Markdown Comment delivery plan exceeds its 2 MiB canonical JSON limit"},
		struct {
			name           string
			plan           SavedLocalMarkdownCommentDeliveryPlan
			approval, want string
		}{"strict-contract-before-equality", malformedContract, other, "saved Local Markdown Comment preview contract is not strict configuration"},
	)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := admissionClone615(t, c.plan)
			before, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			if got := ValidateSavedLocalMarkdownCommentDeliveryApproval(plan, c.approval); admissionErrorText615(got) != c.want {
				t.Fatalf("exact approval prefix=%v want=%q", got, c.want)
			}
			admissionUnchanged615(t, before, plan)
			savedCommentAssertTree615(t, root, tree)
		})
	}
}

func TestSavedCommentApplyRetainsPureAdmissionPrefix615(t *testing.T) {
	root, _, _, _, _, base := savedCommentDeliveryFixture615(t)
	tree := savedCommentTree615(t, root)
	if err := validateSavedLocalMarkdownCommentDeliveryPlan(base); err != nil {
		t.Fatal("INVALID_MATCHING_FIXTURE_615: full base plan invalid", err)
	}
	other := "sha256:" + strings.Repeat("0", 64)
	if other == base.Digest {
		other = "sha256:" + strings.Repeat("1", 64)
	}
	if !validProofDigest(other) || other == base.Digest {
		t.Fatal("invalid differing valid-shaped approval control")
	}
	cases := []struct {
		name           string
		plan           SavedLocalMarkdownCommentDeliveryPlan
		approval, want string
	}{
		{"invalid-approval-before-nil-store", SavedLocalMarkdownCommentDeliveryPlan{}, "not-a-proof", "saved Local Markdown Comment delivery requires an explicit delivery approval digest"},
		{"invalid-plan-before-nil-store", SavedLocalMarkdownCommentDeliveryPlan{}, other, "unsupported saved Local Markdown Comment delivery plan"},
		{"valid-plan-mismatched-approval-before-nil-store", base, other, "saved Local Markdown Comment delivery approval does not match the complete delivery plan"},
		// This is only a healthy opposite: by itself the store error cannot prove
		// that Apply retained the shared pure prefix. The preceding arms do that.
		{"valid-admission-reaches-nil-store", base, base.Digest, "saved Local Markdown Comment delivery requires an operations store path"},
	}
	incognito := admissionClone615(t, base)
	incognito.Inspection.Request.PrivacyMode = privacy.ModeIncognito
	incognito.Inspection.Request.SchemaVersion = 999
	cases = append(cases, struct {
		name           string
		plan           SavedLocalMarkdownCommentDeliveryPlan
		approval, want string
	}{"incognito-before-nil-store", incognito, other, "Incognito refuses saved Local Markdown Comment preview before persistent state is read"})
	tampered := admissionClone615(t, base)
	tampered.Disclosures = append(tampered.Disclosures, "synthetic changed captured disclosure")
	cases = append(cases, struct {
		name           string
		plan           SavedLocalMarkdownCommentDeliveryPlan
		approval, want string
	}{"full-evidence-before-nil-store", tampered, other, "saved Local Markdown Comment delivery plan no longer matches its captured evidence"})
	oversized := admissionClone615(t, base)
	oversized.Disclosures = []string{strings.Repeat("x", SavedLocalMarkdownCommentDeliveryMaxBytes)}
	malformedContract := admissionClone615(t, base)
	malformedContract.Inspection.Binding.Contract = json.RawMessage(`[]`)
	cases = append(cases,
		struct {
			name           string
			plan           SavedLocalMarkdownCommentDeliveryPlan
			approval, want string
		}{"oversize-before-equality-and-nil-store", oversized, other, "saved Local Markdown Comment delivery plan exceeds its 2 MiB canonical JSON limit"},
		struct {
			name           string
			plan           SavedLocalMarkdownCommentDeliveryPlan
			approval, want string
		}{"strict-contract-before-equality-and-nil-store", malformedContract, other, "saved Local Markdown Comment preview contract is not strict configuration"},
	)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := admissionClone615(t, c.plan)
			before, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			// Call production Apply directly with nil store, not the helper. A missing
			// Apply prefix produces the store diagnostic on invalid arms and fails.
			_, got := ApplySavedLocalMarkdownCommentDelivery(context.Background(), nil, plan, c.approval)
			if admissionErrorText615(got) != c.want {
				t.Fatalf("Apply retained prefix=%v want=%q", got, c.want)
			}
			admissionUnchanged615(t, before, plan)
			savedCommentAssertTree615(t, root, tree)
		})
	}
}
