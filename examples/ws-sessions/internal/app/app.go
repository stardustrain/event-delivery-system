package app

import (
	"context"
	"errors"
	"net/http"

	"example.com/ws-sessions-example/internal/origin"
)

var ErrRejected = errors.New("app: connection rejected")

type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (string, error)
}

type Service struct {
	auth Authenticator
}

func New(auth Authenticator) *Service {
	return &Service{auth: auth}
}

func (s *Service) Authorize(r *http.Request) (string, error) {
	if !origin.SameHost(r.Host, r.Header.Get("Origin")) {
		return "", ErrRejected
	}
	userID, err := s.auth.Authenticate(r.Context(), r)
	if err != nil {
		return "", ErrRejected
	}
	return userID, nil
}
