package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentcapabilities"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	clisInspectCapabilitiesFlag = "inspect-capabilities"
	clisCapabilityRequestFlag   = "capability-request"
	clisCapabilityRequestLimit  = 8 * 1024
	clisCapabilityProvenance    = "caller_declared_evidence_not_authenticated"
)

type clisCapabilityRequest struct {
	Scope         agentcapabilities.Scope         `json:"scope"`
	Capability    agentcapabilities.Capability    `json:"capability"`
	Qualification agentcapabilities.Qualification `json:"qualification"`
}

type clisCapabilityObservation struct {
	Format        string                        `json:"format"`
	SchemaVersion int                           `json:"schema_version"`
	Mode          string                        `json:"mode"`
	Request       clisCapabilityRequest         `json:"request"`
	Declaration   agentcapabilities.Declaration `json:"declaration"`
	Claim         agentcapabilities.Claim       `json:"claim"`
	Provenance    string                        `json:"provenance"`
	Authorization string                        `json:"authorization"`
}

// Recognize only an actual clis mode flag, not a spelling used as another
// flag's operand, after --, or on an unrelated verb. Request-only invocations
// are also private invalid inspection modes and must bypass normal startup.
func clisCapabilityInspectionRequested(args []string) bool {
	verb, selected := "", false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "--") {
			name, _, inline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			if name == clisInspectCapabilitiesFlag || name == clisCapabilityRequestFlag {
				selected = true
			}
			if !inline && (name == clisInspectCapabilitiesFlag || name == clisCapabilityRequestFlag || name == "interval") {
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if verb == "" {
			verb = arg
		}
	}
	return selected && (verb == "clis" || verb == "")
}

func clisCapabilityInspectionFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("offline CLI capability inspection", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(clisInspectCapabilitiesFlag, "", "Inspect one explicit capability declaration file; - reads bounded stdin.")
	flags.String(clisCapabilityRequestFlag, "", "Independent exact-scope request file; at most one input may be -.")
	flags.Bool("json", false, "Emit declared evidence metadata; no operation authorization.")
	flags.BoolP("help", "h", false, "Show offline capability inspection usage.")
	return flags
}

func executeClisCapabilityInspection(args []string) int {
	return runClisCapabilityInspection(args, os.Stdin, os.Stdout, os.Stderr)
}

func runClisCapabilityInspection(args []string, input io.Reader, output, diagnostics io.Writer) int {
	flags := clisCapabilityInspectionFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "clis" {
		return clisCapabilityRefusal(diagnostics, "invalid_invocation", 2)
	}
	return clisCapabilityInspectionFromFlags(flags, nil, input, output, diagnostics)
}

// Cobra callers that bypass main/execute must still select the offline path.
// The normal installed-CLI workflow is delegated without changing its handler.
func cmdCLIsWithCapabilityInspection(cmd *cobra.Command, args []string) int {
	if cmd.Flags().Changed(clisCatalogFlag) {
		return clisCatalogFromFlags(cmd.Flags(), args, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	if cmd.Flags().Changed(clisInspectCapabilitiesFlag) || cmd.Flags().Changed(clisCapabilityRequestFlag) {
		return clisCapabilityInspectionFromFlags(cmd.Flags(), args, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	return cmdCLIs(cmd, args)
}

func clisCapabilityInspectionFromFlags(flags *pflag.FlagSet, positionals []string, input io.Reader, output, diagnostics io.Writer) int {
	invalid := len(positionals) != 0 || (!flags.Changed(clisInspectCapabilitiesFlag) && !flags.Changed(clisCapabilityRequestFlag))
	flags.Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case clisInspectCapabilitiesFlag, clisCapabilityRequestFlag, "json", "help":
		default:
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem clis --inspect-capabilities DECLARATION --capability-request REQUEST --json (offline declared evidence; not authenticated; no operation authorization; one input may be -)")
		return 0
	}
	declarationInput, _ := flags.GetString(clisInspectCapabilitiesFlag)
	requestInput, _ := flags.GetString(clisCapabilityRequestFlag)
	jsonOutput, _ := flags.GetBool("json")
	if invalid || !flags.Changed(clisInspectCapabilitiesFlag) || !flags.Changed(clisCapabilityRequestFlag) ||
		declarationInput == "" || requestInput == "" || !jsonOutput || (declarationInput == "-" && requestInput == "-") {
		return clisCapabilityRefusal(diagnostics, "invalid_invocation", 2)
	}
	// Neither preference/provider discovery nor evidence-reference reads occur.
	requestBytes, err := readClisCapabilityInput(requestInput, input, clisCapabilityRequestLimit)
	if err != nil {
		return clisCapabilityRefusal(diagnostics, "input_failed", 1)
	}
	request, err := decodeClisCapabilityRequest(requestBytes)
	if err != nil {
		return clisCapabilityRefusal(diagnostics, "request_invalid", 2)
	}
	declarationBytes, err := readClisCapabilityInput(declarationInput, input, agentcapabilities.MaxDeclarationBytes)
	if err != nil {
		return clisCapabilityRefusal(diagnostics, "input_failed", 1)
	}
	declaration, err := agentcapabilities.Decode(declarationBytes)
	if err != nil {
		return clisCapabilityRefusal(diagnostics, "declaration_invalid", 1)
	}
	claim, err := declaration.Require(request.Scope, request.Capability, request.Qualification)
	if err != nil {
		category := "declaration_invalid"
		switch {
		case errors.Is(err, agentcapabilities.ErrScopeMismatch):
			category = "scope_mismatch"
		case errors.Is(err, agentcapabilities.ErrCapabilityUndeclared):
			category = "capability_undeclared"
		case errors.Is(err, agentcapabilities.ErrNotQualified):
			category = "not_qualified"
		}
		return clisCapabilityRefusal(diagnostics, category, 1)
	}
	response := clisCapabilityObservation{Format: "commandem.cli-capability-inspection", SchemaVersion: 1,
		Mode: "read_only", Request: request, Declaration: declaration, Claim: claim,
		Provenance: clisCapabilityProvenance, Authorization: "none"}
	raw, err := json.Marshal(response)
	if err != nil {
		return clisCapabilityRefusal(diagnostics, "output_failed", 1)
	}
	raw = append(raw, '\n')
	if written, err := output.Write(raw); err != nil || written != len(raw) {
		return clisCapabilityRefusal(diagnostics, "output_failed", 1)
	}
	return 0
}

func clisCapabilityRefusal(diagnostics io.Writer, category string, code int) int {
	fmt.Fprintln(diagnostics, "commandem: capability_inspect", category)
	return code
}

func readClisCapabilityInput(path string, input io.Reader, limit int) ([]byte, error) {
	if path == "-" {
		return readClisCapabilityBytes(input, limit)
	}
	return readClisCapabilityFile(path, limit)
}

func readClisCapabilityBytes(input io.Reader, limit int) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(input, int64(limit)+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("capability input read failed or exceeded its bound")
	}
	return raw, nil
}

// This parser owns only the new independent request grammar. Declaration
// grammar and all metadata admission semantics stay in agentcapabilities.
func decodeClisCapabilityRequest(raw []byte) (clisCapabilityRequest, error) {
	invalid := errors.New("invalid capability inspection request")
	if len(raw) == 0 || len(raw) > clisCapabilityRequestLimit || !utf8.Valid(raw) {
		return clisCapabilityRequest{}, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return clisCapabilityRequest{}, invalid
	}
	var request clisCapabilityRequest
	seen := make(map[string]bool, 3)
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return clisCapabilityRequest{}, invalid
		}
		seen[name] = true
		switch name {
		case "scope":
			request.Scope, err = decodeClisCapabilityScope(decoder)
		case "capability", "qualification":
			var token any
			token, err = decoder.Token()
			value, ok := token.(string)
			if !ok {
				return clisCapabilityRequest{}, invalid
			}
			if name == "capability" {
				request.Capability = agentcapabilities.Capability(value)
			} else {
				request.Qualification = agentcapabilities.Qualification(value)
			}
		default:
			return clisCapabilityRequest{}, invalid
		}
		if err != nil {
			return clisCapabilityRequest{}, invalid
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || len(seen) != 3 {
		return clisCapabilityRequest{}, invalid
	}
	if _, err := decoder.Token(); err != io.EOF || request.Scope.Validate() != nil {
		return clisCapabilityRequest{}, invalid
	}
	known := false
	for _, capability := range agentcapabilities.Capabilities() {
		known = known || capability == request.Capability
	}
	if !known || (request.Qualification != agentcapabilities.FixtureQualification && request.Qualification != agentcapabilities.LiveQualification) {
		return clisCapabilityRequest{}, invalid
	}
	return request, nil
}

func decodeClisCapabilityScope(decoder *json.Decoder) (agentcapabilities.Scope, error) {
	invalid := errors.New("invalid capability inspection scope")
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return agentcapabilities.Scope{}, invalid
	}
	var scope agentcapabilities.Scope
	fields := map[string]*string{"engine": &scope.Engine, "vendor_version": &scope.VendorVersion,
		"transport": &scope.Transport, "protocol_version": &scope.ProtocolVersion,
		"adapter_revision": &scope.AdapterRevision, "profile": &scope.Profile, "platform": &scope.Platform}
	seen := make(map[string]bool, 7)
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		field, exists := fields[name]
		if err != nil || !ok || !exists || seen[name] {
			return agentcapabilities.Scope{}, invalid
		}
		seen[name] = true
		token, err := decoder.Token()
		value, ok := token.(string)
		if err != nil || !ok {
			return agentcapabilities.Scope{}, invalid
		}
		*field = value
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || len(seen) != 7 {
		return agentcapabilities.Scope{}, invalid
	}
	return scope, nil
}
