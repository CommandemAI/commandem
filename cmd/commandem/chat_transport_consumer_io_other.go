//go:build !unix

package main

import "os"

func newConsumerFilePort(*os.File) (*consumerFilePort, error) {
	return nil, consumerError("io")
}
