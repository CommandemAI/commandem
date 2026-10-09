package githubadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
)

// ValidateMissionPollTarget checks the complete selected envelope, mapping and
// prior baseline before the owner or preview contacts GitHub.
func ValidateMissionPollTarget(target MissionPollTarget) (IssueReadRequest, error) {
	contract, _, err := decodeMissionPollTarget(target)
	if err != nil {
		return IssueReadRequest{}, err
	}
	return issueReadIdentity(contract.Binding), nil
}

// PrepareAcceptedMissionStamp is not acceptance or persistence. The existing
// sync owner must first verify its accepted outcome and fresh authored source.
// Unknown extension value bytes survive, including their internal whitespace.
func PrepareAcceptedMissionStamp(target MissionPollTarget, remote IssueObservation) (json.RawMessage, error) {
	contract, _, err := decodeMissionPollTarget(target)
	if err != nil {
		return nil, err
	}
	if contract.Stamp != nil && contract.Stamp.NodeID != remote.NodeID {
		return nil, errors.New("accepted Mission sync changed the stamped Issue node identity")
	}
	stamp, err := NewMissionSyncStamp(contract.Binding, target.Source, remote)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(target.Binding.Contract, &fields) != nil || fields == nil {
		return nil, errors.New("accepted Mission contract is unreadable")
	}
	fields["mission_sync_stamp"], err = json.Marshal(stamp)
	if err != nil {
		return nil, errors.New("accepted Mission stamp is not encodable")
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		encoded, _ := json.Marshal(key)
		out.Write(encoded)
		out.WriteByte(':')
		out.Write(fields[key])
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}
