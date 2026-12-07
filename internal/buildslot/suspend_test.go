package buildslot

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSuspendResumeUsesAdmissionAndOriginalDescriptor(t *testing.T) {
	t.Setenv(EnvSlotSupportDir, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := Request{N: func() int { return 1 }, Label: "vm"}
	h, err := AcquireWith(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	fd := h.File()
	if err := h.Suspend(); err != nil {
		t.Fatal(err)
	}
	other, err := AcquireWith(ctx, Request{N: req.N, Label: "go"})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	resumeCtx, stop := context.WithCancel(ctx)
	req.Resume = h
	req.OnWait = func([]SlotState, int) { stop() }
	if _, err := AcquireWith(resumeCtx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("resume bypassed contender or cancellation: %v", err)
	}
	other.Release()
	req.OnWait = nil
	// Resume must also honor the resource gate, not just available capacity.
	req.ResourcePolicy = &ResourcePolicy{}
	req.SampleMachine = func(context.Context) MachineSample { return MachineSample{} }
	resourceCtx, stopResource := context.WithCancel(ctx)
	defer stopResource()
	req.OnResourceHold = func(_ MachineSample, reason string) {
		if reason != "" {
			stopResource()
		}
	}
	if _, err := AcquireWith(resourceCtx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("resume bypassed resource admission: %v", err)
	}
	req.ResourcePolicy = nil
	resumed, err := AcquireWith(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if resumed != h || resumed.File() != fd {
		t.Fatal("resume replaced the inherited lock descriptor")
	}
	contendCtx, stopContend := context.WithCancel(ctx)
	defer stopContend()
	_, err = AcquireWith(contendCtx, Request{N: req.N, OnWait: func([]SlotState, int) { stopContend() }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("resumed slot did not protect capacity: %v", err)
	}
}

func TestReleaseSuspendedSlotPreservesOtherHolder(t *testing.T) {
	t.Setenv(EnvSlotSupportDir, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := Request{N: func() int { return 1 }, Label: "vm"}
	h, err := AcquireWith(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	if err := h.Suspend(); err != nil {
		t.Fatal(err)
	}
	req.Label = "go"
	other, err := AcquireWith(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	h.Release()
	states, err := Status(1)
	if err != nil {
		t.Fatal(err)
	}
	if !states[0].Busy || states[0].Holder == nil || states[0].Holder.Label != "go" {
		t.Fatalf("suspended cleanup damaged the Go holder: %+v", states)
	}
}
