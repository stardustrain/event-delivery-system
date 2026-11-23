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

	"example.com/http-redis-example/internal/adapter/redishealth"
	"example.com/http-redis-example/internal/httpapi"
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

func run(ctx context.Context) error {
	addr := env("ADDR", "127.0.0.1:8080")
	redisAddr := env("REDIS_ADDR", "127.0.0.1:6379")

	pinger := redishealth.New(redisAddr)

	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(pinger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	return serve(srv, pinger, ctx, addr)
}

func serve(srv *http.Server, pinger *redishealth.Pinger, ctx context.Context, addr string) error {
	defer func() {
		if err := pinger.Close(); err != nil {
			log.Printf("close redis: %v", err)
		}
	}()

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
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		return nil
	}
}
