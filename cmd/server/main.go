package main

import (
	"context"
	"errors"
	"flag"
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

// version is overridden at release build time via -ldflags="-X main.version=X.Y.Z".
var version = "1.0.0"

func main() {
	showVersion := flag.Bool("version", false, "print server version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("companyledger-server " + version)
		return
	}

	cfg := config.LoadFromEnv()
	cfg.Version = version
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
		fcs, err := store.ListFCs()
		if err != nil {
			return
		}
		now := time.Now()
		for _, fc := range fcs {
			fcStore := store.ForFC(fc.ID)
			settings, err := fcStore.GetSettings()
			if err != nil {
				continue
			}
			hooks, err := fcStore.ListWebhooks()
			if err != nil || len(hooks) == 0 {
				continue
			}
			if settings.EnableSubmarines {
				if fleet, ferr := fcStore.ListSubmarines(); ferr == nil {
					for _, sub := range fleet {
						if sub.ReturnTimeUnix > 0 && sub.ReturnTimeUnix <= now.Unix() {
							key := fmt.Sprintf("fc%d:subret:%d:%d", fc.ID, sub.SlotIndex, sub.ReturnTimeUnix)
							if claimed, cerr := fcStore.TryClaimAlertKey(key, now); cerr == nil && claimed {
								dispatcher.NotifySubmarineReturn(settings.FCName, hooks, sub)
							}
						}
					}
				}
				if settings.LowMRMThreshold > 0 {
					if stock, serr := fcStore.LatestStockSnapshot(); serr == nil && stock != nil && stock.TotalMRM < settings.LowMRMThreshold {
						key := fmt.Sprintf("fc%d:lowmrm:%d:%d:%s", fc.ID, stock.ID, settings.LowMRMThreshold, now.Format("2006-01-02"))
						if claimed, cerr := fcStore.TryClaimAlertKey(key, now); cerr == nil && claimed {
							dispatcher.NotifyLowStock(settings.FCName, hooks, *stock, settings.LowMRMThreshold)
						}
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
