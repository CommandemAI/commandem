//go:build !darwin && !linux

package privacyreceipt

// No unqualified directory-persistence or unsafe-open fallback.
func defaultOverrideAuditOps() overrideAuditOps { return overrideAuditOps{} }
