//go:build darwin || linux

package approvalexplain

import (
	"bytes"
	"testing"
)

func TestReaderRejectsJSONSemanticFieldAliasesInBothOrders(t *testing.T) {
	for _, tc := range []struct{ name, original, conflicting string }{
		{"privacy", `"privacy_mode":"incognito"`, `"PRIVACY_MODE":"standard"`},
		{"outcome", `"outcome":"allow"`, `"OUTCOME":"deny"`},
		{"unicode-source", `"source":"desktop_chat"`, `"ſource":"cli"`},
		{"unicode-schema", `"schema_version":1`, `"ſchema_version":1`},
	} {
		for _, reverse := range []bool{false, true} {
			name := tc.name + "/original-first"
			if reverse {
				name = tc.name + "/alias-first"
			}
			t.Run(name, func(t *testing.T) {
				event := fixtureEvent("alias-fixture", "allow", "desktop_chat")
				event.PrivacyMode = "standard"
				if tc.name == "privacy" {
					event.PrivacyMode = "incognito"
				}
				data := fixtureBytes(t, event)
				first, second := tc.original, tc.conflicting
				if reverse {
					first, second = second, first
				}
				if !bytes.Contains(data, []byte(tc.original)) {
					t.Fatal("INVALID: original key missing from actual fixture")
				}
				data = bytes.Replace(data, []byte(tc.original), []byte(first+","+second), 1)
				dir := t.TempDir()
				fixtureFile(t, dir, data)
				read := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
				if len(read.events) != 0 || read.Coverage.InvalidRows != 1 || !read.Coverage.Incomplete {
					t.Fatal("semantic duplicate fields were decoded as one unambiguous event")
				}
			})
		}
	}
}

func TestReaderUniqueCaseAliasesAndUnrelatedFutureFieldsRemainHealthy(t *testing.T) {
	event := fixtureEvent("unique-alias-fixture", "allow", "desktop_chat")
	event.PrivacyMode = "standard"
	data := fixtureBytes(t, event)
	data = bytes.Replace(data, []byte(`"privacy_mode"`), []byte(`"PRIVACY_MODE"`), 1)
	data = bytes.Replace(data, []byte("}\n"), []byte(",\"unrelated_future_field\":{\"value\":\"synthetic\"}}\n"), 1)
	dir := t.TempDir()
	fixtureFile(t, dir, data)
	read := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
	if len(read.events) != 1 || read.Coverage.Incomplete || read.Coverage.InvalidRows != 0 {
		t.Fatal("unique case alias or unrelated future field broke healthy input")
	}
}
