package chattransport

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const SubmissionEncoding = "chattransport-submit-json-v1"

// PreparedSubmission is a local preparation result, not an admission receipt.
// Persist these exact bytes before Submit. Recovered intents must already be
// fixed points of this codec; preparing them again must not silently change
// the bytes or digest of an uncertain prior admission.
type PreparedSubmission struct {
	Encoding   string
	Payload    json.RawMessage
	Digest     string
	FrameBytes int
}

// PrepareSubmission shares Submit's actual frame encoder and decoder without
// making an RPC. Compact alone is insufficient: a codec may also escape string
// bytes. Frame limits include the real generation/ordinal metadata and newline.
func PrepareSubmission(limits Limits, generation, ordinal uint64, payload json.RawMessage) (PreparedSubmission, error) {
	limits, err := limits.normalized()
	if err != nil {
		return PreparedSubmission{}, err
	}
	if generation == 0 {
		return PreparedSubmission{}, problem(ErrGeneration)
	}
	if ordinal == 0 {
		return PreparedSubmission{}, problem(ErrOrdinal)
	}
	if !validPayload(payload, limits.CommandBytes) {
		return PreparedSubmission{}, problem(ErrFrame)
	}
	roundTrip := func(input json.RawMessage) (json.RawMessage, int, error) {
		var encoded bytes.Buffer
		if err := writeFrame(&encoded, frame{Kind: "submit", Generation: generation, Ordinal: ordinal, Payload: input}, limits.FrameBytes); err != nil {
			return nil, 0, err
		}
		size := encoded.Len()
		decoded, err := readFrame(bufio.NewReader(&encoded), limits.FrameBytes)
		if err != nil {
			return nil, 0, err
		}
		return decoded.Payload, size, nil
	}
	prepared, _, err := roundTrip(payload)
	if err != nil {
		return PreparedSubmission{}, err
	}
	if !validPayload(prepared, limits.CommandBytes) {
		return PreparedSubmission{}, problem(ErrFrame)
	}
	checked, size, err := roundTrip(prepared)
	if err != nil {
		return PreparedSubmission{}, err
	}
	if !bytes.Equal(checked, prepared) {
		return PreparedSubmission{}, problem(ErrFrame)
	}
	digest := sha256.Sum256(prepared)
	return PreparedSubmission{Encoding: SubmissionEncoding, Payload: prepared, Digest: hex.EncodeToString(digest[:]), FrameBytes: size}, nil
}
