//go:build darwin

package buildslot

import "testing"

func TestDarwinCPUIdleSample(t *testing.T) {
	const first = "      cpu    load average\n us sy id   1m   5m   15m\n  4  8 88  101.0 40.1 20.0\n"
	for _, tc := range []struct {
		name string
		out  string
		idle float64
		ok   bool
	}{
		{"uses second sample", first + "41 39 20  101.0 40.1 20.0\n", 20, true},
		{"zero is known", first + "90 10 0  101.0 40.1 20.0\n", 0, true},
		{"initial sample only", first, 0, false},
		{"no column header", "4 8 88\n41 39 20\n", 0, false},
		{"missing idle", first + "50 50\n", 0, false},
		{"outside range", first + "0 0 120  101.0 40.1 20.0\n", 0, false},
		{"nonfinite", first + "0 0 NaN  101.0 40.1 20.0\n", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idle, ok := parseDarwinCPUIdle(tc.out)
			if idle != tc.idle || ok != tc.ok {
				t.Fatalf("CPU idle = (%v, %v), want (%v, %v)", idle, ok, tc.idle, tc.ok)
			}
		})
	}
}

func TestDarwinMemoryPressureSample(t *testing.T) {
	for _, tc := range []struct {
		level    uint32
		critical bool
		known    bool
	}{
		{0, false, false},
		{1, false, true},
		{2, false, true},
		{4, true, true},
		{8, false, false},
	} {
		if critical, known := darwinMemoryPressure(tc.level); critical != tc.critical || known != tc.known {
			t.Errorf("pressure level %d = (%v, %v), want (%v, %v)", tc.level, critical, known, tc.critical, tc.known)
		}
	}
}
