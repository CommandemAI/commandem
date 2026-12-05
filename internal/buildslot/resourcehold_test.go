package buildslot

import (
	"context"
	"strings"
	"testing"
)

func TestResourceAdmissionUsesSampledHeadroom(t *testing.T) {
	t.Setenv(EnvHardLoad, "")
	quiet := MachineSample{CPUIdle: 20, CPUKnown: true, MemoryKnown: true, Load: 150}
	for _, tc := range []struct {
		name    string
		sample  MachineSample
		want    string
		release bool
	}{
		{"high load with sufficient idle", quiet, "", false},
		{"low idle", MachineSample{CPUIdle: 12, CPUKnown: true, MemoryKnown: true, Load: 12}, "cpu idle 12", false},
		{"release with low idle", MachineSample{CPUIdle: 12, CPUKnown: true, MemoryKnown: true, Load: 12}, "cpu idle 12", true},
		{"critical memory", MachineSample{CPUIdle: 40, CPUKnown: true, MemoryKnown: true, MemoryCritical: true}, "memory pressure critical", false},
		{"runaway load", MachineSample{CPUIdle: 80, CPUKnown: true, MemoryKnown: true, Load: 400}, "load 400 over ceiling 384", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvSlotSupportDir, t.TempDir())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			policy := ResourcePolicyFor(16, 0)
			var reason string
			h, err := AcquireWith(ctx, Request{
				N:              func() int { return 1 },
				Release:        tc.release,
				ResourcePolicy: &policy,
				SampleMachine:  func(context.Context) MachineSample { return tc.sample },
				OnResourceHold: func(_ MachineSample, hold string) {
					reason = hold
					cancel()
				},
			})
			if h != nil {
				h.Release()
			}
			if tc.want == "" {
				if h == nil || err != nil || reason != "" {
					t.Fatalf("want admission, got held=%t, reason=%q, error=%v", h != nil, reason, err)
				}
			} else if h != nil || err == nil || !strings.Contains(reason, tc.want) {
				t.Fatalf("want hold %q, got held=%t, reason=%q, error=%v", tc.want, h != nil, reason, err)
			}
		})
	}
}

func TestResourcePolicyUsesConfiguredIdleAndCeiling(t *testing.T) {
	t.Setenv(EnvHardLoad, "450")
	p := ResourcePolicyFor(16, 32)
	if p.MinCPUIdlePercent != 32 || p.HardLoad != 450 {
		t.Fatalf("policy = %+v, want 32%% idle, load ceiling 450", p)
	}
}
