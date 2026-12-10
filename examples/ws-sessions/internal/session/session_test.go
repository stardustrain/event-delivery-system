package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu      sync.Mutex
	records map[string]Record
	deletes []string
	regErr  error
	delErr  error
}

func newFakeStore() *fakeStore {
	return &fakeStore{records: make(map[string]Record)}
}

func (f *fakeStore) Register(_ context.Context, connID, userID, instanceID string) error {
	if f.regErr != nil {
		return f.regErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[connID] = Record{ConnectionID: connID, UserID: userID, InstanceID: instanceID}
	return nil
}

func (f *fakeStore) Get(_ context.Context, connID string) (Record, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.records[connID]
	return r, ok, nil
}

func (f *fakeStore) Lookup(_ context.Context, userID string) ([]Record, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Record
	for _, r := range f.records {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) Delete(_ context.Context, connID string) error {
	if f.delErr != nil {
		return f.delErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, connID)
	delete(f.records, connID)
	return nil
}

func (f *fakeStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.records)
}

func (f *fakeStore) deletedTimes(connID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, d := range f.deletes {
		if d == connID {
			n++
		}
	}
	return n
}

type fakeSocket struct {
	mu       sync.Mutex
	msgs     [][]byte
	closed   bool
	reads    chan struct{}
	writeErr error
}

func newFakeSocket() *fakeSocket {
	return &fakeSocket{reads: make(chan struct{}, 1)}
}

func (s *fakeSocket) WriteMessage(_ context.Context, message []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writeErr != nil {
		return s.writeErr
	}
	cp := append([]byte(nil), message...)
	s.msgs = append(s.msgs, cp)
	return nil
}

func (s *fakeSocket) ReadMessage(_ context.Context) error {
	<-s.reads
	return nil
}

func (s *fakeSocket) endRead() {
	select {
	case s.reads <- struct{}{}:
	default:
	}
}

func (s *fakeSocket) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *fakeSocket) received() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.msgs
}

func (s *fakeSocket) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func TestRegisterIssuesFreshID(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	a := &Session{UserID: "u1", Socket: newFakeSocket()}
	b := &Session{UserID: "u1", Socket: newFakeSocket()}

	if err := reg.Register(context.Background(), a); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := reg.Register(context.Background(), b); err != nil {
		t.Fatalf("register b: %v", err)
	}

	if a.ID == "" || b.ID == "" {
		t.Fatal("both connections must receive a generated id")
	}
	if a.ID == b.ID {
		t.Fatalf("reconnect must get a fresh id, got %q for both", a.ID)
	}
	if a.Instance != "eds-1" || b.Instance != "eds-1" {
		t.Fatalf("instance = %q/%q, want eds-1", a.Instance, b.Instance)
	}

	recs, err := reg.Lookup(context.Background(), "u1")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("user u1 has %d records, want 2", len(recs))
	}
}

func TestRegisterRollsBackOnStoreFailure(t *testing.T) {
	store := newFakeStore()
	store.regErr = errors.New("redis down")
	reg := NewRegistry(store, "eds-1")

	s := &Session{UserID: "u1", Socket: newFakeSocket()}
	err := reg.Register(context.Background(), s)
	if err == nil {
		t.Fatal("expected register to fail")
	}

	if store.count() != 0 {
		t.Fatalf("partial registration must be rolled back, store has %d records", store.count())
	}
	if _, ok := reg.LookupLocal(s.ID); ok {
		t.Fatalf("local socket must be removed after store failure")
	}
	if !s.Socket.(*fakeSocket).isClosed() {
		t.Fatalf("opened socket must be closed after store failure")
	}
}

func TestCleanupIsIdempotent(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	s := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), s); err != nil {
		t.Fatalf("register: %v", err)
	}

	if err := reg.Cleanup(context.Background(), s.ID); err != nil {
		t.Fatalf("first cleanup: %v", err)
	}
	if err := reg.Cleanup(context.Background(), s.ID); err != nil {
		t.Fatalf("second cleanup: %v", err)
	}
	if err := reg.Cleanup(context.Background(), s.ID); err != nil {
		t.Fatalf("third cleanup: %v", err)
	}

	if got := store.deletedTimes(s.ID); got != 1 {
		t.Fatalf("idempotent cleanup must delete once, got %d deletes", got)
	}
	if store.count() != 0 {
		t.Fatalf("record must be gone, store has %d records", store.count())
	}
	if !s.Socket.(*fakeSocket).isClosed() {
		t.Fatalf("socket must be closed on cleanup")
	}
}

func TestDelayedCleanupPreservesNewConnections(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	other := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), other); err != nil {
		t.Fatalf("register other: %v", err)
	}

	stale := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), stale); err != nil {
		t.Fatalf("register stale: %v", err)
	}

	staleID := stale.ID

	if err := reg.Cleanup(context.Background(), staleID); err != nil {
		t.Fatalf("cleanup stale: %v", err)
	}

	recs, err := reg.Lookup(context.Background(), "u1")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("only the other connection must remain, got %d", len(recs))
	}
	if recs[0].ConnectionID != other.ID {
		t.Fatalf("remaining record = %q, want %q", recs[0].ConnectionID, other.ID)
	}

	if _, ok := reg.LookupLocal(other.ID); !ok {
		t.Fatalf("the other tab must stay in owner memory")
	}
	if _, ok := reg.LookupLocal(staleID); ok {
		t.Fatalf("the cleaned connection must be gone from owner memory")
	}
}

func TestSendStaleRecordDeletesOnlyThatRecord(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	alive := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), alive); err != nil {
		t.Fatalf("register alive: %v", err)
	}

	aliveID := alive.ID

	alien := Record{ConnectionID: "alien-1", UserID: "u1", InstanceID: "eds-2"}
	if err := store.Register(context.Background(), alien.ConnectionID, alien.UserID, alien.InstanceID); err != nil {
		t.Fatalf("seed alien record: %v", err)
	}

	stale := Record{ConnectionID: "stale-1", UserID: "u1", InstanceID: "eds-1"}
	if err := store.Register(context.Background(), stale.ConnectionID, stale.UserID, stale.InstanceID); err != nil {
		t.Fatalf("seed stale record: %v", err)
	}

	ctx := context.Background()
	err := reg.Send(ctx, "stale-1", []byte("hello"))
	if !errors.Is(err, ErrNotOwned) {
		t.Fatalf("send to a stale record must surface not-owned, got %v", err)
	}

	recs, err := reg.Lookup(ctx, "u1")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}

	seen := map[string]bool{}
	for _, r := range recs {
		seen[r.ConnectionID] = true
	}
	if !seen[aliveID] {
		t.Fatalf("alive connection must be preserved, records = %v", recs)
	}
	if !seen[alien.ConnectionID] {
		t.Fatalf("foreign-owner record must be preserved, records = %v", recs)
	}
	if seen[stale.ConnectionID] {
		t.Fatalf("stale record must be deleted, records = %v", recs)
	}
	if got := store.deletedTimes("stale-1"); got != 1 {
		t.Fatalf("stale record must be deleted exactly once, got %d", got)
	}
	if got := store.deletedTimes(aliveID); got != 0 {
		t.Fatalf("alive record must not be deleted, got %d", got)
	}
	if got := store.deletedTimes(alien.ConnectionID); got != 0 {
		t.Fatalf("foreign-owner record must not be deleted, got %d", got)
	}
}

func TestSendToForeignRecordLeavesItAlone(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	foreign := Record{ConnectionID: "foreign-1", UserID: "u1", InstanceID: "eds-2"}
	if err := store.Register(context.Background(), foreign.ConnectionID, foreign.UserID, foreign.InstanceID); err != nil {
		t.Fatalf("seed foreign record: %v", err)
	}

	ctx := context.Background()
	err := reg.Send(ctx, "foreign-1", []byte("hello"))
	if !errors.Is(err, ErrNotOwned) {
		t.Fatalf("send to a foreign record must surface not-owned, got %v", err)
	}

	recs, err := reg.Lookup(ctx, "u1")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if len(recs) != 1 || recs[0].ConnectionID != "foreign-1" {
		t.Fatalf("foreign record must be preserved, records = %v", recs)
	}
	if got := store.deletedTimes("foreign-1"); got != 0 {
		t.Fatalf("foreign record must not be deleted, got %d deletes", got)
	}
}

func TestSendToMissingRecordIsNoop(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	err := reg.Send(context.Background(), "ghost-1", []byte("hello"))
	if !errors.Is(err, ErrNotOwned) {
		t.Fatalf("send to a missing record must surface not-owned, got %v", err)
	}
	if got := store.deletedTimes("ghost-1"); got != 0 {
		t.Fatalf("missing record must not trigger deletes, got %d", got)
	}
}

func TestSendDeliversToOwnedSocket(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	s := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), s); err != nil {
		t.Fatalf("register: %v", err)
	}

	if err := reg.Send(context.Background(), s.ID, []byte("ping")); err != nil {
		t.Fatalf("send: %v", err)
	}

	msgs := s.Socket.(*fakeSocket).received()
	if len(msgs) != 1 || string(msgs[0]) != "ping" {
		t.Fatalf("delivered messages = %v, want [ping]", msgs)
	}
}

func TestSendCleansUpAfterWriteError(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	sock := newFakeSocket()
	sock.writeErr = errors.New("broken pipe")
	s := &Session{UserID: "u1", Socket: sock}
	if err := reg.Register(context.Background(), s); err != nil {
		t.Fatalf("register: %v", err)
	}
	sID := s.ID

	err := reg.Send(context.Background(), sID, []byte("x"))
	if err == nil {
		t.Fatal("expected send to fail on write error")
	}

	if _, ok := reg.LookupLocal(sID); ok {
		t.Fatalf("socket must be removed from memory after write error")
	}
	if store.count() != 0 {
		t.Fatalf("record must be removed after write error, store has %d", store.count())
	}
}

func TestServeCleansUpOnReadEnd(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	sock := newFakeSocket()
	s := &Session{UserID: "u1", Socket: sock}
	if err := reg.Register(context.Background(), s); err != nil {
		t.Fatalf("register: %v", err)
	}
	sID := s.ID

	done := make(chan struct{})
	go func() {
		reg.Serve(context.Background(), s)
		close(done)
	}()

	sock.endRead()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after read end")
	}

	if _, ok := reg.LookupLocal(sID); ok {
		t.Fatalf("connection must be removed after read end")
	}
	if store.count() != 0 {
		t.Fatalf("record must be removed after read end")
	}
}

func TestCloseRemovesOwnRecordsAndKeepsForeign(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	first := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), first); err != nil {
		t.Fatalf("register first: %v", err)
	}
	second := &Session{UserID: "u1", Socket: newFakeSocket()}
	if err := reg.Register(context.Background(), second); err != nil {
		t.Fatalf("register second: %v", err)
	}

	foreign := Record{ConnectionID: "foreign-1", UserID: "u1", InstanceID: "eds-2"}
	if err := store.Register(context.Background(), foreign.ConnectionID, foreign.UserID, foreign.InstanceID); err != nil {
		t.Fatalf("seed foreign record: %v", err)
	}

	reg.Close(context.Background())

	if got := reg.Count(); got != 0 {
		t.Fatalf("registry must be empty after Close, has %d", got)
	}
	if got := store.deletedTimes(first.ID); got != 1 {
		t.Fatalf("first record must be deleted once, got %d", got)
	}
	if got := store.deletedTimes(second.ID); got != 1 {
		t.Fatalf("second record must be deleted once, got %d", got)
	}
	if got := store.deletedTimes("foreign-1"); got != 0 {
		t.Fatalf("foreign record must not be deleted, got %d", got)
	}
	if recs, err := reg.Lookup(context.Background(), "u1"); err != nil {
		t.Fatalf("lookup: %v", err)
	} else if len(recs) != 1 || recs[0].ConnectionID != "foreign-1" {
		t.Fatalf("only the foreign record must remain, got %v", recs)
	}
	if !first.Socket.(*fakeSocket).isClosed() || !second.Socket.(*fakeSocket).isClosed() {
		t.Fatal("closed registry must close its sockets")
	}
}

func TestLookupByUserReturnsMultipleTabs(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store, "eds-1")

	for i := 0; i < 3; i++ {
		s := &Session{UserID: "u1", Socket: newFakeSocket()}
		if err := reg.Register(context.Background(), s); err != nil {
			t.Fatalf("register %d: %v", i, err)
		}
	}

	recs, err := reg.Lookup(context.Background(), "u1")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if len(recs) != 3 {
		t.Fatalf("user has %d records, want 3", len(recs))
	}
}

type pausedRegistration struct {
	*fakeStore
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *pausedRegistration) Register(ctx context.Context, id, user, instance string) error {
	s.once.Do(func() {
		close(s.started)
		<-s.release
	})
	return s.fakeStore.Register(ctx, id, user, instance)
}

func TestCloseDrainsRegistrationAndRejectsNewSockets(t *testing.T) {
	ctx := t.Context()
	store := &pausedRegistration{fakeStore: newFakeStore(), started: make(chan struct{}), release: make(chan struct{})}
	reg := NewRegistry(store, "eds-1")
	active := newFakeSocket()
	registered := make(chan error, 1)
	go func() {
		registered <- reg.Register(ctx, &Session{UserID: "u1", Socket: active})
	}()
	<-store.started

	closed := make(chan struct{})
	shuttingDown := make(chan struct{})
	go func() {
		close(shuttingDown)
		reg.Close(ctx)
		close(closed)
	}()
	<-shuttingDown
	close(store.release)
	if err := <-registered; err != nil {
		t.Fatalf("in-flight registration: %v", err)
	}
	<-closed
	if reg.Count() != 0 || store.count() != 0 || !active.isClosed() {
		t.Fatal("shutdown left an in-flight socket or Redis record")
	}

	late := newFakeSocket()
	if err := reg.Register(ctx, &Session{UserID: "u1", Socket: late}); err == nil {
		t.Fatal("accepted a socket after shutdown")
	}
	if !late.isClosed() || store.count() != 0 || reg.Count() != 0 {
		t.Fatal("late socket was not fully rejected")
	}
}
