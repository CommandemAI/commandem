package agenttransport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentcapabilities"
	"github.com/CommandemAI/commandem/internal/providerparity"
)

func capabilityWireDeclaration(p fixturePin) agentcapabilities.Declaration {
	artifact := sha256.Sum256([]byte("synthetic capability provenance " + p.name + "-v1"))
	return agentcapabilities.Declaration{
		SchemaVersion: agentcapabilities.SchemaVersion,
		Scope: agentcapabilities.Scope{
			Engine: "synthetic-" + p.name, VendorVersion: p.name + "-v1",
			Transport: "fixture-stdio", ProtocolVersion: "1", AdapterRevision: "fixture-decode-v1",
			Profile: "fixture-owner", Platform: "fixture-platform",
		},
		Claims: []agentcapabilities.Claim{{
			Capability: agentcapabilities.Streaming, Level: providerparity.Supported,
			Detail: strings.Repeat("Qualified synthetic byte parsing. ", 24),
			Evidence: agentcapabilities.Evidence{
				Basis: agentcapabilities.Fixture, Reference: strings.Repeat("fixture-provenance-", 32),
				ArtifactSHA256: hex.EncodeToString(artifact[:]), Delivered: true,
			},
		}},
	}
}

type capabilityWireCase struct {
	name          string
	edit          func(*agentcapabilities.Declaration)
	editRaw       func([]byte) []byte
	editScope     func(*agentcapabilities.Scope)
	capability    agentcapabilities.Capability
	qualification agentcapabilities.Qualification
	wantError     error
	decodeReason  string
}

// This joins the production byte decoder and unchanged typed admission to the
// accepted real subprocess kernel. The declaration/scope/fixture requirement
// are supplied by the test owner, not trusted statements from an unknown peer.
// A follow-up is synthetic delivery evidence, never provider authorization.
func TestTwoFixturesCapabilityDecodeDelivery(t *testing.T) {
	cases := []capabilityWireCase{
		{name: "healthy"},
		{name: "duplicate_level", editRaw: func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"level":"supported"`),
				[]byte(`"level":"unavailable","level":"supported"`), 1)
		}, wantError: agentcapabilities.ErrDecode, decodeReason: "duplicate field"},
		{name: "foreign_profile", editScope: func(s *agentcapabilities.Scope) { s.Profile = "other-owner" },
			wantError: agentcapabilities.ErrScopeMismatch},
		{name: "foreign_protocol", editScope: func(s *agentcapabilities.Scope) { s.ProtocolVersion = "2" },
			wantError: agentcapabilities.ErrScopeMismatch},
		{name: "fixture_to_live", qualification: agentcapabilities.LiveQualification,
			wantError: agentcapabilities.ErrNotQualified},
		{name: "unknown", edit: func(d *agentcapabilities.Declaration) { d.Claims[0].Level = providerparity.Unknown },
			wantError: agentcapabilities.ErrNotQualified},
		{name: "degraded", edit: func(d *agentcapabilities.Declaration) { d.Claims[0].Level = providerparity.Degraded },
			wantError: agentcapabilities.ErrNotQualified},
		{name: "archive_not_resume", edit: func(d *agentcapabilities.Declaration) {
			d.Claims[0].Capability = agentcapabilities.ExternalArchiveView
		}, capability: agentcapabilities.NativeResume, wantError: agentcapabilities.ErrCapabilityUndeclared},
		{name: "unknown_privacy", edit: func(d *agentcapabilities.Declaration) {
			d.Claims[0].Capability = agentcapabilities.StrictPrivacy
			d.Claims[0].Level = providerparity.Unknown
		}, capability: agentcapabilities.StrictPrivacy, wantError: agentcapabilities.ErrNotQualified},
		{name: "invalid_whole_record", edit: func(d *agentcapabilities.Declaration) {
			d.Claims = append(d.Claims, agentcapabilities.Claim{Capability: "execute_everything"})
		}, wantError: agentcapabilities.ErrInvalidDeclaration, decodeReason: "typed declaration"},
	}
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			for _, item := range cases {
				t.Run(item.name, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					defer cancel()
					f := startFixture(t, p, ctx, Limits{}, "normal")
					declaration := capabilityWireDeclaration(p)
					if item.edit != nil {
						item.edit(&declaration)
					}
					scope := declaration.Scope
					if item.editScope != nil {
						item.editScope(&scope)
					}
					capability := item.capability
					if capability == "" {
						capability = agentcapabilities.Streaming
					}
					qualification := item.qualification
					if qualification == "" {
						qualification = agentcapabilities.FixtureQualification
					}
					raw, err := json.Marshal(declaration)
					if err != nil {
						t.Fatal("synthetic wire declaration encoding failed")
					}
					if item.editRaw != nil {
						raw = item.editRaw(raw)
						if bytes.Equal(raw, mustCapabilityJSON(t, declaration)) {
							t.Fatal("raw refusal treatment was not supplied")
						}
					}
					// Existing fixture cleanup logs short wires verbatim. Keep the
					// synthetic metadata exchange above that diagnostic threshold.
					if len(raw) <= 1024 {
						t.Fatal("capability exchange must use digest-only fixture diagnostics")
					}
					result, err := f.conn.Call(ctx, "fixture/echo", raw)
					if err != nil || !bytes.Equal(result, raw) {
						t.Fatalf("exact capability byte exchange failed: %v", err)
					}
					decoded, admissionErr := agentcapabilities.Decode(result)
					if admissionErr == nil {
						_, admissionErr = decoded.Require(scope, capability, qualification)
					}
					digest := sha256.Sum256(raw)
					followup := mustCapabilityJSON(t, map[string]string{
						"capability_decode_followup": item.name, "record_sha256": hex.EncodeToString(digest[:]),
					})
					if admissionErr == nil {
						if err := f.conn.Notify(ctx, "fixture/notify", followup); err != nil {
							t.Fatalf("qualified synthetic follow-up send failed: %v", err)
						}
					}
					// A returned barrier proves peer progress after any queued
					// notification. Absence is checked only after exact child closure.
					barrier := json.RawMessage(`{"capability_decode_barrier":true}`)
					barrierResult, err := f.conn.Call(ctx, "fixture/echo", barrier)
					if err != nil || !bytes.Equal(barrierResult, barrier) {
						t.Fatalf("peer progress barrier failed: %v", err)
					}
					// Peers journal a send after writing its response. An exact
					// second reply proves the prior barrier send was journaled
					// before Close can kill the child. Check this fence's receive
					// journal after closure; its reply was observed directly.
					journalFence := json.RawMessage(`{"capability_decode_journal_fence":true}`)
					journalFenceResult, err := f.conn.Call(ctx, "fixture/echo", journalFence)
					if err != nil || !bytes.Equal(journalFenceResult, journalFence) {
						t.Fatalf("peer journal fence failed: %v", err)
					}
					_ = f.conn.Close()
					awaitDone(t, f.conn)
					if !errors.Is(f.conn.Err(), ErrClosed) {
						t.Fatalf("explicit direct-child closure changed cause: %v", f.conn.Err())
					}
					records := readFixtureRecords(t, f.log)
					received, returned, followed, progressed, fenceReceived := 0, 0, 0, 0, 0
					for _, record := range records {
						var frame struct {
							Method string          `json:"method"`
							Params json.RawMessage `json:"params"`
							Result json.RawMessage `json:"result"`
						}
						if len(record.Wire) == 0 {
							continue
						}
						if json.Unmarshal(record.Wire, &frame) != nil {
							t.Fatal("fixture journal frame malformed")
						}
						if record.Direction == "recv" && frame.Method == "fixture/echo" && bytes.Equal(frame.Params, raw) {
							received++
						}
						if record.Direction == "send" && bytes.Equal(frame.Result, raw) {
							returned++
						}
						if record.Direction == "send" && bytes.Equal(frame.Result, barrier) {
							progressed++
						}
						if record.Direction == "recv" && frame.Method == "fixture/echo" && bytes.Equal(frame.Params, journalFence) {
							fenceReceived++
						}
						if record.Direction == "recv" && frame.Method == "fixture/notify" {
							if !bytes.Equal(frame.Params, followup) {
								t.Fatal("peer received an unexpected synthetic follow-up")
							}
							followed++
						}
					}
					if received != 1 || returned != 1 || progressed != 1 || fenceReceived != 1 {
						t.Fatalf("actual peer exchange/progress evidence missing: recv=%d return=%d barrier=%d fence_recv=%d", received, returned, progressed, fenceReceived)
					}
					if item.wantError != nil && followed != 0 {
						t.Fatalf("forbidden capability follow-up reached peer: case=%s count=%d", item.name, followed)
					}
					if item.wantError == nil && followed != 1 {
						t.Fatalf("qualified capability follow-up did not reach peer: count=%d", followed)
					}
					if (item.wantError == nil && admissionErr != nil) ||
						(item.wantError != nil && !errors.Is(admissionErr, item.wantError)) {
						t.Fatalf("wrong capability admission category: case=%s err=%v", item.name, admissionErr)
					}
					if item.decodeReason != "" && !strings.Contains(admissionErr.Error(), item.decodeReason) {
						t.Fatalf("wrong strict byte refusal reason: case=%s err=%v", item.name, admissionErr)
					}
					t.Logf("capability_peer=%s-v1 case=%s bytes=%d record_sha256=%x recv=%d return=%d barrier=%d fence_recv=%d followup=%d closed=true",
						p.name, item.name, len(raw), digest, received, returned, progressed, fenceReceived, followed)
				})
			}
		})
	}
}

func mustCapabilityJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("synthetic capability JSON encoding failed")
	}
	return raw
}

func TestTwoFixturesCapabilityDecodeProtocolFailures(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			for _, item := range []struct {
				name, method string
				params       json.RawMessage
				want         error
			}{
				{"rpc_error", "fixture/error", json.RawMessage(`{}`), nil},
				{"foreign_id", "fixture/foreign", json.RawMessage(`{}`), ErrCorrelation},
				{"malformed_frame", "fixture/badframe", json.RawMessage(`{"kind":"malformed"}`), ErrFrame},
				{"failed_child", "fixture/exit", json.RawMessage(`{}`), ErrChildExit},
			} {
				t.Run(item.name, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					defer cancel()
					f := startFixture(t, p, ctx, Limits{}, "normal")
					result, err := f.conn.Call(ctx, item.method, item.params)
					if err == nil || len(result) != 0 {
						t.Fatalf("protocol failure became a capability result: case=%s err=%v", item.name, err)
					}
					if item.want == nil {
						var rpc *RPCError
						if !errors.As(err, &rpc) || rpc.Code != -32001 {
							t.Fatalf("RPC failure category lost: %v", err)
						}
					} else if item.want == ErrChildExit {
						// Call observes the first EOF cause before child Wait joins
						// its failure. Only final Err can certify the failed child.
						awaitDone(t, f.conn)
						if !errors.Is(f.conn.Err(), ErrChildExit) {
							t.Fatalf("failed child lost terminal failure: %v", f.conn.Err())
						}
					} else if !errors.Is(err, item.want) {
						t.Fatalf("wrong protocol refusal category: %v", err)
					}
					_ = f.conn.Close()
					awaitDone(t, f.conn)
					records := readFixtureRecords(t, f.log)
					if !hasFixtureMethod(records, "recv", item.method) || hasFixtureMethod(records, "recv", "fixture/notify") {
						t.Fatal("failed operation delivery/no-follow-up was not recorded")
					}
					t.Logf("capability_peer=%s-v1 failure=%s received=true followup=0 closed=true", p.name, item.name)
				})
			}
		})
	}
}
