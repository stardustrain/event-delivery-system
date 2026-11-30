package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"example.com/ws-sessions-example/internal/adapter/ws"
	"example.com/ws-sessions-example/internal/app"
	"example.com/ws-sessions-example/internal/session"
)

type Upgrader struct {
	ReadBufferSize  int
	WriteBufferSize int
	CheckOrigin     func(*http.Request) bool
}

func (u *Upgrader) Upgrade(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	up := websocket.Upgrader{
		ReadBufferSize:  u.ReadBufferSize,
		WriteBufferSize: u.WriteBufferSize,
		CheckOrigin:     u.checkOrigin(),
	}
	return up.Upgrade(w, r, nil)
}

func (u *Upgrader) checkOrigin() func(*http.Request) bool {
	if u.CheckOrigin != nil {
		return u.CheckOrigin
	}
	return func(*http.Request) bool { return true }
}

type Handler struct {
	auth     *app.Service
	registry *session.Registry
	upgrader *Upgrader
}

type Deps struct {
	Auth     *app.Service
	Registry *session.Registry
	Upgrader *Upgrader
}

func New(d Deps) http.Handler {
	h := &Handler{
		auth:     d.Auth,
		registry: d.Registry,
		upgrader: d.Upgrader,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", h.handleWS)
	return mux
}

func (h *Handler) handleWS(w http.ResponseWriter, r *http.Request) {
	userID, err := h.auth.Authorize(r)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	conn, err := h.upgrader.Upgrade(w, r)
	if err != nil {
		return
	}

	regCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sess := &session.Session{
		UserID: userID,
		Socket: ws.New(conn),
	}
	if err := h.registry.Register(regCtx, sess); err != nil {
		_ = conn.Close()
		return
	}

	h.registry.Serve(context.Background(), sess)
}
