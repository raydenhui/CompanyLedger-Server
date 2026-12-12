package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/raydenhui/CompanyLedger-Server/internal/config"
	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/httpapi"
	"github.com/raydenhui/CompanyLedger-Server/internal/webhook"
)

func main() {
	cfg := config.LoadFromEnv()
	dbPath := filepath.Join(cfg.DataDir, "companyledger.db")

	store, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("open sqlite database: %v", err)
	}
	defer store.Close()

	if err := store.SeedDefaultsIfEmpty(cfg.FCName, cfg.PublicReadOnly, cfg.AdminPassword); err != nil {
		log.Fatalf("seed defaults: %v", err)
	}

	secret, err := store.EnsureSessionSecret(cfg.SessionSecret)
	if err != nil {
		log.Fatalf("ensure session secret: %v", err)
	}

	dispatcher := webhook.NewDispatcher()
	api := httpapi.New(cfg, store, dispatcher, secret)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("CompanyLedger-Server v%s listening on :%s (db=%s)", cfg.Version, cfg.Port, dbPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("server error: %v", err)
	case sig := <-sigCh:
		log.Printf("received %s, shutting down...", sig)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	dispatcher.Wait()
}
