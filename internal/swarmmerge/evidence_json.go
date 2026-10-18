package swarmmerge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	evidenceSourceBytes   = 16 << 20
	evidenceTotalBytes    = 32 << 20
	evidenceFrameBytes    = 1 << 20
	evidenceWorkerRows    = 256
	evidenceRunRows       = 4096
	evidenceReceiptFrames = 4096
	evidenceJSONDepth     = 128
	evidenceJSONTokens    = 262144
	// This observer profile follows agents.go's private storeSchemaVersion=2.
	// It cannot rewrite state; future versions stay raw and uninterpreted.
	evidenceAgentsSchema = 2
)

type evidenceBudget struct {
	tokens int
	failed string
}
type evidencePair struct {
	key   string
	value *evidenceNode
}
type evidenceNode struct {
	kind         string
	text         string
	scalarString bool
	start, end   int
	fields       []evidencePair
	items        []*evidenceNode
}

func observeEvidenceBytes(request EvidenceBytesRequest) EvidenceObservation {
	out := EvidenceObservation{}
	inputs := []EvidenceBytesInput{request.Swarm, request.Agents, request.Receipts}
	total := 0
	overflow := false
	for i, in := range inputs {
		s := EvidenceSourceObservation{kind: []string{"swarm", "agents", "receipts"}[i], provided: in.Provided, length: len(in.Bytes), state: "not_provided"}
		if in.Provided {
			s.state = "observed"
			if len(in.Bytes) > evidenceSourceBytes {
				overflow = true
			}
			// Each individual int has already been bounded before aggregate addition.
			if !overflow {
				total += len(in.Bytes)
				if total > evidenceTotalBytes {
					overflow = true
				}
			}
		} else if len(in.Bytes) != 0 {
			s.state = "invalid"
			s.diagnostics = append(s.diagnostics, EvidenceDiagnostic{"bytes_without_provided", -1})
		}
		out.sources = append(out.sources, s)
	}
	if overflow {
		out.failBudget("input_byte_limit")
		return out
	}
	// All requested byte lengths are admitted before copying or hashing any payload.
	for i, in := range inputs {
		if in.Provided {
			out.sources[i].raw = string(in.Bytes)
			sum := sha256.New()
			_, _ = io.WriteString(sum, out.sources[i].raw)
			out.sources[i].digest = hex.EncodeToString(sum.Sum(nil))
		}
	}
	budget := &evidenceBudget{}
	for i := range out.sources {
		s := &out.sources[i]
		if !s.provided {
			continue
		}
		if i == 2 {
			observeReceiptFrames(s, budget)
		} else {
			observeEvidenceEnvelope(s, budget)
		}
		if budget.failed != "" {
			out.failBudget(budget.failed)
			break
		}
	}
	return out
}

func (o *EvidenceObservation) failBudget(code string) {
	o.diagnostics = append(o.diagnostics, EvidenceDiagnostic{code, -1})
	for i := range o.sources {
		s := &o.sources[i]
		s.rows = nil
		s.schemaKnown = false
		if s.provided {
			s.state = "limit"
			s.diagnostics = append(s.diagnostics, EvidenceDiagnostic{code, -1})
		}
	}
}
func evidenceFinding(s *EvidenceSourceObservation, code string, row int) {
	s.diagnostics = append(s.diagnostics, EvidenceDiagnostic{code, row})
}

func observeEvidenceEnvelope(s *EvidenceSourceObservation, b *evidenceBudget) {
	n, why := parseEvidenceJSON(s.raw, b)
	if why != "" {
		s.state = "invalid"
		evidenceFinding(s, why, -1)
		return
	}
	if n.kind != "object" {
		s.state = "invalid"
		evidenceFinding(s, "envelope_not_object", -1)
		return
	}
	keys := []string{"schema_version", "id", "workers"}
	arrayKey := "workers"
	ceiling := 1
	rowLimit := evidenceWorkerRows
	if s.kind == "agents" {
		keys = []string{"schema_version", "runs"}
		arrayKey = "runs"
		ceiling = evidenceAgentsSchema
		rowLimit = evidenceRunRows
	}
	if criticalAlias(n, keys) {
		s.state = "invalid"
		evidenceFinding(s, "noncanonical_critical_key", -1)
		return
	}
	version := 0
	if v := n.field("schema_version"); v != nil {
		if v.kind != "number" || !canonicalSchema(v.text) {
			s.state = "invalid"
			evidenceFinding(s, "invalid_schema", -1)
			return
		}
		parsed, err := strconv.Atoi(v.text)
		if err != nil {
			s.state = "invalid"
			evidenceFinding(s, "invalid_schema", -1)
			return
		}
		version = parsed
	}
	s.schema = version
	s.schemaKnown = true
	if physical := n.field(arrayKey); physical != nil && physical.kind == "array" && len(physical.items) > rowLimit {
		b.failed = "record_count_limit"
		return
	}
	if version > ceiling {
		s.state = "unsupported"
		evidenceFinding(s, "unsupported_schema", -1)
		return
	}
	if s.kind == "swarm" {
		id := n.field("id")
		if id == nil || id.kind != "string" || !id.scalarString {
			s.state = "invalid"
			evidenceFinding(s, "invalid_swarm_id", -1)
			return
		}
	}
	rows := n.field(arrayKey)
	if rows == nil {
		evidenceFinding(s, "array_missing", -1)
		return
	}
	if rows.kind != "array" {
		s.state = "invalid"
		evidenceFinding(s, "array_not_array", -1)
		return
	}
	if len(rows.items) > rowLimit {
		b.failed = "record_count_limit"
		return
	}
	rowKeys := []string{"id", "project", "run_id", "branch"}
	if s.kind == "agents" {
		rowKeys = []string{"run_id", "project", "swarm_id", "swarm_worker", "worktree_branch"}
	}
	for i, v := range rows.items {
		row := EvidenceRow{raw: s.raw[v.start:v.end], start: v.start, end: v.end, payloadEnd: v.end}
		extractEvidenceIdentity(&row, v, rowKeys, i)
		s.rows = append(s.rows, row)
	}
}
func (n *evidenceNode) field(key string) *evidenceNode {
	for _, p := range n.fields {
		if p.key == key {
			return p.value
		}
	}
	return nil
}
func canonicalSchema(s string) bool {
	if s == "0" {
		return true
	}
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return false
	}
	for _, c := range s[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func criticalAlias(n *evidenceNode, keys []string) bool {
	for _, p := range n.fields {
		for _, key := range keys {
			if strings.EqualFold(p.key, key) && p.key != key {
				return true
			}
		}
	}
	return false
}
func extractEvidenceIdentity(row *EvidenceRow, n *evidenceNode, keys []string, index int) {
	if n.kind != "object" {
		row.diagnostics = append(row.diagnostics, EvidenceDiagnostic{"row_not_object", index})
		return
	}
	if criticalAlias(n, keys) {
		row.diagnostics = append(row.diagnostics, EvidenceDiagnostic{"noncanonical_critical_key", index})
		return
	}
	values := map[string]string{}
	for _, key := range keys {
		v := n.field(key)
		if v == nil {
			continue
		}
		if v.kind != "string" || !v.scalarString {
			row.diagnostics = append(row.diagnostics, EvidenceDiagnostic{"invalid_identity:" + key, index})
			return
		}
		values[key] = v.text
	}
	row.identities = values
}

func observeReceiptFrames(s *EvidenceSourceObservation, b *evidenceBudget) {
	start := 0
	index := 0
	for start < len(s.raw) {
		rel := strings.IndexByte(s.raw[start:], '\n')
		terminated := rel >= 0
		payloadEnd := len(s.raw)
		end := payloadEnd
		if terminated {
			payloadEnd = start + rel
			end = payloadEnd + 1
		}
		if index >= evidenceReceiptFrames {
			b.failed = "record_count_limit"
			return
		}
		if end-start > evidenceFrameBytes {
			b.failed = "receipt_frame_limit"
			return
		}
		row := EvidenceRow{raw: s.raw[start:end], start: start, end: end, payloadEnd: payloadEnd, terminated: terminated}
		payload := s.raw[start:payloadEnd]
		if !terminated {
			row.diagnostics = append(row.diagnostics, EvidenceDiagnostic{"unterminated_frame", index})
			s.state = "invalid"
		}
		if strings.Trim(payload, " \t\r\n") == "" {
			row.diagnostics = append(row.diagnostics, EvidenceDiagnostic{"blank_frame", index})
		} else {
			n, why := parseEvidenceJSON(payload, b)
			if why != "" {
				row.diagnostics = append(row.diagnostics, EvidenceDiagnostic{why, index})
				s.state = "invalid"
			} else if terminated {
				extractEvidenceIdentity(&row, n, []string{"run_id", "project", "swarm_id", "swarm_worker", "branch"}, index)
			}
		}
		s.rows = append(s.rows, row)
		if b.failed != "" {
			return
		}
		start = end
		index++
	}
}

func parseEvidenceJSON(raw string, b *evidenceBudget) (*evidenceNode, string) {
	if !utf8.ValidString(raw) {
		return nil, "invalid_utf8"
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	n, why := parseEvidenceValue(d, raw, b, 0)
	if why != "" {
		return nil, why
	}
	_, _, _, why = evidenceToken(d, raw, b)
	if why == "eof" {
		return n, ""
	}
	if why == "" {
		return nil, "trailing_json"
	}
	return nil, why
}
func evidenceToken(d *json.Decoder, raw string, b *evidenceBudget) (json.Token, int, int, string) {
	from := int(d.InputOffset())
	token, err := d.Token()
	if err == io.EOF {
		return nil, from, from, "eof"
	}
	if err != nil {
		return nil, from, int(d.InputOffset()), "invalid_json"
	}
	if b.tokens >= evidenceJSONTokens {
		b.failed = "json_token_limit"
		return nil, from, int(d.InputOffset()), b.failed
	}
	b.tokens++
	start := from
	for start < len(raw) && (raw[start] == ' ' || raw[start] == '\t' || raw[start] == '\r' || raw[start] == '\n' || raw[start] == ',' || raw[start] == ':') {
		start++
	}
	return token, start, int(d.InputOffset()), ""
}
func parseEvidenceValue(d *json.Decoder, raw string, b *evidenceBudget, depth int) (*evidenceNode, string) {
	token, start, end, why := evidenceToken(d, raw, b)
	if why != "" {
		return nil, why
	}
	n := &evidenceNode{start: start, end: end}
	switch v := token.(type) {
	case json.Delim:
		if v != '{' && v != '[' {
			return nil, "invalid_json"
		}
		depth++
		if depth > evidenceJSONDepth {
			b.failed = "json_depth_limit"
			return nil, b.failed
		}
		if v == '{' {
			n.kind = "object"
			seen := map[string]bool{}
			for d.More() {
				key, ks, ke, why := evidenceToken(d, raw, b)
				if why != "" {
					return nil, why
				}
				text, ok := key.(string)
				if !ok || !evidenceScalarString(raw[ks:ke]) {
					return nil, "invalid_object_key"
				}
				if seen[text] {
					return nil, "duplicate_json_key"
				}
				seen[text] = true
				value, why := parseEvidenceValue(d, raw, b, depth)
				if why != "" {
					return nil, why
				}
				n.fields = append(n.fields, evidencePair{text, value})
			}
		} else {
			n.kind = "array"
			for d.More() {
				value, why := parseEvidenceValue(d, raw, b, depth)
				if why != "" {
					return nil, why
				}
				n.items = append(n.items, value)
			}
		}
		closing, _, ce, why := evidenceToken(d, raw, b)
		if why != "" {
			return nil, why
		}
		want := json.Delim('}')
		if v == '[' {
			want = ']'
		}
		if closing != want {
			return nil, "invalid_json"
		}
		n.end = ce
	case string:
		n.kind = "string"
		n.text = v
		n.scalarString = evidenceScalarString(raw[start:end])
	case json.Number:
		n.kind = "number"
		n.text = string(v)
	case bool:
		n.kind = "bool"
	case nil:
		n.kind = "null"
	default:
		return nil, "invalid_json"
	}
	return n, ""
}

// encoding/json replaces unpaired surrogate escapes. Critical text must not
// silently acquire that replacement identity. Ordinary unknown string VALUES
// stay raw; all object keys are validated before decoded-key comparisons.
func evidenceScalarString(raw string) bool {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return false
	}
	for i := 1; i < len(raw)-1; i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw)-1 {
			return false
		}
		if raw[i] != 'u' {
			continue
		}
		if i+4 >= len(raw) {
			return false
		}
		v, err := strconv.ParseUint(raw[i+1:i+5], 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if v >= 0xD800 && v <= 0xDBFF {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			low, err := strconv.ParseUint(raw[i+3:i+7], 16, 16)
			if err != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		} else if v >= 0xDC00 && v <= 0xDFFF {
			return false
		}
	}
	return true
}
