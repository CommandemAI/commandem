package main

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

// This receiver is intercepted before normal startup. Invalid invocations stay
// on this path too: they cannot reach incognito recovery, Cobra initialization,
// support migration, provider dispatch or payload logging.
func tryPrivacyRecoveryReceiver(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "__privacy-recovery" {
		return false, 0
	}
	return true, executePrivacyRecoveryReceiver(args, os.Stdin, os.Stdout, os.LookupEnv)
}

func executePrivacyRecoveryReceiver(args []string, input io.Reader, output io.Writer, lookup func(string) (string, bool)) int {
	response := privacyrecovery.Response{SchemaVersion: privacyrecovery.SchemaVersion, Reason: privacyrecovery.InvalidDescriptor}
	write := func() int {
		body, err := privacyrecovery.EncodeResponse(response)
		if err != nil || len(body)+1 > privacyrecovery.MaxWorkerResponseBytes {
			return 1
		}
		body = append(body, '\n')
		n, err := output.Write(body)
		if err != nil || n != len(body) {
			return 1
		}
		return 0
	}
	if len(args) != 2 || args[0] != "__privacy-recovery" {
		_ = write()
		return 2
	}
	op := privacyrecovery.Operation(args[1])
	switch op {
	case privacyrecovery.OperationList, privacyrecovery.OperationPublish,
		privacyrecovery.OperationReview, privacyrecovery.OperationReviewEphemeral:
	default:
		_ = write()
		return 2
	}
	body, err := io.ReadAll(io.LimitReader(input, privacyrecovery.MaxWorkerRequestBytes+1))
	if err != nil || len(body) > privacyrecovery.MaxWorkerRequestBytes {
		return write()
	}
	request, err := privacyrecovery.DecodeRequest(body)
	if err != nil || request.Operation != op {
		return write()
	}
	// The pure reducer branches before any environment or support-root access.
	if op == privacyrecovery.OperationReviewEphemeral {
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		if ctx.Err() != nil {
			response.Reason = privacyrecovery.Deadline
			return write()
		}
		episode, err := privacyrecovery.ReviewEphemeral(*request.Episode, request.ID, *request.ReviewedAt)
		if err == nil && ctx.Err() == nil {
			response.Reason = privacyrecovery.NoReason
			response.Episode = &episode
		} else if ctx.Err() != nil {
			response.Reason = privacyrecovery.Deadline
		}
		return write()
	}
	root, ok := lookup("COMMANDEM_PRIVACY_RECOVERY_ROOT")
	if !ok || root == "" {
		response.Reason = privacyrecovery.UnsafeSource
		return write()
	}
	store := privacyrecovery.Store{Root: root}
	ctx, cancel := context.WithTimeout(context.Background(), privacyrecovery.StoreBudget)
	defer cancel()
	var episode privacyrecovery.Episode
	switch op {
	case privacyrecovery.OperationList:
		response.Episodes, err = store.List(ctx)
	case privacyrecovery.OperationPublish:
		episode, err = store.Publish(ctx, *request.Episode)
	case privacyrecovery.OperationReview:
		episode, err = store.Review(ctx, request.ID, *request.ReviewedAt)
	}
	if err != nil {
		response.Episodes = nil
		response.Reason = privacyrecovery.IOFailed
		var storeErr *privacyrecovery.StoreError
		if errors.As(err, &storeErr) {
			response.Reason = storeErr.Reason
			response.Unknown = storeErr.PersistenceUnknown
		}
	} else {
		response.Reason = privacyrecovery.NoReason
		if op != privacyrecovery.OperationList {
			response.Episode = &episode
		}
	}
	return write()
}
