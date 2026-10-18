package swarmmerge

// EvidenceBytesInput is caller-supplied data, not a file observation. Provided
// distinguishes absent input from supplied empty bytes. No path is resolved.
type EvidenceBytesInput struct {
	Provided bool
	Bytes    []byte
}

type EvidenceBytesRequest struct{ Swarm, Agents, Receipts EvidenceBytesInput }

// EvidenceDiagnostic identifies an observation limitation, not a run verdict.
type EvidenceDiagnostic struct {
	Code string
	Row  int
}

// EvidenceObservation owns immutable snapshots. It has no admission authority.
type EvidenceObservation struct {
	sources     []EvidenceSourceObservation
	diagnostics []EvidenceDiagnostic
}

func (o EvidenceObservation) Sources() []EvidenceSourceObservation {
	return append([]EvidenceSourceObservation(nil), o.sources...)
}
func (o EvidenceObservation) Diagnostics() []EvidenceDiagnostic {
	return append([]EvidenceDiagnostic(nil), o.diagnostics...)
}

type EvidenceSourceObservation struct {
	kind, raw, digest, state string
	provided                 bool
	length, schema           int
	schemaKnown              bool
	rows                     []EvidenceRow
	diagnostics              []EvidenceDiagnostic
}

func (s EvidenceSourceObservation) Kind() string        { return s.kind }
func (s EvidenceSourceObservation) Provided() bool      { return s.provided }
func (s EvidenceSourceObservation) Length() int         { return s.length }
func (s EvidenceSourceObservation) Raw() string         { return s.raw }
func (s EvidenceSourceObservation) SHA256() string      { return s.digest }
func (s EvidenceSourceObservation) State() string       { return s.state }
func (s EvidenceSourceObservation) Schema() (int, bool) { return s.schema, s.schemaKnown }
func (s EvidenceSourceObservation) Rows() []EvidenceRow { return append([]EvidenceRow(nil), s.rows...) }
func (s EvidenceSourceObservation) Diagnostics() []EvidenceDiagnostic {
	return append([]EvidenceDiagnostic(nil), s.diagnostics...)
}

// EvidenceRow retains a physical array element or JSONL frame. JSONL End
// includes LF when present; PayloadEnd excludes LF but preserves original CR.
// Identity text is observed canonical source text, never a provenance join.
type EvidenceRow struct {
	raw                    string
	start, end, payloadEnd int
	terminated             bool
	identities             map[string]string
	diagnostics            []EvidenceDiagnostic
}

func (r EvidenceRow) Raw() string                         { return r.raw }
func (r EvidenceRow) Start() int                          { return r.start }
func (r EvidenceRow) End() int                            { return r.end }
func (r EvidenceRow) PayloadEnd() int                     { return r.payloadEnd }
func (r EvidenceRow) Terminated() bool                    { return r.terminated }
func (r EvidenceRow) Identity(name string) (string, bool) { v, ok := r.identities[name]; return v, ok }
func (r EvidenceRow) Diagnostics() []EvidenceDiagnostic {
	return append([]EvidenceDiagnostic(nil), r.diagnostics...)
}

// ObserveEvidenceBytes observes bounded supplied data only. It never opens a
// file, evaluates a gate, chooses a winning run/receipt or certifies a head.
func ObserveEvidenceBytes(request EvidenceBytesRequest) EvidenceObservation {
	return observeEvidenceBytes(request)
}
