//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/ceedeh/bayse-alerter/api"
	"github.com/ceedeh/bayse-alerter/db"
	"github.com/ceedeh/bayse-alerter/db/postgres/migrations"
	"github.com/ceedeh/bayse-alerter/db/postgres/repositories"
	"github.com/ceedeh/bayse-alerter/engine/alerter"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
	"github.com/ceedeh/bayse-alerter/engine/poller"
	"github.com/ceedeh/bayse-alerter/engine/validator"
)

type stubBayse struct {
	mu    sync.Mutex
	price float64
}

func (s *stubBayse) setPrice(p float64) {
	s.mu.Lock()
	s.price = p
	s.mu.Unlock()
}

func (s *stubBayse) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/pm/events/slug/", func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimPrefix(r.URL.Path, "/pm/events/slug/")
		s.mu.Lock()
		p := s.price
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(bayseclient.Event{
			Slug:   slug,
			Status: "open",
			Markets: []bayseclient.Market{
				{
					ID:            "m1",
					Status:        "open",
					Outcome1Label: "YES",
					Outcome1Price: p / 100,
					Outcome2Label: "NO",
					Outcome2Price: 1 - p/100,
				},
			},
		})
	})
	return mux
}

func startPostgres(t *testing.T, ctx context.Context) (*pgxpool.Pool, func()) {
	t.Helper()
	container, err := tcpostgres.Run(ctx, "postgres:16",
		tcpostgres.WithDatabase("bayse_alerter"),
		tcpostgres.WithUsername("bayse"),
		tcpostgres.WithPassword("bayse"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	pool, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool, func() {
		pool.Close()
		_ = container.Terminate(ctx)
	}
}

func alertCount(t *testing.T, alerts *repositories.Alerts, ctx context.Context) int {
	t.Helper()
	n, err := alerts.CountAlerts(ctx)
	if err != nil {
		t.Fatalf("count alerts: %v", err)
	}
	return n
}

func TestEndToEnd_FiresExactlyOnce(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := startPostgres(t, ctx)
	defer cleanup()

	rulesRepo := repositories.NewRules(pool)
	alertsRepo := repositories.NewAlerts(pool)
	obsRepo := repositories.NewObservations(pool)

	stub := &stubBayse{}
	bsrv := httptest.NewServer(stub.handler())
	defer bsrv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	bayse := bayseclient.New(bsrv.URL, "pk_test")
	valid := validator.New()
	alr := alerter.New(alertsRepo)

	apiSrv := api.NewServer(rulesRepo, bayse, valid, pool, log)
	router := apiSrv.Router()

	body := `{"eventSlug":"evt","rules":[
		{"marketId":"m1","outcome":"YES","type":"threshold","direction":"above","target":60}]}`
	req := httptest.NewRequest(http.MethodPost, "/rules", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /rules: expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	pol := poller.New(rulesRepo, bayse, obsRepo, valid, alr, time.Hour, time.Now, log)

	drive := func(price float64) {
		stub.setPrice(price)
		pol.Tick(ctx)
	}

	drive(58)
	if got := alertCount(t, alertsRepo, ctx); got != 0 {
		t.Fatalf("expected 0 alerts before crossing, got %d", got)
	}

	drive(61)
	drive(62)
	drive(63)
	if got := alertCount(t, alertsRepo, ctx); got != 1 {
		t.Fatalf("expected exactly 1 alert across the plateau, got %d", got)
	}

	drive(55)
	drive(64)
	if got := alertCount(t, alertsRepo, ctx); got != 2 {
		t.Fatalf("expected 2 alerts after re-arm and re-fire, got %d", got)
	}
}
