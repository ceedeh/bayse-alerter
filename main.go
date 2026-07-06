package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ceedeh/bayse-alerter/api"
	"github.com/ceedeh/bayse-alerter/config"
	"github.com/ceedeh/bayse-alerter/db"
	"github.com/ceedeh/bayse-alerter/db/postgres/migrations"
	"github.com/ceedeh/bayse-alerter/db/postgres/repositories"
	"github.com/ceedeh/bayse-alerter/engine/alerter"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
	"github.com/ceedeh/bayse-alerter/engine/poller"
	"github.com/ceedeh/bayse-alerter/engine/validator"
	"github.com/go-chi/chi/v5"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.GetConfig()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dsn := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cfg.DBUser, cfg.DBPass, cfg.DBHost, cfg.DBPort, cfg.DBName)
	pool, err := db.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect db: %w", err)
	}
	defer pool.Close()

	if err := migrations.Apply(ctx, pool); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	log.Info("migrations applied")

	rulesRepo := repositories.NewRules(pool)
	alertsRepo := repositories.NewAlerts(pool)
	obsRepo := repositories.NewObservations(pool)

	bayse := bayseclient.New(cfg.BayseAPIURL, cfg.BaysePublicKey)
	valid := validator.New()
	alr := alerter.New(alertsRepo)
	pol := poller.New(
		rulesRepo, bayse, obsRepo, valid, alr,
		time.Duration(cfg.PollInterval)*time.Second,
		time.Now, log,
	)

	server := api.NewServer(rulesRepo, bayse, valid, pool, log)
	r := chi.NewRouter()
	r.Mount("/api/v1", server.Router())

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		pol.Run(ctx)
	})

	wg.Go(func() {
		log.Info("http server listening", "addr", httpServer.Addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server", "err", err)
			stop()
		}
	})

	<-ctx.Done()
	log.Info("shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown", "err", err)
	}

	wg.Wait()
	log.Info("shutdown complete")
	return nil
}
