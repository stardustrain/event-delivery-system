package redishealth

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestPingSilentSocket(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	done, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		if err := ln.Close(); err != nil {
			t.Errorf("close listener: %v", err)
		}
	})

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				<-done.Done()
				_ = conn.Close()
			}()
		}
	}()

	p := New(ln.Addr().String())
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	deadline := 500 * time.Millisecond
	ctx, ctxCancel := context.WithTimeout(context.Background(), deadline)
	defer ctxCancel()

	start := time.Now()
	err = p.Ping(ctx)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected Ping to fail against a silent socket, got nil")
	}
	if elapsed > 3*deadline {
		t.Fatalf("Ping took %v, expected bounded by ~%v deadline", elapsed, deadline)
	}
}
