package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	goredis "github.com/redis/go-redis/v9"

	"example.com/ws-sessions-example/internal/session"
)

const keyPrefix = "eds:conn:"

var ErrNotFound = errors.New("redis: record not found")

type Store struct {
	client *goredis.Client
}

func New(addr string) *Store {
	return &Store{
		client: goredis.NewClient(&goredis.Options{
			Addr:                  addr,
			ContextTimeoutEnabled: true,
		}),
	}
}

func (s *Store) Close() error {
	return s.client.Close()
}

func (s *Store) Register(ctx context.Context, connID, userID, instanceID string) error {
	rec := session.Record{ConnectionID: connID, UserID: userID, InstanceID: instanceID}
	payload, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("redis: marshal record: %w", err)
	}
	if err := s.client.Set(ctx, keyPrefix+connID, payload, 0).Err(); err != nil {
		return fmt.Errorf("redis: register %q: %w", connID, err)
	}
	if err := s.client.SAdd(ctx, userKey(userID), connID).Err(); err != nil {
		_ = s.client.Del(ctx, keyPrefix+connID).Err()
		return fmt.Errorf("redis: index %q: %w", connID, err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, connID string) (session.Record, bool, error) {
	payload, err := s.client.Get(ctx, keyPrefix+connID).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return session.Record{}, false, nil
		}
		return session.Record{}, false, fmt.Errorf("redis: get %q: %w", connID, err)
	}
	var rec session.Record
	if err := json.Unmarshal(payload, &rec); err != nil {
		return session.Record{}, false, fmt.Errorf("redis: unmarshal %q: %w", connID, err)
	}
	return rec, true, nil
}

func (s *Store) Lookup(ctx context.Context, userID string) ([]session.Record, error) {
	ids, err := s.client.SMembers(ctx, userKey(userID)).Result()
	if err != nil {
		return nil, fmt.Errorf("redis: lookup %q: %w", userID, err)
	}
	records := make([]session.Record, 0, len(ids))
	for _, id := range ids {
		payload, err := s.client.Get(ctx, keyPrefix+id).Bytes()
		if err != nil {
			if errors.Is(err, goredis.Nil) {
				continue
			}
			return nil, fmt.Errorf("redis: get %q: %w", id, err)
		}
		var rec session.Record
		if err := json.Unmarshal(payload, &rec); err != nil {
			return nil, fmt.Errorf("redis: unmarshal %q: %w", id, err)
		}
		records = append(records, rec)
	}
	return records, nil
}

func (s *Store) Delete(ctx context.Context, connID string) error {
	payload, err := s.client.Get(ctx, keyPrefix+connID).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil
		}
		return fmt.Errorf("redis: delete %q: %w", connID, err)
	}

	var rec session.Record
	if err := json.Unmarshal(payload, &rec); err != nil {
		return fmt.Errorf("redis: decode record %q for deletion: %w", connID, err)
	}
	if rec.UserID == "" {
		return fmt.Errorf("redis: record %q has no user ID", connID)
	}
	if err := s.client.SRem(ctx, userKey(rec.UserID), connID).Err(); err != nil {
		return fmt.Errorf("redis: remove %q from user index: %w", connID, err)
	}

	if err := s.client.Del(ctx, keyPrefix+connID).Err(); err != nil {
		return fmt.Errorf("redis: delete %q: %w", connID, err)
	}
	return nil
}

func userKey(userID string) string {
	return "eds:user:" + userID
}
