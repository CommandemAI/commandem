package agents

import (
	"context"
	"errors"
	"testing"
)

func TestProviderRequestWrittenIsAdditiveAndIdempotent(t *testing.T) {
	if err := ProviderRequestWritten(context.Background()); err != nil {
		t.Fatalf("no hook changed provider behavior: %v", err)
	}
	want := errors.New("persist failed")
	calls := 0
	ctx := WithProviderRequestWriteHook(context.Background(), func() error {
		calls++
		return want
	})
	for i := 0; i < 2; i++ {
		if err := ProviderRequestWritten(ctx); !errors.Is(err, want) {
			t.Fatalf("call %d error = %v, want %v", i, err, want)
		}
	}
	if calls != 1 {
		t.Fatalf("hook calls = %d, want 1", calls)
	}
}
