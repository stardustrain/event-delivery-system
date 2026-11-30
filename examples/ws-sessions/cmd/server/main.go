package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/ws-sessions-example/internal/adapter/chat"
	redisstore "example.com/ws-sessions-example/internal/adapter/redis"
	"example.com/ws-sessions-example/internal/app"
	"example.com/ws-sessions-example/internal/httpapi"
	"example.com/ws-sessions-example/internal/session"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

type wiring struct {
	handler  http.Handler
	registry *session.Registry
	store    *redisstore.Store
}

func build() (*wiring, error) {
	redisAddr := env("REDIS_ADDR", "127.0.0.1:6379")
	chatBase := env("CHAT_BASE_URL", "http://127.0.0.1:8081")
	cookieName := env("COOKIE_NAME", "session")
	instance := env("EDS_INSTANCE_ID", "eds-1")

	authClient, err := chat.New(chatBase, cookieName)
	if err != nil {
		return nil, err
	}

	store := redisstore.New(redisAddr)
	registry := session.NewRegistry(store, instance)
	svc := app.New(authClient)
	handler := httpapi.New(httpapi.Deps{
		Auth:     svc,
		Registry: registry,
		Upgrader: &httpapi.Upgrader{},
	})
	return &wiring{handler: handler, registry: registry, store: store}, nil
}

func run(ctx context.Context) error {
	addr := env("ADDR", "127.0.0.1:8080")

	w, err := build()
	if err != nil {
		return err
	}
	defer func() {
		if err := w.store.Close(); err != nil {
			log.Printf("close redis: %v", err)
		}
	}()

	srv := &http.Server{
		Addr:              addr,
		Handler:           w.handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return serve(srv, w.registry, ctx, addr)
}

func serve(srv *http.Server, registry *session.Registry, ctx context.Context, addr string) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", addr)
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errc <- err
	}()

	select {
	case err := <-errc:
		if err != nil {
			return err
		}
		return nil
	case <-ctx.Done():
		log.Print("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	registry.Close(shutdownCtx)

	shutdownErr := srv.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		_ = srv.Close()
	}

	select {
	case err := <-errc:
		if err != nil {
			return err
		}
	case <-shutdownCtx.Done():
	}
	return shutdownErr
}
