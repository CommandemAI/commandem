package chatarchive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

type fileIdentity struct {
	Device       uint64 `json:"device"`
	Inode        uint64 `json:"inode"`
	BirthSeconds int64  `json:"birth_seconds,omitempty"`
	BirthNanos   int64  `json:"birth_nanos,omitempty"`
}
type sourceFile struct {
	file     *os.File
	root     *os.Root
	rootPath string
	parents  []pathIdentity
	identity fileIdentity
	initial  os.FileInfo
}
type pathIdentity struct {
	name string
	info os.FileInfo
}

func (s *sourceFile) close() { s.file.Close(); s.root.Close() }
func (s *sourceFile) recheck() error {
	for _, p := range s.parents {
		info, err := s.root.Lstat(p.name)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, p.info) {
			return fail("stale_source")
		}
	}
	rootNow, err := os.Lstat(s.rootPath)
	if err != nil || rootNow.Mode()&os.ModeSymlink != 0 {
		return fail("stale_source")
	}
	rootFD, err := s.root.Stat(".")
	if err != nil || !os.SameFile(rootNow, rootFD) {
		return fail("stale_source")
	}
	info, err := s.file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(s.initial, info) {
		return fail("stale_source")
	}
	return nil
}

type readBudget struct {
	ctx      context.Context
	input    io.ReaderAt
	limits   limits
	work     Work
	reserved int64
	observe  func(int)
}

func newBudget(ctx context.Context, input io.ReaderAt, l limits, observe func(int)) *readBudget {
	return &readBudget{ctx: ctx, input: input, limits: l, observe: observe}
}
func (b *readBudget) reserve(n int64) error {
	if n < 0 || n > b.limits.physical-b.work.BytesRead {
		return fail("read_budget")
	}
	b.reserved = n
	return nil
}
func (b *readBudget) readAt(dst []byte, offset int64) error {
	if b.ctx.Err() != nil {
		return fail("cancelled")
	}
	if offset < 0 || int64(len(dst)) > b.limits.physical-b.work.BytesRead-b.reserved {
		return fail("read_budget")
	}
	n, err := b.input.ReadAt(dst, offset)
	b.work.BytesRead += int64(n)
	if b.observe != nil {
		b.observe(n)
	}
	if b.ctx.Err() != nil {
		return fail("cancelled")
	}
	if n != len(dst) || err != nil {
		return fail("source_changed")
	}
	return nil
}
func hashBytes(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// previousRecord scans fixed reverse blocks into a reusable one-record arena.
// It returns the complete raw record INCLUDING its terminating newline; it
// never concatenates a growing heap slice or allocates a whole source tail.
func previousRecord(b *readBudget, end int64, arena []byte) ([]byte, int64, error) {
	if end <= 0 {
		return nil, 0, fail("invalid_boundary")
	}
	used := 0
	position := end
	first := true
	block := make([]byte, b.limits.block)
	for position > 0 {
		n := b.limits.block
		if n > position {
			n = position
		}
		start := position - n
		part := block[:n]
		if err := b.readAt(part, start); err != nil {
			return nil, 0, err
		}
		searchable := part
		if first {
			if part[len(part)-1] != '\n' {
				return nil, 0, fail("invalid_boundary")
			}
			searchable = part[:len(part)-1]
			first = false
		}
		at := bytes.LastIndexByte(searchable, '\n')
		suffix := part
		if at >= 0 {
			suffix = part[at+1:]
		}
		if used+len(suffix) > len(arena) {
			return nil, 0, fail("record_oversized")
		}
		copy(arena[len(arena)-used-len(suffix):], suffix)
		used += len(suffix)
		if at >= 0 {
			return arena[len(arena)-used:], start + int64(at) + 1, nil
		}
		position = start
	}
	return arena[len(arena)-used:], 0, nil
}

func initialTail(b *readBudget, size int64) (int64, *witness, error) {
	if size == 0 {
		return 0, nil, nil
	}
	arena := make([]byte, b.limits.record)
	used := 0
	position := size
	block := make([]byte, b.limits.block)
	for position > 0 {
		n := b.limits.block
		if n > position {
			n = position
		}
		start := position - n
		part := block[:n]
		if err := b.readAt(part, start); err != nil {
			return 0, nil, err
		}
		at := bytes.LastIndexByte(part, '\n')
		suffix := part
		if at >= 0 {
			suffix = part[at+1:]
		}
		if used+len(suffix) > len(arena) {
			return 0, nil, fail("record_oversized")
		}
		copy(arena[len(arena)-used-len(suffix):], suffix)
		used += len(suffix)
		if at >= 0 {
			ceiling := start + int64(at) + 1
			if used == 0 {
				return ceiling, nil, nil
			}
			return ceiling, &witness{Kind: "tail", Start: ceiling, End: size, Digest: hashBytes(arena[len(arena)-used:])}, nil
		}
		position = start
	}
	return 0, &witness{Kind: "tail", Start: 0, End: size, Digest: hashBytes(arena[len(arena)-used:])}, nil
}

func initialHeader(b *readBudget, size int64) (*witness, error) {
	if size == 0 {
		return nil, nil
	}
	n := b.limits.header
	if n > size {
		n = size
	}
	raw := make([]byte, n)
	if err := b.readAt(raw, 0); err != nil {
		return nil, err
	}
	end := bytes.IndexByte(raw, '\n')
	if end < 0 {
		return nil, fail("header_probe_limit")
	}
	return &witness{Kind: "header", Start: 0, End: int64(end + 1), Digest: hashBytes(raw[:end+1])}, nil
}
