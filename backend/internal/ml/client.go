package ml

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
)

type HTTPClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewHTTPClient(baseURL, apiKey string, timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &HTTPClient{
		baseURL: baseURL,
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

type predictRequest struct {
	RouteID              int             `json:"route_id"`
	Origin               string          `json:"origin"`
	Destination          string          `json:"destination"`
	DepartDate           string          `json:"depart_date"`
	Stops                int16           `json:"stops"`
	PriceNow             float64         `json:"price_now"`
	Currency             string          `json:"currency"`
	HorizonDays          int             `json:"horizon_days"`
	EffectiveHorizonDays int             `json:"effective_horizon_days"`
	PriceHistory         []historyRecord `json:"price_history"`
}

type historyRecord struct {
	ObservedDate string  `json:"observed_date"`
	DepartDate   string  `json:"depart_date"`
	Stops        int16   `json:"stops"`
	Price        float64 `json:"price"`
	Currency     string  `json:"currency"`
}

type predictResponse struct {
	PDrop                float64 `json:"p_drop"`
	DropPredicted        *bool   `json:"drop_predicted,omitempty"`
	HorizonDays          int     `json:"horizon_days"`
	EffectiveHorizonDays int     `json:"effective_horizon_days"`
	ModelName            string  `json:"model_name"`
}

// Predict calls the Python ML service with short retries for transient failures.
//
// The prediction is made for ONE flight: `flight` is the cheapest current offer of the departure date the user
// picked. requestedHorizon is what the user asked for (7/14/30/60), effectiveHorizon is the real observation
// window min(requestedHorizon, days to departure). The stored prediction keeps the REQUESTED horizon (so it can
// be looked up again) and carries the effective one next to it.
func (c *HTTPClient) Predict(ctx context.Context, route domain.TrackedRoute, flight domain.LatestPrice, history []domain.PriceSnapshot, requestedHorizon, effectiveHorizon int) (domain.Prediction, error) {
	if c.baseURL == "" {
		return domain.Prediction{}, domain.ErrMLUnavailable
	}
	if requestedHorizon <= 0 || requestedHorizon > 365 {
		return domain.Prediction{}, fmt.Errorf("%w: horizon_days must be between 1 and 365", domain.ErrValidation)
	}
	if effectiveHorizon <= 0 || effectiveHorizon > requestedHorizon {
		return domain.Prediction{}, fmt.Errorf("%w: effective horizon must be between 1 and the requested horizon", domain.ErrValidation)
	}

	records := make([]historyRecord, 0, len(history))
	for _, h := range history {
		records = append(records, historyRecord{
			ObservedDate: h.ObservedDate.Format("2006-01-02"),
			DepartDate:   h.DepartDate.Format("2006-01-02"),
			Stops:        h.Stops,
			Price:        h.Price,
			Currency:     h.Currency,
		})
	}

	reqBody := predictRequest{
		RouteID:              route.RouteID,
		Origin:               route.Origin,
		Destination:          route.Destination,
		DepartDate:           flight.DepartDate.Format("2006-01-02"),
		Stops:                flight.Stops,
		PriceNow:             flight.Price,
		Currency:             flight.Currency,
		HorizonDays:          requestedHorizon,
		EffectiveHorizonDays: effectiveHorizon,
		PriceHistory:         records,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return domain.Prediction{}, fmt.Errorf("marshal ml request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return domain.Prediction{}, ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
		}

		pred, retryable, err := c.doPredict(ctx, route.RouteID, flight, requestedHorizon, effectiveHorizon, payload)
		if err == nil {
			return pred, nil
		}
		lastErr = err
		if !retryable {
			break
		}
	}

	return domain.Prediction{}, fmt.Errorf("%w: %v", domain.ErrMLUnavailable, lastErr)
}

func (c *HTTPClient) doPredict(
	ctx context.Context,
	routeID int,
	flight domain.LatestPrice,
	requestedHorizon, effectiveHorizon int,
	payload []byte,
) (domain.Prediction, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/predict", bytes.NewReader(payload))
	if err != nil {
		return domain.Prediction{}, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("X-Internal-API-Key", c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return domain.Prediction{}, true, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 500 {
		return domain.Prediction{}, true, fmt.Errorf("ml service returned status %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return domain.Prediction{}, false, fmt.Errorf("ml service returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return domain.Prediction{}, true, err
	}

	var parsed predictResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return domain.Prediction{}, false, fmt.Errorf("decode ml response: %w", err)
	}
	if parsed.PDrop < 0 || parsed.PDrop > 1 {
		return domain.Prediction{}, false, fmt.Errorf("invalid p_drop: %v", parsed.PDrop)
	}
	// The service echoes the effective window it used; fall back to ours if an older service does not.
	if parsed.EffectiveHorizonDays <= 0 || parsed.EffectiveHorizonDays > requestedHorizon {
		parsed.EffectiveHorizonDays = effectiveHorizon
	}
	if parsed.ModelName == "" {
		parsed.ModelName = "baseline-v1"
	}

	dropPredicted := parsed.PDrop >= 0.5
	if parsed.DropPredicted != nil {
		dropPredicted = *parsed.DropPredicted
	}

	return domain.Prediction{
		PredictedAt:          time.Now().UTC(),
		ModelName:            parsed.ModelName,
		ObservedDate:         flight.ObservedDate,
		RouteID:              routeID,
		DepartDate:           flight.DepartDate,
		Stops:                flight.Stops,
		PriceNow:             flight.Price,
		HorizonDays:          requestedHorizon,
		EffectiveHorizonDays: parsed.EffectiveHorizonDays,
		PDrop:                parsed.PDrop,
		DropPredicted:        dropPredicted,
	}, false, nil
}
