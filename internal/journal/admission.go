package journal

import (
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/support"
	"log"
)

type SubjectPrivacy uint8

const (
	SubjectPrivacyUnknown SubjectPrivacy = iota
	SubjectPersistent
	SubjectPrivate
)

type SubjectAdmission func(context.Context, Subject) (SubjectPrivacy, error)

var ErrSubjectPrivacyUnknown = errors.New("journal subject privacy is unknown; no event recorded")
var ErrSubjectPrivate = errors.New("journal subject uses private retention; no event recorded")

// The resolver belongs to the trusted producer/CLI adapter. A value in an event
// or current process environment is not classification of the subject run.
func (j *Journal) admitBusiness(ctx context.Context, es []Event) error {
	seen := map[Subject]bool{}
	for _, e := range es {
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.Type == SegmentOpened || e.Type == TornTail {
			continue
		}
		if seen[e.Subject] {
			continue
		}
		seen[e.Subject] = true
		if j.AdmitSubject == nil {
			return ErrSubjectPrivacyUnknown
		}
		privacy, err := j.AdmitSubject(ctx, e.Subject)
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if err != nil {
			return fmt.Errorf("%w: resolver failed", ErrSubjectPrivacyUnknown)
		}
		switch privacy {
		case SubjectPersistent:
		case SubjectPrivate:
			return errors.Join(ErrSuppressedIncognito, ErrSubjectPrivate)
		default:
			return ErrSubjectPrivacyUnknown
		}
	}
	return nil
}

type Refusal struct {
	Operation string `json:"operation"`
	Code      string `json:"code"`
}

func (j *Journal) reportRefusal(err error) { j.reportRefusalFor("append", err) }
func (j *Journal) reportRefusalFor(operation string, err error) {
	if err == nil {
		return
	}
	code := "io_error"
	switch {
	case errors.Is(err, ErrSubjectPrivate):
		code = "private_subject"
	case errors.Is(err, ErrSubjectPrivacyUnknown):
		code = "privacy_unknown"
	case errors.Is(err, ErrSuppressedIncognito):
		code = "private_process"
	case errors.Is(err, ErrTestOrigin), errors.Is(err, support.ErrTestWritesRealSupportDir):
		code = "harness_origin"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		code = "canceled"
	case errors.Is(err, ErrInvalidEvent), errors.Is(err, ErrUnknownType), errors.Is(err, ErrReservedType), errors.Is(err, ErrProofNotSupported):
		code = "invalid_event"
	case errors.Is(err, ErrLockBusy):
		code = "lock_busy"
	case errors.Is(err, ErrLockUnavailable):
		code = "lock_unavailable"
	case errors.Is(err, ErrSyncMayPersist):
		code = "sync_uncertain"
	}
	switch operation {
	case "append", "enable", "repair":
	default:
		operation = "write"
	}
	r := Refusal{Operation: operation, Code: code}
	if j.RefusalSink != nil {
		j.RefusalSink(r)
		return
	}
	// Existing stderr diagnostics only, no journal write or new state file. Never
	// pass err.Error(), payload, reason, subject IDs or paths to this default sink.
	log.Printf("commandem: journal %s refused (%s)", r.Operation, r.Code)
}
