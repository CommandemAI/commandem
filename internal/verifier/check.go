package verifier

import (
	"crypto/sha256"
	"encoding/hex"
)

// Revision identifies the exact check an acceptance applies to: the contract
// revision, or a hash of an ad hoc command. "" means it cannot be accepted.
func (c Check) Revision() string {
	switch {
	case c.Contract != nil:
		r, err := c.Contract.ComputeRevision()
		if err != nil {
			return ""
		}
		return r
	case c.Command != "":
		sum := sha256.Sum256([]byte("command\x00" + c.Command))
		return hex.EncodeToString(sum[:])
	}
	return ""
}

// HasCheck reports whether anything is bound to judge the work.
func (c Check) HasCheck() bool { return c.Contract != nil || c.Command != "" }
