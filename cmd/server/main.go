package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"topdist/internal/api"
	"topdist/internal/auth"
	"topdist/internal/config"
	"topdist/internal/store"
	"topdist/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "topdist.db"))
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	hash, err := auth.HashPassword(cfg.AdminPass)
	if err != nil {
		log.Fatalf("hash password: %v", err)
	}
	if err := st.EnsureAdmin(cfg.AdminUser, hash); err != nil {
		log.Fatalf("ensure admin: %v", err)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.NewServer(cfg, st, web.FS).Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("topdist listening on %s (base URL: %s)", cfg.Addr, cfg.BaseURL)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %v", err)
	}
}
