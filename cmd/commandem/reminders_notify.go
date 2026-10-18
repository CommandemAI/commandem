package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
)

// Separate from attention diffing: due reminders are explicit subscribed events,
// not a project entering attention. No watcher is installed or started by Add.
func runOwnedReminderWatcher(ctx context.Context, interval time.Duration, s *agentreminders.Store, check agentreminders.OwnershipCheck, send notifySender, now func() time.Time) {
	if interval <= 0 {
		return
	}
	sweep := func() {
		if ctx.Err() != nil {
			return
		}
		_, err := s.DeliverDueContext(ctx, now(), check, func(r agentreminders.Reminder) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return send(r.Project, ownedReminderBody(r))
		})
		if err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "commandem: owned reminder delivery state: %v\n", err)
		}
	}
	sweep()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}

// Capture only the owned watcher's context; attention/directive notifications
// keep the legacy sender contract and platform skip behavior.
func ownedReminderNotificationSender(ctx context.Context) notifySender {
	return func(project, reason string) error { return sendOwnedNotification(ctx, project, reason) }
}

// Attention owns the command lifetime. Stop and join its owned-reminder
// companion before returning, without cancelling the original caller context.
func runNotifyWithOwnedWatcher(ctx context.Context, owned func(context.Context), attention func(context.Context) int) int {
	childCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		owned(childCtx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	return attention(ctx)
}
