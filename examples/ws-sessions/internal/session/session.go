package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
)

var ErrNotOwned = errors.New("session: connection not owned by this instance")

type Record struct {
	ConnectionID string
	UserID       string
	InstanceID   string
}

type Socket interface {
	WriteMessage(ctx context.Context, message []byte) error
	ReadMessage(ctx context.Context) error
	Close() error
}

type Store interface {
	Register(ctx context.Context, connID, userID, instanceID string) error
	Get(ctx context.Context, connID string) (Record, bool, error)
	Lookup(ctx context.Context, userID string) ([]Record, error)
	Delete(ctx context.Context, connID string) error
}

type Session struct {
	ID       string
	UserID   string
	Instance string
	Socket   Socket
}

type Registry struct {
	mu       sync.RWMutex
	conns    map[string]*Session
	store    Store
	instance string
}

func NewRegistry(store Store, instance string) *Registry {
	return &Registry{
		conns:    make(map[string]*Session),
		store:    store,
		instance: instance,
	}
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (r *Registry) Register(ctx context.Context, s *Session) error {
	if s.ID == "" {
		id, err := newID()
		if err != nil {
			return err
		}
		s.ID = id
	}
	if s.Instance == "" {
		s.Instance = r.instance
	}

	r.mu.Lock()
	r.conns[s.ID] = s
	r.mu.Unlock()

	if err := r.store.Register(ctx, s.ID, s.UserID, s.Instance); err != nil {
		r.removeLocal(s.ID)
		_ = s.Socket.Close()
		return err
	}
	return nil
}

func (r *Registry) Lookup(ctx context.Context, userID string) ([]Record, error) {
	return r.store.Lookup(ctx, userID)
}

func (r *Registry) Serve(ctx context.Context, s *Session) {
	_ = s.Socket.ReadMessage(ctx)
	_ = r.Cleanup(ctx, s.ID)
}

func (r *Registry) Cleanup(ctx context.Context, id string) error {
	s := r.removeLocal(id)
	if s == nil {
		return nil
	}
	_ = s.Socket.Close()
	return r.store.Delete(ctx, id)
}

func (r *Registry) Send(ctx context.Context, id string, message []byte) error {
	r.mu.RLock()
	s, ok := r.conns[id]
	r.mu.RUnlock()
	if !ok {
		if err := r.removeStale(ctx, id); err != nil {
			return err
		}
		return ErrNotOwned
	}
	if err := s.Socket.WriteMessage(ctx, message); err != nil {
		_ = r.Cleanup(ctx, id)
		return err
	}
	return nil
}

func (r *Registry) removeStale(ctx context.Context, id string) error {
	rec, found, err := r.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if !found || rec.InstanceID != r.instance {
		return nil
	}
	return r.store.Delete(ctx, id)
}

func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.conns)
}

func (r *Registry) LookupLocal(id string) (*Session, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.conns[id]
	return s, ok
}

func (r *Registry) Close(ctx context.Context) {
	r.mu.Lock()
	ids := make([]string, 0, len(r.conns))
	for id := range r.conns {
		ids = append(ids, id)
	}
	r.mu.Unlock()

	for _, id := range ids {
		_ = r.Cleanup(ctx, id)
	}
}

func (r *Registry) removeLocal(id string) *Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.conns[id]
	if !ok {
		return nil
	}
	delete(r.conns, id)
	return s
}
