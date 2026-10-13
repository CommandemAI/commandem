package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcapabilities"
	"github.com/CommandemAI/commandem/internal/providerparity"
)

func clisCapabilityFixture(t *testing.T) (agentcapabilities.Declaration, clisCapabilityRequest, string, string) {
	t.Helper()
	scope := agentcapabilities.Scope{Engine: "synthetic-engine", VendorVersion: "1.0.0", Transport: "fixture-stdio",
		ProtocolVersion: "1", AdapterRevision: "fixture-v1", Profile: "fixture-profile", Platform: "fixture-platform"}
	declaration := agentcapabilities.Declaration{SchemaVersion: 1, Scope: scope, Claims: []agentcapabilities.Claim{
		{Capability: agentcapabilities.Streaming, Level: providerparity.Supported, Detail: "Synthetic streaming evidence.",
			Evidence: agentcapabilities.Evidence{Basis: agentcapabilities.Fixture, Reference: "fixture://unopened-evidence",
				ArtifactSHA256: strings.Repeat("a", 64), Delivered: true}},
	}}
	request := clisCapabilityRequest{Scope: scope, Capability: agentcapabilities.Streaming, Qualification: agentcapabilities.FixtureQualification}
	directory := t.TempDir()
	paths := []string{filepath.Join(directory, "declaration.json"), filepath.Join(directory, "request.json")}
	for i, value := range []any{declaration, request} {
		raw, err := json.Marshal(value)
		if err != nil || os.WriteFile(paths[i], raw, 0600) != nil {
			t.Fatal("could not write synthetic inspection input")
		}
	}
	return declaration, request, paths[0], paths[1]
}

func clisCapabilityTestArgs(declaration, request string) []string {
	return []string{"clis", "--inspect-capabilities", declaration, "--capability-request", request, "--json"}
}

func TestClisCapabilityInspectionModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"clis", "--json"}, false},
		{"mode", clisCapabilityTestArgs("decl", "req"), true},
		{"request-only", []string{"clis", "--capability-request=req"}, true},
		{"missing-value", []string{"clis", "--inspect-capabilities"}, true},
		{"missing-verb", []string{"--inspect-capabilities=-", "--capability-request=private-path", "--json"}, true},
		{"empty", []string{"clis", "--inspect-capabilities="}, true},
		{"prefix", []string{"--inspect-capabilities", "decl", "clis", "--json"}, true},
		{"other-verb", []string{"status", "--inspect-capabilities=decl"}, false},
		{"near-spelling", []string{"clis", "--inspect-capabilities-extra=decl"}, false},
		{"literal", []string{"clis", "--", "--inspect-capabilities=decl"}, false},
		{"interval-operand", []string{"clis", "--interval", "--inspect-capabilities", "--json"}, false},
		{"mode-as-request-operand", []string{"clis", "--capability-request", "--inspect-capabilities"}, true},
		{"mode-operand-other-verb", []string{"--inspect-capabilities", "clis", "status"}, false},
		{"mode-delimiter-operand", []string{"--inspect-capabilities", "--", "clis"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if clisCapabilityInspectionRequested(test.args) != test.want {
				t.Fatal("inspection classifier confused a verb, operand or terminator")
			}
		})
	}
}

func TestClisCapabilityRequestStrictBoundary(t *testing.T) {
	_, request, _, _ := clisCapabilityFixture(t)
	healthy, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeClisCapabilityRequest(healthy)
	if err != nil || decoded != request {
		t.Fatal("independent request fixture was not admitted")
	}
	// JSON escaping is valid syntax for an exact ASCII identity, while a
	// surrogate/non-ASCII identity cannot become a different accepted token.
	escaped := strings.Replace(string(healthy), "synthetic-engine", `\u0073ynthetic-engine`, 1)
	if got, err := decodeClisCapabilityRequest([]byte(escaped)); err != nil || got != request {
		t.Fatal("legal ASCII escape changed the independently supplied scope")
	}
	maximal := request
	maximal.Scope = agentcapabilities.Scope{Engine: strings.Repeat("a", 128), VendorVersion: strings.Repeat("1", 128),
		Transport: strings.Repeat("b", 128), ProtocolVersion: strings.Repeat("2", 128), AdapterRevision: strings.Repeat("3", 128),
		Profile: strings.Repeat("c", 128), Platform: strings.Repeat("d", 128)}
	maxBytes, _ := json.Marshal(maximal)
	maxEscaped := strings.NewReplacer("a", `\u0061`, "b", `\u0062`, "c", `\u0063`, "d", `\u0064`).Replace(string(maxBytes))
	// Escaped ASCII key letters also preserve the exact grammar. Escape each
	// remaining numeric identity byte to deliver the maximal legal scope.
	for _, value := range []string{strings.Repeat("1", 128), strings.Repeat("2", 128), strings.Repeat("3", 128)} {
		maxEscaped = strings.ReplaceAll(maxEscaped, value, strings.Repeat(`\u003`+value[:1], 128))
	}
	if len(maxEscaped) > clisCapabilityRequestLimit {
		t.Fatal("canonical maximal request escaped beyond the selected cap")
	}
	if got, err := decodeClisCapabilityRequest([]byte(maxEscaped)); err != nil || got != maximal {
		t.Fatal("maximal legal request was refused")
	}
	boundary := append(bytes.Repeat([]byte(" "), clisCapabilityRequestLimit-len(healthy)), healthy...)
	if got, err := decodeClisCapabilityRequest(boundary); err != nil || got != request {
		t.Fatal("exact-cap request refused")
	}
	cases := map[string][]byte{
		"empty": nil, "null": []byte("null"), "array": []byte("[]"), "trailing": append(append([]byte{}, healthy...), []byte(" {}")...),
		"cap-plus-one":           append([]byte(" "), boundary...),
		"root-duplicate":         []byte(strings.Replace(string(healthy), `"capability":"streaming"`, `"capability":"streaming","capability":"launch"`, 1)),
		"escaped-duplicate":      []byte(strings.Replace(string(healthy), `"capability":"streaming"`, `"capability":"streaming","\u0063apability":"launch"`, 1)),
		"case-alias":             []byte(strings.Replace(string(healthy), `"scope":`, `"Scope":`, 1)),
		"unknown":                []byte(strings.Replace(string(healthy), `"scope":`, `"private-unknown-key":0,"scope":`, 1)),
		"missing":                []byte(strings.Replace(string(healthy), `,"qualification":"fixture"`, "", 1)),
		"scope-null":             []byte(`{"scope":null,"capability":"streaming","qualification":"fixture"}`),
		"scope-duplicate":        []byte(strings.Replace(string(healthy), `"engine":"synthetic-engine"`, `"engine":"synthetic-engine","engine":"other"`, 1)),
		"scope-alias":            []byte(strings.Replace(string(healthy), `"profile":`, `"Profile":`, 1)),
		"scope-missing":          []byte(strings.Replace(string(healthy), `,"platform":"fixture-platform"`, "", 1)),
		"scope-unknown":          []byte(strings.Replace(string(healthy), `"platform":"fixture-platform"`, `"not-platform":"fixture-platform"`, 1)),
		"scope-number":           []byte(strings.Replace(string(healthy), `"engine":"synthetic-engine"`, `"engine":7`, 1)),
		"scope-null-value":       []byte(strings.Replace(string(healthy), `"engine":"synthetic-engine"`, `"engine":null`, 1)),
		"scope-nested":           []byte(strings.Replace(string(healthy), `"engine":"synthetic-engine"`, `"engine":{"value":"synthetic-engine"}`, 1)),
		"scope-surrogate":        []byte(strings.Replace(string(healthy), "synthetic-engine", `\ud800`, 1)),
		"scope-unicode":          []byte(strings.Replace(string(healthy), "synthetic-engine", `\u03bb`, 1)),
		"scope-overlong":         []byte(strings.Replace(string(healthy), "synthetic-engine", strings.Repeat("a", 129), 1)),
		"scope-floating-version": []byte(strings.Replace(string(healthy), "1.0.0", "latest", 1)),
		"capability-null":        []byte(strings.Replace(string(healthy), `"capability":"streaming"`, `"capability":null`, 1)),
		"capability-unknown":     []byte(strings.Replace(string(healthy), "streaming", "private-capability-canary", 1)),
		"qualification-alias":    []byte(strings.Replace(string(healthy), `"qualification":"fixture"`, `"qualification":"Fixture"`, 1)),
		"malformed-escape":       []byte(strings.Replace(string(healthy), "synthetic-engine", `\uZZZZ`, 1)),
		"invalid-utf8":           bytes.Replace(healthy, []byte("synthetic-engine"), []byte{0xff}, 1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := decodeClisCapabilityRequest(raw)
			if err == nil || got != (clisCapabilityRequest{}) {
				t.Fatal("invalid independent request yielded partial admission")
			}
		})
	}
}

type clisCapabilityUnreadInput struct{ read bool }

func (input *clisCapabilityUnreadInput) Read(_ []byte) (int, error) {
	input.read = true
	return 0, errors.New("private input must remain unread")
}

func TestClisCapabilityInspectionInvocationBoundary(t *testing.T) {
	for _, args := range [][]string{
		{"clis", "--inspect-capabilities"},
		{"--inspect-capabilities=-", "--capability-request=private-request-path", "--json"},
		{"clis", "--capability-request=-", "--json"},
		clisCapabilityTestArgs("-", "-"),
		append(clisCapabilityTestArgs("-", "private-request-path"), "--notify=false"),
		append(clisCapabilityTestArgs("-", "private-request-path"), "extra-private-argument"),
		{"clis", "--inspect-capabilities=-", "--capability-request=private-path"},
		{"clis", "--inspect-capabilities=-", "--capability-request=private-path", "--json=false"},
		{"clis", "--inspect-capabilities=-", "--capability-request=private-path", "--unknown"},
	} {
		input := &clisCapabilityUnreadInput{}
		var out, diagnostics bytes.Buffer
		code := runClisCapabilityInspection(args, input, &out, &diagnostics)
		if code != 2 || input.read || out.Len() != 0 || diagnostics.String() != "commandem: capability_inspect invalid_invocation\n" {
			t.Fatal("invalid inspection invocation read input or exposed caller data")
		}
	}
	input := &clisCapabilityUnreadInput{}
	var out, diagnostics bytes.Buffer
	if runClisCapabilityInspection([]string{"clis", "--inspect-capabilities=-", "--help"}, input, &out, &diagnostics) != 0 || input.read || diagnostics.Len() != 0 || !strings.Contains(out.String(), "no operation authorization") {
		t.Fatal("inspection help reached private input or omitted the provenance limit")
	}
}

func TestClisCapabilityInspectionRegisteredCobra(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("selected-file backend is explicitly unsupported")
	}
	declaration, request, declarationPath, requestPath := clisCapabilityFixture(t)
	t.Setenv("HOME", filepath.Dir(declarationPath))
	t.Setenv("COMMANDEM_HOME", filepath.Join(filepath.Dir(declarationPath), "private-support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	root := newRootCmd()
	var out, diagnostics bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	root.SetArgs(clisCapabilityTestArgs(declarationPath, requestPath))
	if err := root.Execute(); err != nil || diagnostics.Len() != 0 {
		t.Fatal("registered clis inspection did not reach the offline handler", err)
	}
	var response clisCapabilityObservation
	if json.Unmarshal(out.Bytes(), &response) != nil || !reflect.DeepEqual(response.Declaration, declaration) || response.Request != request || response.Claim != declaration.Claims[0] || response.Authorization != "none" || response.Provenance != clisCapabilityProvenance {
		t.Fatal("registered inspection did not preserve the exact independent metadata")
	}
	// Changed=false is still an explicit mixed ordinary mode and must refuse.
	root = newRootCmd()
	out.Reset()
	diagnostics.Reset()
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	root.SetArgs(append(clisCapabilityTestArgs(declarationPath, requestPath), "--notify=false"))
	err := root.Execute()
	var exit *exitErr
	if !errors.As(err, &exit) || exit.code != 2 || out.Len() != 0 || diagnostics.String() != "commandem: capability_inspect invalid_invocation\n" {
		t.Fatal("registered mixed flags fell through to ordinary CLI checks")
	}
	root = newRootCmd()
	out.Reset()
	diagnostics.Reset()
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	root.SetArgs([]string{"clis", "--help"})
	if root.Execute() != nil || !strings.Contains(out.String(), "--notify") || !strings.Contains(out.String(), "--inspect-capabilities") || diagnostics.Len() != 0 {
		t.Fatal("ordinary clis registration/help lost its existing mode flags")
	}
}

func TestClisCapabilityInspectionInputBound(t *testing.T) {
	for _, size := range []int{clisCapabilityRequestLimit, clisCapabilityRequestLimit + 1} {
		input := bytes.NewReader(bytes.Repeat([]byte(" "), size))
		got, err := readClisCapabilityBytes(input, clisCapabilityRequestLimit)
		if (err == nil) != (size == clisCapabilityRequestLimit) || (err != nil && got != nil) {
			t.Fatal("selected input cap did not distinguish its boundary")
		}
	}
	reader := &clisCapabilityUnreadInput{}
	if got, err := readClisCapabilityBytes(reader, 8); err == nil || got != nil || !reader.read {
		t.Fatal("reader error returned partial bytes or was not delivered")
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if got, err := readClisCapabilityFile("unopened", 8); err == nil || got != nil {
			t.Fatal("unsupported platform accepted a weaker selected-file fallback")
		}
		return
	}
	_, _, file, _ := clisCapabilityFixture(t)
	link := filepath.Join(t.TempDir(), "link")
	if os.Symlink(file, link) != nil {
		t.Fatal("could not deliver selected final symlink")
	}
	for _, path := range []string{link, t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		if got, err := readClisCapabilityFile(path, 8*1024); err == nil || got != nil {
			t.Fatal("non-regular or missing selected input returned bytes")
		}
	}
}

var _ io.Reader = (*clisCapabilityUnreadInput)(nil)
