package ml

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
)

func TestHTTPClientPredict(t *testing.T) {
	route := domain.TrackedRoute{
		RouteID:     1,
		Origin:      "SVO",
		Destination: "LED",
		IsActive:    true,
	}
	latest := domain.LatestPrice{
		RouteID:      1,
		DepartDate:   time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC),
		Stops:        0,
		Price:        8500.00,
		Currency:     "RUB",
		ObservedDate: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC),
	}

	t.Run("retries transient 503 and parses prediction", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Internal-API-Key") != "secret-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(predictResponse{
				PDrop:                0.82,
				HorizonDays:          7,
				EffectiveHorizonDays: 7,
				ModelName:            "xgb-v1",
			})
		}))
		defer srv.Close()

		client := NewHTTPClient(srv.URL, "secret-key", 2*time.Second)
		pred, err := client.Predict(context.Background(), route, latest, nil, 7, 7)
		if err != nil {
			t.Fatalf("expected prediction after retry, got: %v", err)
		}
		if !pred.DropPredicted || pred.PDrop != 0.82 || pred.ModelName != "xgb-v1" {
			t.Fatalf("unexpected prediction: %+v", pred)
		}
		if calls.Load() != 2 {
			t.Fatalf("expected 2 attempts, got %d", calls.Load())
		}
	})

	t.Run("sends the chosen flight and both horizons, stores the requested one", func(t *testing.T) {
		var got predictRequest
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&got)
			// an older ML service that does not echo the effective window
			_ = json.NewEncoder(w).Encode(map[string]any{"p_drop": 0.3, "horizon_days": 31})
		}))
		defer srv.Close()

		client := NewHTTPClient(srv.URL, "", 2*time.Second)
		// 60 requested, the flight leaves in 31 days -> effective 31
		pred, err := client.Predict(context.Background(), route, latest, nil, 60, 31)
		if err != nil {
			t.Fatalf("predict: %v", err)
		}
		if got.DepartDate != "2027-02-10" || got.PriceNow != 8500 || got.HorizonDays != 60 || got.EffectiveHorizonDays != 31 {
			t.Fatalf("unexpected ML request: %+v", got)
		}
		if pred.HorizonDays != 60 || pred.EffectiveHorizonDays != 31 || !pred.DepartDate.Equal(latest.DepartDate) {
			t.Fatalf("expected requested=60 effective=31 for the chosen date, got %+v", pred)
		}
	})

	t.Run("rejects an effective horizon longer than the requested one", func(t *testing.T) {
		client := NewHTTPClient("http://127.0.0.1:1", "", time.Second)
		if _, err := client.Predict(context.Background(), route, latest, nil, 7, 14); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("returns ErrMLUnavailable when baseURL empty", func(t *testing.T) {
		client := NewHTTPClient("", "", time.Second)
		_, err := client.Predict(context.Background(), route, latest, nil, 60, 60)
		if !errors.Is(err, domain.ErrMLUnavailable) {
			t.Fatalf("expected ErrMLUnavailable, got %v", err)
		}
	})
}
