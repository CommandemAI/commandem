package squadron

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
)

// CoordinatorBindTarget is the exact member and independently verified lane
// selected by the owner. Its confirmation cannot be used for a different pair.
type CoordinatorBindTarget struct {
	MemberID string
	LaneKey  string
}

var ErrBindConfirmationStale = errors.New("squadron changed or the coordinator target differs; preview the binding again")

// PreviewCoordinatorBind returns the precise read-only board snapshot that
// the digest covers. It never performs migration or quarantine.
func (st *Store) PreviewCoordinatorBind(id string, target CoordinatorBindTarget) (*Squadron, string, error) {
	path, err := st.path(id)
	if err != nil {
		return nil, "", err
	}
	if target.MemberID == "" || target.LaneKey == "" {
		return nil, "", errors.New("coordinator binding requires a member and a verified lane")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var board Squadron
	if err := json.Unmarshal(raw, &board); err != nil || board.ID != id {
		return nil, "", errors.New("invalid squadron record")
	}
	return &board, coordinatorBindDigest(raw, target), nil
}

// ConfirmCoordinatorBind invokes apply only while the same board and target
// remain current. It refuses a busy lock instead of writing without one.
// The caller rechecks live target evidence in apply.
func (st *Store) ConfirmCoordinatorBind(id string, target CoordinatorBindTarget, confirmation string, apply func(*Squadron) error) error {
	return st.updateRecord(id, func(s *Squadron, raw []byte) error {
		if target.MemberID == "" || target.LaneKey == "" || coordinatorBindDigest(raw, target) != confirmation {
			return ErrBindConfirmationStale
		}
		return apply(s)
	}, true)
}

func coordinatorBindDigest(raw []byte, target CoordinatorBindTarget) string {
	state := sha256.Sum256(raw)
	subject, _ := json.Marshal(target)
	h := sha256.New()
	_, _ = h.Write([]byte("commandem squadron bind confirmation v1"))
	_, _ = h.Write(state[:])
	_, _ = h.Write(subject)
	return hex.EncodeToString(h.Sum(nil))
}
