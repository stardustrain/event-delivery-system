package main

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestRun(t *testing.T) {
	t.Run("status prints ready", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"status"}, &buf); err != nil {
			t.Fatalf("run: %v", err)
		}
		if got := buf.String(); got != "ready\n" {
			t.Fatalf("output = %q, want %q", got, "ready\n")
		}
	})

	t.Run("bad arg returns error", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"nope"}, &buf); err == nil {
			t.Fatal("expected error for unknown command")
		}
	})

	t.Run("no arg returns error", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), nil, &buf); err == nil {
			t.Fatal("expected error for missing argument")
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var buf bytes.Buffer
		if err := run(ctx, []string{"status"}, &buf); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}
