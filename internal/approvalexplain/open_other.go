//go:build !darwin && !linux

// Fail closed until this platform's descriptor safety is qualified.
package approvalexplain

import "os"

func openRegularAt(_, _ string) (*os.File, error) { return nil, errUnsupported }
