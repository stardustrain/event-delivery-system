package app

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrEmptyKey    = errors.New("app: empty key")
	ErrNotFound    = errors.New("app: not found")
	ErrUnavailable = errors.New("app: source unavailable")
)

type Source interface {
	Lookup(ctx context.Context, key string) (string, bool, error)
}

type Service struct {
	source Source
}

func New(source Source) *Service {
	return &Service{source: source}
}

func (s *Service) Lookup(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", ErrEmptyKey
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("app: lookup %q: %w", key, err)
	}

	value, ok, err := s.source.Lookup(ctx, key)
	if err != nil {
		return "", fmt.Errorf("app: lookup %q: %w", key, err)
	}
	if !ok {
		return "", fmt.Errorf("app: lookup %q: %w", key, ErrNotFound)
	}
	return value, nil
}
