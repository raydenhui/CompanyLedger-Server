package main

import (
	"context"
	"errors"
	"fmt"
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

	alertCtx, stopAlerts := context.WithCancel(context.Background())
	defer stopAlerts()
	go runAlertLoop(alertCtx, store, dispatcher)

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

	stopAlerts()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	dispatcher.Wait()
}

func runAlertLoop(ctx context.Context, store *db.Store, dispatcher *webhook.Dispatcher) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	checkOnce := func() {
		settings, err := store.GetSettings()
		if err != nil {
			return
		}
		hooks, err := store.ListWebhooks()
		if err != nil || len(hooks) == 0 {
			return
		}
		now := time.Now()
		if settings.EnableSubmarines {
			if fleet, ferr := store.ListSubmarines(); ferr == nil {
				for _, sub := range fleet {
					if sub.ReturnTimeUnix > 0 && sub.ReturnTimeUnix <= now.Unix() {
						key := fmt.Sprintf("subret:%d:%d", sub.SlotIndex, sub.ReturnTimeUnix)
						if claimed, cerr := store.TryClaimAlertKey(key, now); cerr == nil && claimed {
							dispatcher.NotifySubmarineReturn(settings.FCName, hooks, sub)
						}
					}
				}
			}
			if settings.LowMRMThreshold > 0 {
				if stock, serr := store.LatestStockSnapshot(); serr == nil && stock != nil && stock.TotalMRM < settings.LowMRMThreshold {
					key := fmt.Sprintf("lowmrm:%d:%d:%s", stock.ID, settings.LowMRMThreshold, now.Format("2006-01-02"))
					if claimed, cerr := store.TryClaimAlertKey(key, now); cerr == nil && claimed {
						dispatcher.NotifyLowStock(settings.FCName, hooks, *stock, settings.LowMRMThreshold)
					}
				}
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			checkOnce()
		}
	}
}
