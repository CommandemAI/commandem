package sessiongraph

import (
	"bufio"
	"context"
	"io"
)

// ConversationScanner is the record interface shared with bufio.Scanner.
// Existing readers keep their scanner; exact-session search opts into the
// bounded record scanner below so one oversized record cannot hide later turns.
type ConversationScanner interface {
	Scan() bool
	Bytes() []byte
	Err() error
}

// ConversationOmissions describes physical JSONL records that were drained
// without parsing. Their logical turn positions cannot be known from framing.
type ConversationOmissions struct {
	OversizedRecords         int64   `json:"oversized_records"`
	RecordPositions          []int64 `json:"record_positions"`
	RecordPositionsTruncated bool    `json:"record_positions_truncated,omitempty"`
	LogicalTurnPositions     string  `json:"logical_turn_positions"`
}

const maxOmissionPositions = 1000

// ConversationRecordScanner retains at most the existing per-record limit and
// drains the rest of an oversized record in fixed-size chunks. Positions are
// one-based physical records, including blank/malformed records. No record
// content is kept in omission metadata.
type ConversationRecordScanner struct {
	reader    *bufio.Reader
	limit     int
	buffer    []byte
	position  int64
	done      bool
	err       error
	omissions ConversationOmissions
	ctx       context.Context
}

func NewConversationRecordScanner(r io.Reader, limit int) *ConversationRecordScanner {
	return NewConversationRecordScannerContext(context.Background(), r, limit)
}

func NewConversationRecordScannerContext(ctx context.Context, r io.Reader, limit int) *ConversationRecordScanner {
	return &ConversationRecordScanner{reader: bufio.NewReaderSize(r, 64*1024), limit: limit, ctx: ctx}
}

func (s *ConversationRecordScanner) Scan() bool {
	if !s.checkContext() {
		return false
	}
	for !s.done {
		s.position++
		s.buffer = s.buffer[:0]
		oversized, sawBytes := false, false
		for {
			if !s.checkContext() {
				return false
			}
			part, err := s.reader.ReadSlice('\n')
			if !s.checkContext() {
				return false
			}
			sawBytes = sawBytes || len(part) > 0
			newline := len(part) > 0 && part[len(part)-1] == '\n'
			if !oversized {
				size := len(s.buffer) + len(part)
				if size > s.limit || (!newline && size >= s.limit) {
					oversized = true
					s.buffer = s.buffer[:0]
				} else {
					s.buffer = append(s.buffer, part...)
				}
			}
			if err == bufio.ErrBufferFull {
				continue
			}
			if err != nil {
				s.done = true
				if err != io.EOF {
					s.err = err
				}
			}
			if oversized {
				s.omissions.OversizedRecords++
				s.omissions.LogicalTurnPositions = "unknown"
				if len(s.omissions.RecordPositions) < maxOmissionPositions {
					s.omissions.RecordPositions = append(s.omissions.RecordPositions, s.position)
				} else {
					s.omissions.RecordPositionsTruncated = true
				}
				break // continue at the next physical record, without recursion
			}
			if !sawBytes {
				return false
			}
			if newline {
				s.buffer = s.buffer[:len(s.buffer)-1]
			}
			if len(s.buffer) > 0 && s.buffer[len(s.buffer)-1] == '\r' {
				s.buffer = s.buffer[:len(s.buffer)-1]
			}
			return true
		}
	}
	return false
}

func (s *ConversationRecordScanner) checkContext() bool {
	if err := s.ctx.Err(); err != nil {
		s.done, s.err = true, err
		return false
	}
	return true
}

func (s *ConversationRecordScanner) Bytes() []byte { return s.buffer }
func (s *ConversationRecordScanner) Err() error    { return s.err }

func (s *ConversationRecordScanner) Omissions() *ConversationOmissions {
	if s.omissions.OversizedRecords == 0 {
		return nil
	}
	return &s.omissions
}
