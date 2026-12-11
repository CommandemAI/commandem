package agents

import (
	"crypto/sha256"
	"encoding/hex"
)

// commandDigestUnsalted is what an unsalted audit hash would be, so a test can
// show the stored digest differs from it.
func commandDigestUnsalted(command string) (string, int) {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:8]), len(command)
}
