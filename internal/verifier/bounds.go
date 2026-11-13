package verifier

import "time"

const (
	defaultArmTimeout = 120 * time.Second
	defaultWall       = 20 * time.Minute
	defaultOutputCap  = 1 << 20
	// excerptBytes bounds what a record keeps of an arm's output.
	excerptBytes = 2048
)

// Bound hit values recorded in Record.Bounds.Hit.
const (
	hitNone       = "none"
	hitArmTimeout = "arm_timeout"
	hitWall       = "wall"
)

func (b Bounds) armTimeout() time.Duration {
	if b.ArmTimeout > 0 {
		return b.ArmTimeout
	}
	return defaultArmTimeout
}

func (b Bounds) outputCap() int {
	if b.OutputCap > 0 {
		return b.OutputCap
	}
	return defaultOutputCap
}

func (b Bounds) wall() time.Duration {
	if b.Wall > 0 {
		return b.Wall
	}
	return defaultWall
}
