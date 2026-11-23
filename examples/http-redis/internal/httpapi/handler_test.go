package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakePinger struct {
	err   error
	probe int
}

func (f *fakePinger) Ping(_ context.Context) error {
	f.probe++
	return f.err
}

func TestLivez(t *testing.T) {
	p := &fakePinger{err: errors.New("down")}
	srv := httptest.NewServer(New(p))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/livez")
	if err != nil {
		t.Fatalf("GET /livez: %v", err)
	}
	t.Cleanup(func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close body: %v", err)
		}
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if p.probe != 0 {
		t.Fatalf("liveness must not probe dependencies, probe count = %d", p.probe)
	}
}

func TestReadyzSuccess(t *testing.T) {
	p := &fakePinger{}
	srv := httptest.NewServer(New(p))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	t.Cleanup(func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close body: %v", err)
		}
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if p.probe != 1 {
		t.Fatalf("readiness must probe once, probe count = %d", p.probe)
	}
}

func TestReadyzFailure(t *testing.T) {
	p := &fakePinger{err: errors.New("redis down")}
	srv := httptest.NewServer(New(p))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	t.Cleanup(func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close body: %v", err)
		}
	})

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusServiceUnavailable)
	}
}

func TestReadyzTimeout(t *testing.T) {
	p := &deadlinePinger{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	New(p).ServeHTTP(rec, req)

	if code := rec.Result().StatusCode; code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", code, http.StatusServiceUnavailable)
	}

	if p.deadline.IsZero() {
		t.Fatal("ping context has no finite deadline; a hung dependency would block the endpoint")
	}

	body := rec.Body.String()
	if !strings.Contains(body, "not ready") {
		t.Fatalf("body = %q, want sanitized %q", body, "not ready")
	}
	for _, leaked := range []string{"deadline", "exceeded", "context"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("body %q leaks dependency detail %q", body, leaked)
		}
	}
}

func TestReadyzNilPinger(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	New(nil).ServeHTTP(rec, req)

	if code := rec.Result().StatusCode; code != http.StatusServiceUnavailable {
		t.Fatalf("nil pinger status = %d, want %d", code, http.StatusServiceUnavailable)
	}
}

type deadlinePinger struct {
	deadline time.Time
}

func (p *deadlinePinger) Ping(ctx context.Context) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return errors.New("ping context has no deadline")
	}
	p.deadline = deadline
	<-ctx.Done()
	return ctx.Err()
}
