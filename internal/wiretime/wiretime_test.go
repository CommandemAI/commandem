package wiretime

import "testing"
import "time"

func TestPtrZeroIsNil(t *testing.T) {
	if got := Ptr(time.Time{}); got != nil {
		t.Errorf("Ptr(zero) = %v, want nil", got)
	}
}

func TestPtrNonZeroRoundTrips(t *testing.T) {
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := Ptr(want)
	if got == nil {
		t.Fatal("Ptr(non-zero) = nil, want a pointer")
	}
	if !got.Equal(want) {
		t.Errorf("Ptr(non-zero) = %v, want %v", *got, want)
	}
}

func TestPtrDoesNotAliasCaller(t *testing.T) {
	tm := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := Ptr(tm)
	*got = time.Time{}
	if tm.IsZero() {
		t.Error("Ptr's returned pointer aliases the input; mutating it changed the caller's value")
	}
}
