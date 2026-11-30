package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/ws-sessions-example/internal/app"
	"example.com/ws-sessions-example/internal/session"
)

type fakeAuth struct {
	userID string
	err    error
	calls  int
}

func (f *fakeAuth) Authenticate(_ context.Context, _ *http.Request) (string, error) {
	f.calls++
	return f.userID, f.err
}

type memStore struct {
	records map[string]session.Record
}

func newMemStore() *memStore {
	return &memStore{records: make(map[string]session.Record)}
}

func (m *memStore) Register(_ context.Context, connID, userID, instanceID string) error {
	m.records[connID] = session.Record{ConnectionID: connID, UserID: userID, InstanceID: instanceID}
	return nil
}

func (m *memStore) Get(_ context.Context, connID string) (session.Record, bool, error) {
	r, ok := m.records[connID]
	return r, ok, nil
}

func (m *memStore) Lookup(_ context.Context, userID string) ([]session.Record, error) {
	var out []session.Record
	for _, r := range m.records {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memStore) Delete(_ context.Context, connID string) error {
	delete(m.records, connID)
	return nil
}

func (m *memStore) count() int {
	return len(m.records)
}

func TestBadOriginRejectedBeforeUpgrade(t *testing.T) {
	store := newMemStore()
	reg := session.NewRegistry(store, "eds-1")
	auth := &fakeAuth{userID: "u1"}
	h := New(Deps{Auth: app.New(auth), Registry: reg, Upgrader: &Upgrader{}})

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://evil.example.com")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if auth.calls != 0 {
		t.Fatalf("auth must not run on origin failure, calls = %d", auth.calls)
	}
	if store.count() != 0 {
		t.Fatalf("registry must stay empty after rejection, has %d records", store.count())
	}
}

func TestMissingCookieRejectedBeforeUpgrade(t *testing.T) {
	store := newMemStore()
	reg := session.NewRegistry(store, "eds-1")
	auth := &fakeAuth{err: errors.New("chat: invalid session")}
	h := New(Deps{Auth: app.New(auth), Registry: reg, Upgrader: &Upgrader{}})

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if store.count() != 0 {
		t.Fatalf("registry must stay empty after auth failure, has %d records", store.count())
	}
}

func TestRejectedRegistryEmpty(t *testing.T) {
	store := newMemStore()
	reg := session.NewRegistry(store, "eds-1")
	h := New(Deps{Auth: app.New(&fakeAuth{err: errors.New("nope")}), Registry: reg, Upgrader: &Upgrader{}})

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if store.count() != 0 {
		t.Fatalf("rejected request must leave the registry empty, has %d records", store.count())
	}
}
