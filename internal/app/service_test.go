package app

import (
	"context"
	"errors"
	"testing"
)

type fakeSource struct {
	values map[string]string
	err    error
	gotCtx context.Context
	calls  int
}

type ctxKey string

const markerKey ctxKey = "marker"

func (f *fakeSource) Lookup(ctx context.Context, key string) (string, bool, error) {
	f.calls++
	f.gotCtx = ctx
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	v, ok := f.values[key]
	return v, ok, f.err
}

func TestLookup(t *testing.T) {
	svc := New(&fakeSource{values: map[string]string{"a": "1"}})

	t.Run("found", func(t *testing.T) {
		v, err := svc.Lookup(context.Background(), "a")
		if err != nil {
			t.Fatalf("Lookup: %v", err)
		}
		if v != "1" {
			t.Fatalf("value = %q, want %q", v, "1")
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.Lookup(context.Background(), "missing")
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}
	})

	t.Run("empty key", func(t *testing.T) {
		_, err := svc.Lookup(context.Background(), "")
		if !errors.Is(err, ErrEmptyKey) {
			t.Fatalf("expected ErrEmptyKey, got %v", err)
		}
	})

	t.Run("source error wraps", func(t *testing.T) {
		s := New(&fakeSource{err: ErrUnavailable})
		_, err := s.Lookup(context.Background(), "a")
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("expected ErrUnavailable in chain, got %v", err)
		}
	})

	t.Run("context forwarded to source", func(t *testing.T) {
		f := &fakeSource{values: map[string]string{"a": "1"}}
		s := New(f)
		ctx := context.WithValue(context.Background(), markerKey, "forwarded")
		if _, err := s.Lookup(ctx, "a"); err != nil {
			t.Fatalf("Lookup: %v", err)
		}
		if f.calls != 1 {
			t.Fatalf("source must be invoked once, got %d", f.calls)
		}
		if got := f.gotCtx.Value(markerKey); got != "forwarded" {
			t.Fatalf("source received context with value %v, want the caller's context", got)
		}
	})

	t.Run("cancellation observed", func(t *testing.T) {
		f := &fakeSource{}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, err := f.Lookup(ctx, "a")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled in chain, got %v", err)
		}
		if f.calls != 1 {
			t.Fatalf("source must observe the canceled context, got %d calls", f.calls)
		}
	})
}
