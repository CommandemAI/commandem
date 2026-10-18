package gatecontract_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	gc "github.com/CommandemAI/commandem/internal/gatecontract"
)

func criticalSelectorContract() gc.GateContract {
	zero := 0
	hash := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	return gc.GateContract{Format: gc.ContractFormat, SchemaVersion: gc.SchemaVersion, ID: "selector-fixture", Title: "Private selector fixture", Project: "SelectorFixture", Goal: "Prove private control discrimination", Aggregation: gc.AggregateAll, FailurePolicy: gc.FailureStop, Limitations: []string{"Synthetic controls, no provider or production readiness claim."}, Provenance: gc.Provenance{Source: gc.ProvenanceUserAuthored, Reviewed: true}, Claims: []gc.CompletionClaim{{ID: "private", Statement: "The private checker distinguishes exact fixtures", Evidence: []gc.EvidenceRequirement{{ID: "output", Kind: gc.EvidenceTest, Description: "Private bounded control output"}}, Checks: []gc.GateCheck{{ID: "check", Kind: gc.CheckCommand, EvidenceIDs: []string{"output"}, Command: "./private-check.sh", WorkingDirectory: ".", TimeoutSeconds: 5, Expected: gc.CheckExpectation{ExitCode: &zero}, NegativeControl: &gc.ControlSpec{Fixture: "red.txt", FixtureSHA256: hash("red"), Expected: gc.ControlRed}, PositiveControl: &gc.ControlSpec{Fixture: "green.txt", FixtureSHA256: hash("green"), Expected: gc.ControlGreen}}}}}}
}
func criticalSelectorBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(criticalSelectorContract())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func criticalReplace(t *testing.T, raw []byte, old, new string) []byte {
	t.Helper()
	if bytes.Count(raw, []byte(old)) != 1 {
		t.Fatalf("INVALID_SELECTOR_FIXTURE replacement %q", old)
	}
	return bytes.Replace(raw, []byte(old), []byte(new), 1)
}

func TestContractCriticalJSONAmbiguity(t *testing.T) {
	base := criticalSelectorBytes(t)
	cases := map[string][]byte{}
	for name, pair := range map[string][2]string{
		"review-contradictory":  {"\"reviewed\":true", "\"reviewed\":false,\"reviewed\":true"},
		"review-reverse":        {"\"reviewed\":true", "\"reviewed\":true,\"reviewed\":false"},
		"review-equal":          {"\"reviewed\":true", "\"reviewed\":true,\"reviewed\":true"},
		"review-null":           {"\"reviewed\":true", "\"reviewed\":true,\"reviewed\":null"},
		"review-escaped":        {"\"reviewed\":true", `"r\u0065viewed":false,"reviewed":true`},
		"review-case":           {"\"reviewed\":true", `"Reviewed":false,"reviewed":true`},
		"source-contradictory":  {`"source":"user-authored"`, `"source":"model-suggested","source":"user-authored"`},
		"source-unicode-fold":   {`"source":"user-authored"`, `"\u017Fource":"model-suggested","source":"user-authored"`},
		"source-case":           {`"source":"user-authored"`, `"SOURCE":"model-suggested","source":"user-authored"`},
		"reviewed-at-null":      {`"reviewed":true`, `"reviewed_at":null,"Reviewed_At":null,"reviewed":true`},
		"schema-future-mask":    {`"schema_version":1`, `"schema_version":2,"schema_version":1`},
		"schema-reverse":        {`"schema_version":1`, `"schema_version":1,"schema_version":2`},
		"schema-equal":          {`"schema_version":1`, `"schema_version":1,"schema_version":1`},
		"schema-escaped":        {`"schema_version":1`, `"schema_\u0076ersion":2,"schema_version":1`},
		"schema-case":           {`"schema_version":1`, `"SCHEMA_VERSION":2,"schema_version":1`},
		"schema-unicode-fold":   {`"schema_version":1`, `"\u017Fchema_version":2,"schema_version":1`},
		"format-duplicate":      {`"format":"commandem.gate.contract"`, `"format":"wrong","format":"commandem.gate.contract"`},
		"provenance-repeat":     {`"provenance":{`, `"provenance":{"reviewed":false},"provenance":{`},
		"provenance-case-split": {`"provenance":{`, `"Provenance":{"source":"model-suggested","reviewed":false},"provenance":{`},
		"provenance-null":       {`"provenance":{`, `"provenance":null,"provenance":{`},
	} {
		cases[name] = criticalReplace(t, base, pair[0], pair[1])
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			c, err := gc.DecodeContract(raw)
			if err == nil {
				rev, _ := c.ComputeRevision()
				t.Errorf("AMBIGUOUS_SELECTOR_ADMITTED reviewed=%t schema=%d source=%s canonical=%s", c.Provenance.Reviewed, c.SchemaVersion, c.Provenance.Source, rev)
			}
			if err != nil && !reflect.DeepEqual(c, gc.GateContract{}) {
				t.Fatal("accepted prefix returned with error")
			}
		})
	}
}

func TestContractCriticalJSONCompatibleSingletons(t *testing.T) {
	raw := criticalSelectorBytes(t)
	cases := map[string][]byte{"canonical": raw, "whitespace": append(append([]byte(" \n"), raw...), []byte("\n\t")...)}
	for name, pair := range map[string][2]string{
		"single-format-case":      {`"format":`, `"FORMAT":`},
		"single-reviewed-at-case": {`"reviewed":true`, `"REVIEWED_AT":null,"reviewed":true`},
		"single-review-case":      {`"reviewed":true`, `"Reviewed":true`},
		"single-review-escaped":   {`"reviewed":true`, `"r\u0065viewed":true`},
		"single-source-unicode":   {`"source":`, `"\u017Fource":`},
		"single-schema-unicode":   {`"schema_version":`, `"\u017Fchema_version":`},
		"single-provenance-case":  {`"provenance":`, `"PROVENANCE":`},
		"unknown-additive":        {`"goal":`, `"future":{"provenance":{"reviewed":false,"reviewed":true},"schema_version":99},"goal":`},
	} {
		cases[name] = criticalReplace(t, raw, pair[0], pair[1])
	}
	base, err := gc.DecodeContract(raw)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := base.ComputeRevision()
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			c, err := gc.DecodeContract(b)
			if err != nil {
				t.Fatal("compatible singleton/unknown refused", err)
			}
			rev, e := c.ComputeRevision()
			if e != nil || rev != want || len(gc.ValidateContract(c)) != 0 {
				t.Fatal("compatible projection changed", e, c)
			}
		})
	}
}

func TestContractCriticalJSONCanonicalProjectionWitness(t *testing.T) {
	raw := criticalSelectorBytes(t)
	base, e := gc.DecodeContract(raw)
	if e != nil {
		t.Fatal(e)
	}
	want, _ := base.ComputeRevision()
	ambiguous := criticalReplace(t, raw, `"reviewed":true`, `"reviewed":false,"reviewed":true`)
	got, err := gc.DecodeContract(ambiguous)
	if err != nil {
		t.Log("ambiguous source now refused before canonical projection")
		return
	}
	revision, e := got.ComputeRevision()
	if e != nil || revision != want || !got.Provenance.Reviewed || len(gc.ValidateContract(got)) != 0 {
		t.Fatal("INVALID_CANONICAL_EQUAL_BASELINE", e, got)
	}
	resolved, e := got.WithRevision()
	if e != nil || resolved.Revision != want {
		t.Fatal("downstream blocked baseline for other reason", e)
	}
	t.Logf("BASELINE_CANONICAL_EQUAL reviewed=true canonical=%s actual_validate_clean=true actual_with_revision=true", revision)
}

func TestContractCriticalJSONInjectedTrustBoundary(t *testing.T) {
	for _, kind := range []string{"reviewed", "unreviewed", "ambiguous"} {
		t.Run(kind, func(t *testing.T) {
			raw := criticalSelectorBytes(t)
			if kind == "unreviewed" {
				raw = criticalReplace(t, raw, `"reviewed":true`, `"reviewed":false`)
			}
			if kind == "ambiguous" {
				raw = criticalReplace(t, raw, `"reviewed":true`, `"reviewed":false,"reviewed":true`)
			}
			c, err := gc.DecodeContract(raw)
			calls := 0
			if err == nil {
				if issues := gc.ValidateContract(c); len(issues) != 0 {
					t.Fatal("INVALID_TRUST_FIXTURE", issues)
				}
				c, err = c.WithRevision()
				if err != nil {
					t.Fatal("unexpected revision refusal", err)
				}
				dir := t.TempDir()
				for _, name := range []string{"red", "green"} {
					if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(name), 0600); err != nil {
						t.Fatal(err)
					}
				}
				got := gc.Preflight(context.Background(), c, dir, time.Now(), func(_ context.Context, _ string, _ gc.GateCheck, path, kind string) gc.CommandExecution {
					calls++
					raw, e := os.ReadFile(path)
					if e != nil {
						return gc.CommandExecution{StartError: e}
					}
					exit := 0
					if strings.TrimSpace(string(raw)) == "red" {
						exit = 1
					}
					return gc.CommandExecution{ExitCode: exit, Output: []byte("synthetic injected " + kind)}
				})
				if kind == "reviewed" && got.Status != gc.PreflightPassed {
					t.Fatal("healthy actual preflight blocked", got)
				}
			}
			want := 0
			if kind == "reviewed" {
				want = 2
			}
			if calls != want {
				t.Errorf("INJECTED_TRUST_CALLBACKS kind=%s actual=%d expected=%d decode_error=%v", kind, calls, want, err)
			}
		})
	}
}

func TestContractCriticalJSONExistingEOFAndFuture(t *testing.T) {
	raw := criticalSelectorBytes(t)
	for _, suffix := range []string{"null", "{}", "[]", "true", "1", "garbage"} {
		if _, err := gc.DecodeContract(append(append([]byte(nil), raw...), []byte(" "+suffix)...)); err == nil {
			t.Fatal("existing EOF guard lost", suffix)
		}
	}
	future := criticalReplace(t, raw, `"schema_version":1`, `"schema_version":2`)
	c, err := gc.DecodeContract(future)
	if err != nil || c.SchemaVersion != 2 {
		t.Fatal("future inspection lost", err)
	}
	if _, err = c.WithRevision(); err == nil {
		t.Fatal("future revision admitted")
	}
	for _, pair := range [][2]string{{`"reviewed":true`, `"reviewed":"true"`}, {`"provenance":{`, `"provenance":[{`}} {
		b := criticalReplace(t, raw, pair[0], pair[1])
		if _, err := gc.DecodeContract(b); err == nil {
			t.Fatal("typed/syntax refusal lost")
		}
	}
}
