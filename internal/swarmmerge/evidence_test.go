package swarmmerge

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

func evidenceSource(t *testing.T, o EvidenceObservation, kind string) EvidenceSourceObservation {
	t.Helper()
	for _, s := range o.Sources() {
		if s.Kind() == kind {
			return s
		}
	}
	t.Fatalf("missing source %s", kind)
	return EvidenceSourceObservation{}
}

func TestObserveEvidenceBytesRecordPreservation(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		count     int
	}{
		{"unique_healthy", `{"schema_version":2,"runs":[{"run_id":"r1","phase":"done"}]}`, 1},
		{"duplicate_runs", `{"schema_version":2,"runs":[{"run_id":"r1","phase":"done"},{"run_id":"r1","phase":"failed"}]}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Agents: EvidenceBytesInput{true, []byte(tc.raw)}}), "agents")
			if len(s.Rows()) != tc.count {
				t.Fatalf("physical run rows=%d want%d", len(s.Rows()), tc.count)
			}
		})
	}
	t.Run("physical_bad_frame", func(t *testing.T) {
		raw := "{\"run_id\":\"r1\"}\nnot-json\n\n"
		s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Receipts: EvidenceBytesInput{true, []byte(raw)}}), "receipts")
		if len(s.Rows()) != 3 {
			t.Fatalf("physical receipt frames=%d want3", len(s.Rows()))
		}
	})
}

func supplied(raw string) EvidenceBytesInput { return EvidenceBytesInput{true, []byte(raw)} }
func findCode(ds []EvidenceDiagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}
func observeAgents(t *testing.T, raw string) EvidenceSourceObservation {
	t.Helper()
	return evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Agents: supplied(raw)}), "agents")
}

func TestObserveEvidenceBytesJSONProfile(t *testing.T) {
	for _, tc := range []struct {
		name, raw, state, code string
		rows                   int
	}{
		{"supported", `{"schema_version":2,"runs":[{"run_id":"r1"}]}`, "observed", "", 1},
		{"legacy_omitted", `{"runs":[{"run_id":"r1"}]}`, "observed", "", 1},
		{"legacy_zero", `{"schema_version":0,"runs":[]}`, "observed", "", 0},
		{"future", `{"schema_version":3,"runs":[{"run_id":"r1"}],"future":{"unknown":true}}`, "unsupported", "unsupported_schema", 0},
		{"negative", `{"schema_version":-1,"runs":[]}`, "invalid", "invalid_schema", 0},
		{"negative_zero", `{"schema_version":-0,"runs":[]}`, "invalid", "invalid_schema", 0},
		{"fraction", `{"schema_version":2.0,"runs":[]}`, "invalid", "invalid_schema", 0},
		{"exponent", `{"schema_version":2e0,"runs":[]}`, "invalid", "invalid_schema", 0},
		{"schema_null", `{"schema_version":null}`, "invalid", "invalid_schema", 0},
		{"schema_bool", `{"schema_version":true}`, "invalid", "invalid_schema", 0},
		{"schema_string", `{"schema_version":"2"}`, "invalid", "invalid_schema", 0},
		{"schema_overflow", `{"schema_version":999999999999999999999999}`, "invalid", "invalid_schema", 0},
		{"schema_alias", `{"SCHEMA_VERSION":2,"runs":[]}`, "invalid", "noncanonical_critical_key", 0},
		{"array_alias", `{"schema_version":2,"RUNS":[]}`, "invalid", "noncanonical_critical_key", 0},
		{"array_null", `{"schema_version":2,"runs":null}`, "invalid", "array_not_array", 0},
		{"array_wrong", `{"schema_version":2,"runs":{}}`, "invalid", "array_not_array", 0},
		{"array_missing", `{"schema_version":1}`, "observed", "array_missing", 0},
		{"null_envelope", `null`, "invalid", "envelope_not_object", 0},
		{"empty_document", ``, "invalid", "eof", 0},
		{"malformed", `{"runs":[`, "invalid", "invalid_json", 0},
		{"trailing", `{"runs":[]} {}`, "invalid", "trailing_json", 0},
		{"trailing_bad", `{"runs":[]} x`, "invalid", "invalid_json", 0},
		{"duplicate_envelope", `{"runs":[],"runs":[]}`, "invalid", "duplicate_json_key", 0},
		{"duplicate_unknown_nested", `{"runs":[],"future":{"a":1,"a":2}}`, "invalid", "duplicate_json_key", 0},
		{"escaped_duplicate", `{"runs":[{"run_id":"r1","\u0072un_id":"r2"}]}`, "invalid", "duplicate_json_key", 0},
		{"unknown_key_bad_surrogate", `{"runs":[],"\ud800":0}`, "invalid", "invalid_object_key", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := observeAgents(t, tc.raw)
			if s.State() != tc.state || len(s.Rows()) != tc.rows || (tc.code != "" && !findCode(s.Diagnostics(), tc.code)) {
				t.Fatalf("state=%s rows=%d findings=%+v", s.State(), len(s.Rows()), s.Diagnostics())
			}
			if s.Raw() != tc.raw {
				t.Fatal("raw lost")
			}
		})
	}
	t.Run("invalid_utf8", func(t *testing.T) {
		s := observeAgents(t, string([]byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'}))
		if !findCode(s.Diagnostics(), "invalid_utf8") {
			t.Fatal(s.Diagnostics())
		}
	})
}

func TestObserveEvidenceBytesIdentityAndUnknown(t *testing.T) {
	for _, tc := range []struct{ name, raw, code, value string }{
		{"canonical", `{"run_id":"R1","project":" P "}`, "", "R1"},
		{"alias_only", `{"RUN_ID":"r2"}`, "noncanonical_critical_key", ""},
		{"alias_both", `{"run_id":"r1","Run_Id":"r2"}`, "noncanonical_critical_key", ""},
		{"null_value", `{"run_id":null}`, "invalid_identity:run_id", ""},
		{"object_value", `{"run_id":{}}`, "invalid_identity:run_id", ""},
		{"number_value", `{"run_id":2}`, "invalid_identity:run_id", ""},
		{"high_surrogate", `{"run_id":"\ud800"}`, "invalid_identity:run_id", ""},
		{"low_surrogate", `{"run_id":"\udc00"}`, "invalid_identity:run_id", ""},
		{"bad_pair", `{"run_id":"\ud800\u0041"}`, "invalid_identity:run_id", ""},
		{"paired", `{"run_id":"\ud83d\ude00"}`, "", "😀"},
		{"literal_backslash", `{"run_id":"\\ud800"}`, "", `\ud800`},
		{"escaped_key", `{"\u0072un_id":"r1"}`, "", "r1"},
		{"unknown_value_uninterpreted", `{"run_id":"r1","future":"\ud800"}`, "", "r1"},
		{"null_row", `null`, "row_not_object", ""},
		{"scalar_row", `42`, "row_not_object", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := observeAgents(t, `{"schema_version":2,"runs":[`+tc.raw+`]}`)
			if len(s.Rows()) != 1 {
				t.Fatalf("lost raw row %+v", s.Diagnostics())
			}
			r := s.Rows()[0]
			if r.Raw() != tc.raw {
				t.Fatal("row bytes changed", r.Raw())
			}
			got, ok := r.Identity("run_id")
			if tc.code != "" {
				if !findCode(r.Diagnostics(), tc.code) || ok {
					t.Fatalf("identity=%q/%v findings=%+v", got, ok, r.Diagnostics())
				}
			} else if !ok || got != tc.value {
				t.Fatalf("identity=%q/%v want%q", got, ok, tc.value)
			}
		})
	}
	t.Run("duplicate_identical_and_missing_ids", func(t *testing.T) {
		s := observeAgents(t, `{"runs":[{"run_id":"r1"},{"run_id":"r1"},{},{"run_id":""},null]}`)
		if len(s.Rows()) != 5 {
			t.Fatal(len(s.Rows()))
		}
		for _, r := range s.Rows() {
			if s.Raw()[r.Start():r.End()] != r.Raw() {
				t.Fatal("offset identity")
			}
		}
	})
	t.Run("no_join_or_gate_grade", func(t *testing.T) {
		raw := "{\"run_id\":\"r1\",\"gate\":{\"format\":\"commandem.gate.result\",\"schema_version\":99,\"status\":\"passed\",\"head\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"unknown\":{\"approval\":true}}}\n"
		s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Receipts: supplied(raw)}), "receipts")
		if s.Raw() != raw || len(s.Rows()) != 1 {
			t.Fatal("gate raw lost")
		}
		if _, ok := s.Rows()[0].Identity("head"); ok {
			t.Fatal("gate promoted")
		}
	})
}

func TestObserveEvidenceBytesSwarmProfile(t *testing.T) {
	for _, tc := range []struct {
		name, raw, state string
		rows             int
	}{
		{"healthy", `{"schema_version":1,"id":"sw-1770000000-000000000001","workers":[{"id":"w1","project":"P"},{"id":"w1","project":"Q"}]}`, "observed", 2},
		{"future", `{"schema_version":2,"id":"s","workers":[{"id":"w"}]}`, "unsupported", 0},
		{"missing_id", `{"workers":[]}`, "invalid", 0},
		{"id_alias", `{"ID":"s","workers":[]}`, "invalid", 0},
		{"id_surrogate", `{"id":"\ud800","workers":[]}`, "invalid", 0},
		{"id_nonstring", `{"id":1,"workers":[]}`, "invalid", 0},
		{"legacy", `{"id":"s","workers":[]}`, "observed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Swarm: supplied(tc.raw)}), "swarm")
			if s.State() != tc.state || len(s.Rows()) != tc.rows {
				t.Fatalf("%s/%d %+v", s.State(), len(s.Rows()), s.Diagnostics())
			}
		})
	}
}

func TestObserveEvidenceBytesPhysicalFrames(t *testing.T) {
	for _, tc := range []struct {
		name, raw  string
		count      int
		terminated []bool
	}{
		{"empty", "", 0, nil},
		{"one", "{}\n", 1, []bool{true}},
		{"blank_tail", "{}\n\n", 2, []bool{true, true}},
		{"only_blank", "\n", 1, []bool{true}},
		{"crlf", "{\"run_id\":\"r1\"}\r\n", 1, []bool{true}},
		{"unterminated", "{\"run_id\":\"r1\"}", 1, []bool{false}},
		{"malformed_middle", "{}\nnot-json\n{}\n", 3, []bool{true, true, true}},
		{"literal_newline_string", "{\"run_id\":\"a\nb\"}\n", 2, []bool{true, true}},
		{"escaped_newline_string", "{\"run_id\":\"a\\nb\"}\n", 1, []bool{true}},
		{"unicode_space_is_not_json_blank", "\u00a0\n", 1, []bool{true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Receipts: supplied(tc.raw)}), "receipts")
			rows := s.Rows()
			if len(rows) != tc.count {
				t.Fatalf("count%d want%d", len(rows), tc.count)
			}
			pos := 0
			for i, r := range rows {
				if r.Start() != pos || r.End() > len(tc.raw) || r.Raw() != tc.raw[r.Start():r.End()] || r.Terminated() != tc.terminated[i] {
					t.Fatal("raw frame identity", r)
				}
				if r.Terminated() {
					if r.PayloadEnd() != r.End()-1 || tc.raw[r.PayloadEnd()] != '\n' {
						t.Fatal("LF range")
					}
				} else if r.PayloadEnd() != r.End() || !findCode(r.Diagnostics(), "unterminated_frame") {
					t.Fatal("unterminated lost")
				}
				pos = r.End()
			}
			if pos != len(tc.raw) {
				t.Fatal("bytes lost")
			}
			if tc.name == "unicode_space_is_not_json_blank" && !findCode(rows[0].Diagnostics(), "invalid_json") {
				t.Fatal("non JSON whitespace skipped")
			}
			if tc.name == "crlf" && tc.raw[rows[0].PayloadEnd()-1] != '\r' {
				t.Fatal("CR stripped")
			}
		})
	}
	t.Run("equal_timestamp_order_unrelated_and_bad", func(t *testing.T) {
		raw := "{\"run_id\":\"r1\",\"finished_at\":\"2026-10-18T12:00:00Z\",\"graded\":\"pass\"}\n{\"run_id\":\"r1\",\"finished_at\":\"2026-10-18T12:00:00Z\",\"graded\":\"fail\"}\nnot-json\n{\"run_id\":\"r2\",\"project\":\"Q\"}\n"
		s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Receipts: supplied(raw)}), "receipts")
		if len(s.Rows()) != 4 || !strings.Contains(s.Rows()[0].Raw(), `"pass"`) || !strings.Contains(s.Rows()[1].Raw(), `"fail"`) {
			t.Fatal("winner/filter selected")
		}
	})
}

func TestObserveEvidenceBytesOwnership(t *testing.T) {
	raw := []byte(`{"runs":[{"run_id":"r1"}]}`)
	want := string(raw)
	o := ObserveEvidenceBytes(EvidenceBytesRequest{Agents: EvidenceBytesInput{true, raw}})
	s := evidenceSource(t, o, "agents")
	raw[0] = 'X'
	if s.Raw() != want {
		t.Fatal("input alias")
	}
	hash := sha256.Sum256([]byte(want))
	if s.SHA256() != hex.EncodeToString(hash[:]) {
		t.Fatal("raw digest")
	}
	sources := o.Sources()
	sources[1] = EvidenceSourceObservation{}
	if evidenceSource(t, o, "agents").Raw() != want {
		t.Fatal("source slice alias")
	}
	rows := s.Rows()
	rows[0] = EvidenceRow{}
	if v, ok := s.Rows()[0].Identity("run_id"); !ok || v != "r1" {
		t.Fatal("row slice alias")
	}
	a := ObserveEvidenceBytes(EvidenceBytesRequest{Agents: supplied(`{"runs":[null]}`)})
	ds := evidenceSource(t, a, "agents").Rows()[0].Diagnostics()
	ds[0].Code = "changed"
	if evidenceSource(t, a, "agents").Rows()[0].Diagnostics()[0].Code != "row_not_object" {
		t.Fatal("row diagnostic alias")
	}
	bad := ObserveEvidenceBytes(EvidenceBytesRequest{Agents: supplied(`x`)})
	d := evidenceSource(t, bad, "agents").Diagnostics()
	d[0].Code = "changed"
	if evidenceSource(t, bad, "agents").Diagnostics()[0].Code == "changed" {
		t.Fatal("source diagnostic alias")
	}
	if !reflect.DeepEqual(ObserveEvidenceBytes(EvidenceBytesRequest{Agents: supplied(want)}), ObserveEvidenceBytes(EvidenceBytesRequest{Agents: supplied(want)})) {
		t.Fatal("nondeterminism")
	}
	for _, s := range ObserveEvidenceBytes(EvidenceBytesRequest{}).Sources() {
		if s.Provided() || s.State() != "not_provided" || s.Raw() != "" {
			t.Fatal("absent input fabricated")
		}
	}
	if s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Agents: EvidenceBytesInput{false, []byte("hidden")}}), "agents"); s.Raw() != "" || s.State() != "invalid" {
		t.Fatal("unprovided bytes interpreted")
	}
}

func TestObserveEvidenceBytesBudgets(t *testing.T) {
	assertLimit := func(t *testing.T, r EvidenceBytesRequest, code string) {
		t.Helper()
		o := ObserveEvidenceBytes(r)
		if !findCode(o.Diagnostics(), code) {
			t.Fatalf("missing%s %+v", code, o.Diagnostics())
		}
		for _, s := range o.Sources() {
			if len(s.Rows()) != 0 {
				t.Fatal("first-N projection escaped", s.Kind())
			}
		}
		ds := o.Diagnostics()
		ds[0].Code = "changed"
		if o.Diagnostics()[0].Code == "changed" {
			t.Fatal("diagnostic slice alias")
		}
	}
	t.Run("source_exact", func(t *testing.T) {
		raw := `{"runs":[]}` + strings.Repeat(" ", evidenceSourceBytes-len(`{"runs":[]}`))
		if s := observeAgents(t, raw); s.State() != "observed" || len(s.Raw()) != evidenceSourceBytes {
			t.Fatal(s.State())
		}
	})
	t.Run("source_over", func(t *testing.T) {
		r := EvidenceBytesRequest{Agents: supplied(strings.Repeat(" ", evidenceSourceBytes+1))}
		assertLimit(t, r, "input_byte_limit")
		for _, s := range ObserveEvidenceBytes(r).Sources() {
			if s.Raw() != "" || s.SHA256() != "" {
				t.Fatal("overbyte copied/hashed")
			}
		}
	})
	t.Run("aggregate_exact", func(t *testing.T) {
		s := supplied(strings.Repeat(" ", evidenceSourceBytes))
		o := ObserveEvidenceBytes(EvidenceBytesRequest{Swarm: s, Agents: s})
		if len(o.Diagnostics()) != 0 || o.Sources()[0].SHA256() == "" {
			t.Fatal("aggregate exact refused")
		}
	})
	t.Run("aggregate_over", func(t *testing.T) {
		s := supplied(strings.Repeat(" ", evidenceSourceBytes))
		r := EvidenceBytesRequest{Swarm: s, Agents: s, Receipts: supplied("\n")}
		assertLimit(t, r, "input_byte_limit")
		for _, s := range ObserveEvidenceBytes(r).Sources() {
			if s.Raw() != "" {
				t.Fatal("aggregate over copied")
			}
		}
	})
	for _, kind := range []string{"workers", "runs"} {
		for _, over := range []bool{false, true} {
			t.Run(kind+map[bool]string{false: "_exact", true: "_over"}[over], func(t *testing.T) {
				n := evidenceRunRows
				prefix := `{"runs":[`
				if kind == "workers" {
					n = evidenceWorkerRows
					prefix = `{"id":"s","workers":[`
				}
				if over {
					n++
				}
				raw := prefix + strings.TrimSuffix(strings.Repeat(`null,`, n), ",") + `]}`
				r := EvidenceBytesRequest{Agents: supplied(raw)}
				source := "agents"
				if kind == "workers" {
					r = EvidenceBytesRequest{Swarm: supplied(raw)}
					source = "swarm"
				}
				if over {
					assertLimit(t, r, "record_count_limit")
				} else if len(evidenceSource(t, ObserveEvidenceBytes(r), source).Rows()) != n {
					t.Fatal("exact rows")
				}
			})
		}
	}
	t.Run("future_count_over", func(t *testing.T) {
		raw := `{"schema_version":3,"runs":[` + strings.TrimSuffix(strings.Repeat(`null,`, evidenceRunRows+1), ",") + `]}`
		assertLimit(t, EvidenceBytesRequest{Agents: supplied(raw)}, "record_count_limit")
	})
	for _, over := range []bool{false, true} {
		t.Run(map[bool]string{false: "frames_exact", true: "frames_over"}[over], func(t *testing.T) {
			n := evidenceReceiptFrames
			if over {
				n++
			}
			r := EvidenceBytesRequest{Receipts: supplied(strings.Repeat("\n", n))}
			if over {
				assertLimit(t, r, "record_count_limit")
			} else if len(evidenceSource(t, ObserveEvidenceBytes(r), "receipts").Rows()) != n {
				t.Fatal("blank frames lost")
			}
		})
	}
	t.Run("frame_exact", func(t *testing.T) {
		raw := `{}` + strings.Repeat(" ", evidenceFrameBytes-3) + "\n"
		s := evidenceSource(t, ObserveEvidenceBytes(EvidenceBytesRequest{Receipts: supplied(raw)}), "receipts")
		if len(s.Rows()) != 1 || len(s.Rows()[0].Raw()) != evidenceFrameBytes {
			t.Fatal("exact frame")
		}
	})
	t.Run("frame_over", func(t *testing.T) {
		r := EvidenceBytesRequest{Agents: supplied(`{"runs":[{}]}`), Receipts: supplied(strings.Repeat(" ", evidenceFrameBytes) + "\n")}
		assertLimit(t, r, "receipt_frame_limit")
	})
	for _, over := range []bool{false, true} {
		t.Run(map[bool]string{false: "depth_exact", true: "depth_over"}[over], func(t *testing.T) {
			n := evidenceJSONDepth - 1
			if over {
				n++
			}
			raw := `{"runs":[],"unknown":` + strings.Repeat("[", n) + `0` + strings.Repeat("]", n) + `}`
			r := EvidenceBytesRequest{Agents: supplied(raw)}
			if over {
				assertLimit(t, r, "json_depth_limit")
			} else if observeAgents(t, raw).State() != "observed" {
				t.Fatal("exact depth refused")
			}
		})
	}
	// Root object open+close, two keys, runs array open+close =6; unknown
	// array open+close=2, each null one token: total n+8.
	for _, over := range []bool{false, true} {
		t.Run(map[bool]string{false: "tokens_exact", true: "tokens_over"}[over], func(t *testing.T) {
			n := evidenceJSONTokens - 8
			if over {
				n++
			}
			raw := `{"runs":[],"unknown":[` + strings.TrimSuffix(strings.Repeat("null,", n), ",") + `]}`
			r := EvidenceBytesRequest{Agents: supplied(raw)}
			if over {
				assertLimit(t, r, "json_token_limit")
			} else if observeAgents(t, raw).State() != "observed" {
				t.Fatal("exact tokens refused")
			}
		})
	}
	t.Run("shared_tokens_across_sources", func(t *testing.T) {
		n := evidenceJSONTokens - 8
		raw := `{"runs":[],"unknown":[` + strings.TrimSuffix(strings.Repeat("null,", n), ",") + `]}`
		assertLimit(t, EvidenceBytesRequest{Agents: supplied(raw), Receipts: supplied("{}\n")}, "json_token_limit")
	})
}
