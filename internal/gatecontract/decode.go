package gatecontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type envelope struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
}

// DecodeContract decodes the fields understood by this version. Unknown
// additive fields and future schema versions are retained as compatible input;
// callers can still validate the known safety invariants.
func DecodeContract(data []byte) (GateContract, error) {
	if err := checkContractSelectors(data, true); err != nil {
		return GateContract{}, err
	}
	var header envelope
	if err := decodeJSON(data, &header); err != nil {
		return GateContract{}, err
	}
	if header.Format != ContractFormat {
		return GateContract{}, fmt.Errorf("gate contract format %q is not %q", header.Format, ContractFormat)
	}
	if header.SchemaVersion < SchemaVersion {
		return GateContract{}, fmt.Errorf("gate contract schema_version %d is older than supported version %d", header.SchemaVersion, SchemaVersion)
	}
	var contract GateContract
	if err := decodeJSON(data, &contract); err != nil {
		return GateContract{}, err
	}
	return contract, nil
}

func DecodePreflight(data []byte) (GatePreflight, error) {
	var preflight GatePreflight
	if err := decodeJSON(data, &preflight); err != nil {
		return GatePreflight{}, err
	}
	if preflight.SchemaVersion < SchemaVersion {
		return GatePreflight{}, fmt.Errorf("gate preflight schema_version %d is older than supported version %d", preflight.SchemaVersion, SchemaVersion)
	}
	return preflight, nil
}

// DecodeResult projects legacy flat verifier receipts into an explicitly
// non-evidence-backed result when the format discriminator is absent.
func DecodeResult(data []byte) (GateResult, error) {
	var header envelope
	if err := decodeJSON(data, &header); err != nil {
		return GateResult{}, err
	}
	if header.Format == "" {
		return decodeLegacyResult(data)
	}
	if header.Format != ResultFormat {
		return GateResult{}, fmt.Errorf("gate result format %q is not %q", header.Format, ResultFormat)
	}
	if header.SchemaVersion < SchemaVersion {
		return GateResult{}, fmt.Errorf("gate result schema_version %d is older than supported version %d", header.SchemaVersion, SchemaVersion)
	}
	var result GateResult
	if err := decodeJSON(data, &result); err != nil {
		return GateResult{}, err
	}
	return result, nil
}

func decodeLegacyResult(data []byte) (GateResult, error) {
	var legacy struct {
		VerifyFails   int    `json:"verify_fails"`
		TestsRestored int    `json:"tests_restored"`
		VacuousVerify bool   `json:"vacuous_verify"`
		Graded        string `json:"graded"`
	}
	if err := decodeJSON(data, &legacy); err != nil {
		return GateResult{}, err
	}
	status := ResultInconclusive
	detail := "Legacy verifier receipt has no claim-level contract or evidence."
	switch {
	case legacy.TestsRestored > 0:
		status = ResultTampered
		detail = "Legacy receipt reports protected tests were restored after mutation."
	case legacy.VacuousVerify:
		status = ResultVacuous
		detail = "Legacy receipt reports a vacuous verifier."
	case legacy.VerifyFails > 0 || strings.EqualFold(legacy.Graded, "fail") || strings.EqualFold(legacy.Graded, "failed"):
		status = ResultRejected
		detail = "Legacy verifier reported failure without a named completion claim."
	}
	projection := LegacyProjection{
		VerifyFails:   legacy.VerifyFails,
		TestsRestored: legacy.TestsRestored,
		VacuousVerify: legacy.VacuousVerify,
		Graded:        legacy.Graded,
	}
	return GateResult{
		Format:           ResultFormat,
		SchemaVersion:    SchemaVersion,
		ContractID:       "legacy/unknown-contract",
		ContractRevision: "legacy/unknown-revision",
		Status:           status,
		Aggregation:      AggregateAll,
		Claims: []ClaimResult{{
			ClaimID:   "legacy/outcome",
			Statement: "Legacy verifier outcome",
			Status:    status,
			Detail:    detail,
		}},
		Limitations: []string{"The legacy receipt cannot prove which completion claim was tested or which evidence supported it."},
		Legacy:      &projection,
	}, nil
}

func decodeJSON(data []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err == nil {
		return fmt.Errorf("multiple JSON values")
	} else if err != io.EOF {
		return err
	}
	return nil
}

// checkContractSelectors rejects ambiguous members only in the two scopes
// this reader uses for the format/schema/review decision. Unknown additive
// values remain opaque; the unchanged typed decoder handles their syntax and
// all recognized field types. Singleton aliases retain encoding/json behavior.
func checkContractSelectors(data []byte, root bool) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return nil
	} // Preserve existing typed shape checks.
	members := []string{"source", "reviewed", "reviewed_at"}
	path := "/provenance/"
	if root {
		members = []string{"format", "schema_version", "provenance"}
		path = "/"
	}
	seen := make(map[string]bool, len(members))
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return fmt.Errorf("gate contract object member is not a string")
		}
		canonical := ""
		for _, name := range members {
			// encoding/json's foldName explicitly documents equality with
			// bytes.EqualFold, including Unicode SimpleFold (not just ToLower).
			if bytes.EqualFold([]byte(key), []byte(name)) {
				canonical = name
				break
			}
		}
		if canonical != "" {
			if seen[canonical] {
				return fmt.Errorf("gate contract has ambiguous selector %s%s", path, canonical)
			}
			seen[canonical] = true
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return err
		}
		if root && canonical == "provenance" {
			if err := checkContractSelectors(raw, false); err != nil {
				return err
			}
		}
	}
	if token, err = decoder.Token(); err != nil {
		return err
	} else if token != json.Delim('}') {
		return fmt.Errorf("gate contract object is incomplete")
	}
	// The existing decodeJSON requires one-document EOF after this scan.
	return nil
}
