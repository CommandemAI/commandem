//go:build !darwin && !linux

package memory

import "os"

func embeddingHelperSupported() bool { return false }

func openEmbeddingHelper(string) (*os.File, error) { return nil, ErrEmbeddingSpaceUnavailable }
