package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/KiRy6A/Prices_drop_prediction/internal/repository/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Runs only with a real database:
//
//	TEST_DATABASE_URL=postgres://user:pass@localhost:5432/testdb?sslmode=disable go test ./internal/repository/postgres/
//
// The database is migrated in place (all migrations, incl. 003_flight_level_predictions) and the test only
// touches rows it creates itself.
func TestFlightLevelQueries(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	flights := postgres.NewFlightRepo(pool)
	preds := postgres.NewPredictionRepo(pool)
	alerts := postgres.NewAlertRepo(pool)

	// fixtures: a user, a route (unique per run) and offers for two future dates and one past date
	userID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, password_hash, full_name) VALUES ($1, $2, 'x', 'T')`, userID, userID.String()+"@example.test"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	route, err := flights.CreateWithLimit(ctx, "SVO", "LED", 1000)
	if err != nil {
		t.Fatalf("create route: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM tracked_route WHERE route_id = $1`, route.RouteID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	})

	today := domain.DateOnly(time.Now())
	d20, d45, past := today.AddDate(0, 0, 20), today.AddDate(0, 0, 45), today.AddDate(0, 0, -2)
	snap := func(depart time.Time, stops int16, price float64, observed time.Time) {
		t.Helper()
		if _, err := flights.UpsertPriceSnapshot(ctx, domain.PriceSnapshot{
			RouteID: route.RouteID, DepartDate: depart, Stops: stops, Price: price, Currency: "RUB",
			Airline: "SU", ObservedDate: observed, ObservedAt: observed.Add(9 * time.Hour),
		}); err != nil {
			t.Fatalf("upsert snapshot: %v", err)
		}
	}
	snap(d20, 0, 9000, today.AddDate(0, 0, -1))
	snap(d20, 0, 8000, today)
	snap(d20, 1, 6500, today) // cheaper variant with a stop
	snap(d45, 0, 12000, today)
	snap(past, 0, 5000, today)

	// cheapest variant of a date, or one explicit stops variant
	best, err := flights.GetCheapestLatestPrice(ctx, route.RouteID, d20, nil)
	if err != nil || best.Price != 6500 || best.Stops != 1 {
		t.Fatalf("expected the 1-stop offer 6500, got %+v (%v)", best, err)
	}
	direct := int16(0)
	best, err = flights.GetCheapestLatestPrice(ctx, route.RouteID, d20, &direct)
	if err != nil || best.Price != 8000 || best.Stops != 0 {
		t.Fatalf("expected the direct offer 8000, got %+v (%v)", best, err)
	}
	if _, err := flights.GetCheapestLatestPrice(ctx, route.RouteID, today.AddDate(0, 0, 33), nil); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for a date without offers, got %v", err)
	}

	// date picker: one cheapest row per FUTURE date
	dates, err := flights.ListAvailableDates(ctx, route.RouteID, today)
	if err != nil || len(dates) != 2 || !dates[0].DepartDate.Equal(d20) || dates[0].MinPrice != 6500 || !dates[1].DepartDate.Equal(d45) {
		t.Fatalf("unexpected available dates: %+v (%v)", dates, err)
	}

	// the offers list no longer contains departed dates
	latest, err := flights.ListLatestPrices(ctx, route.RouteID, 20)
	if err != nil {
		t.Fatalf("list latest prices: %v", err)
	}
	for _, lp := range latest {
		if lp.DepartDate.Before(today) {
			t.Fatalf("departed date leaked into latest prices: %+v", lp)
		}
	}

	// cross-section = every offer of the most recent observed day
	cross, err := flights.ListRouteDaySnapshots(ctx, route.RouteID, 200)
	if err != nil || len(cross) != 4 {
		t.Fatalf("expected 4 offers of the latest day, got %d (%v)", len(cross), err)
	}

	// predictions: stored per (date, requested horizon) with the effective window next to it
	create := func(depart time.Time, horizon, effective int, p float64) domain.Prediction {
		t.Helper()
		out, err := preds.Create(ctx, domain.Prediction{
			PredictedAt: time.Now().UTC(), ModelName: "it-model", ObservedDate: today, RouteID: route.RouteID,
			DepartDate: depart, Stops: 1, PriceNow: 6500, HorizonDays: horizon, EffectiveHorizonDays: effective, PDrop: p,
		})
		if err != nil {
			t.Fatalf("create prediction: %v", err)
		}
		return out
	}
	create(d20, 60, 20, 0.30)
	create(d20, 14, 14, 0.55)
	create(d45, 60, 45, 0.90)
	create(d20, 60, 20, 0.35) // newer for the same flight and horizon

	h60, h14 := 60, 14
	got, err := preds.GetLatest(ctx, route.RouteID, &d20, &h60)
	if err != nil || got.PDrop < 0.349 || got.PDrop > 0.351 || got.EffectiveHorizonDays != 20 || got.HorizonDays != 60 {
		t.Fatalf("expected newest d20/60 prediction (0.35, effective 20), got %+v (%v)", got, err)
	}
	got, err = preds.GetLatest(ctx, route.RouteID, &d20, &h14)
	if err != nil || got.PDrop < 0.549 || got.PDrop > 0.551 {
		t.Fatalf("expected d20/14 prediction 0.55, got %+v (%v)", got, err)
	}
	other := today.AddDate(0, 0, 33)
	if _, err := preds.GetLatest(ctx, route.RouteID, &other, nil); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for a date without predictions, got %v", err)
	}

	// alerts: one per (route, date, horizon); status carries THAT flight's price and prediction
	upsert := func(depart time.Time, horizon int, minProb float64) domain.WatchlistAlert {
		t.Helper()
		a, err := alerts.Upsert(ctx, domain.WatchlistAlert{
			UserID: userID, RouteID: route.RouteID, DepartDate: depart, HorizonDays: horizon, MinProbability: minProb, IsEnabled: true,
		})
		if err != nil {
			t.Fatalf("upsert alert: %v", err)
		}
		return a
	}
	upsert(d20, 60, 0.7)
	upsert(d20, 14, 0.7)
	upsert(d45, 60, 0.7)
	upsert(d20, 14, 0.4) // same key: updates, does not duplicate

	list, err := alerts.ListByUser(ctx, userID)
	if err != nil || len(list) != 3 {
		t.Fatalf("expected 3 alerts, got %d (%v)", len(list), err)
	}
	for _, st := range list {
		switch {
		case st.Alert.DepartDate.Equal(d20) && st.Alert.HorizonDays == 60:
			if st.LatestPrice == nil || st.LatestPrice.Price != 6500 || st.LatestPrediction == nil || st.LatestPrediction.PDrop < 0.349 || st.LatestPrediction.PDrop > 0.351 {
				t.Fatalf("d20/60 alert has the wrong price/prediction: %+v", st)
			}
		case st.Alert.DepartDate.Equal(d20) && st.Alert.HorizonDays == 14:
			if st.Alert.MinProbability < 0.39 || st.Alert.MinProbability > 0.41 || st.LatestPrediction == nil || st.LatestPrediction.HorizonDays != 14 {
				t.Fatalf("d20/14 alert has the wrong data: %+v", st)
			}
		case st.Alert.DepartDate.Equal(d45):
			if st.LatestPrice == nil || st.LatestPrice.Price != 12000 || st.LatestPrediction == nil || st.LatestPrediction.EffectiveHorizonDays != 45 {
				t.Fatalf("d45 alert has the wrong data: %+v", st)
			}
		default:
			t.Fatalf("unexpected alert %+v", st.Alert)
		}
	}

	// overview (dashboard) still works with the new column
	if _, err := flights.ListActiveOverview(ctx, 100); err != nil {
		t.Fatalf("overview: %v", err)
	}

	if err := alerts.DeleteByUserFlight(ctx, userID, route.RouteID, d20, 7); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for a horizon without alert, got %v", err)
	}
	if err := alerts.DeleteByUserFlight(ctx, userID, route.RouteID, d20, 14); err != nil {
		t.Fatalf("delete alert: %v", err)
	}
	if list, _ = alerts.ListByUser(ctx, userID); len(list) != 2 {
		t.Fatalf("expected 2 alerts after delete, got %d", len(list))
	}
}
