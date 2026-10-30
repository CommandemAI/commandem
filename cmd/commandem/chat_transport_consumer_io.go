package main

import (
	"io"
	"os"
	"sync"
)

// checkpoint-v1 exclusively owns/transfers its stdio endpoints. On Unix a
// duplicate shares the original open-file-description flags: nonblocking mode
// is intentionally not isolated from another descriptor for that same stream.
// Legacy attach never enters this path. Generic closers are the owned test port.
func ownConsumerEndpoints(stdin io.Reader, stdout io.Writer) (io.ReadCloser, io.WriteCloser, error) {
	input, ok := stdin.(io.ReadCloser)
	if !ok {
		return nil, nil, consumerError("io")
	}
	output, ok := stdout.(io.WriteCloser)
	if !ok {
		return nil, nil, consumerError("io")
	}
	if file, ok := stdin.(*os.File); ok {
		owned, err := newConsumerFilePort(file)
		if err != nil {
			input.Close()
			output.Close()
			return nil, nil, consumerError("io")
		}
		input = owned
	}
	if file, ok := stdout.(*os.File); ok {
		owned, err := newConsumerFilePort(file)
		if err != nil {
			input.Close()
			output.Close()
			return nil, nil, consumerError("io")
		}
		output = owned
	}
	return input, output, nil
}

type consumerFilePort struct {
	*os.File
	original  *os.File
	closeOnce sync.Once
	closeErr  error
}

func (p *consumerFilePort) Close() error {
	p.closeOnce.Do(func() {
		p.closeErr = p.File.Close()
		if err := p.original.Close(); p.closeErr == nil {
			p.closeErr = err
		}
	})
	return p.closeErr
}
