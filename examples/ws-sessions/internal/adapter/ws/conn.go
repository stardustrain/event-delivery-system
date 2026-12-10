package ws

import (
	"context"
	"time"

	"github.com/gorilla/websocket"

	"example.com/ws-sessions-example/internal/session"
)

type socket struct {
	c *websocket.Conn
}

func New(c *websocket.Conn) session.Socket {
	return &socket{c: c}
}

func (s *socket) WriteMessage(ctx context.Context, message []byte) error {
	if err := s.c.SetWriteDeadline(ctxDeadline(ctx)); err != nil {
		return err
	}
	return s.c.WriteMessage(websocket.TextMessage, message)
}

func (s *socket) ReadMessage(ctx context.Context) error {
	if err := s.c.SetReadDeadline(ctxDeadline(ctx)); err != nil {
		return err
	}
	_, _, err := s.c.ReadMessage()
	return err
}

func (s *socket) Close() error {
	return s.c.Close()
}

func ctxDeadline(ctx context.Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Time{}
}
