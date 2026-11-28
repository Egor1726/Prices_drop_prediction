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
	RouteID      int             `json:"route_id"`
	Origin       string          `json:"origin"`
	Destination  string          `json:"destination"`
	DepartDate   string          `json:"depart_date"`
	Stops        int16           `json:"stops"`
	PriceNow     float64         `json:"price_now"`
	Currency     string          `json:"currency"`
	HorizonDays  int             `json:"horizon_days"`
	PriceHistory []historyRecord `json:"price_history"`
}

type historyRecord struct {
	ObservedDate string  `json:"observed_date"`
	DepartDate   string  `json:"depart_date"`
	Stops        int16   `json:"stops"`
	Price        float64 `json:"price"`
	Currency     string  `json:"currency"`
}

type predictResponse struct {
	PDrop         float64 `json:"p_drop"`
	DropPredicted *bool   `json:"drop_predicted,omitempty"`
	HorizonDays   int     `json:"horizon_days"`
	ModelName     string  `json:"model_name"`
}

// Predict calls the Python ML service with short retries for transient failures.
func (c *HTTPClient) Predict(ctx context.Context, route domain.TrackedRoute, latest *domain.LatestPrice, history []domain.PriceSnapshot, horizonDays int) (domain.Prediction, error) {
	if c.baseURL == "" {
		return domain.Prediction{}, domain.ErrMLUnavailable
	}
	if horizonDays <= 0 {
		horizonDays = 60
	}
	if horizonDays > 365 {
		return domain.Prediction{}, fmt.Errorf("%w: horizon_days must be between 1 and 365", domain.ErrValidation)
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

	now := time.Now().UTC()
	departDate := now.AddDate(0, 0, 30)
	var stops int16
	var priceNow float64
	currency := "RUB"
	observedDate := now

	if latest != nil {
		departDate = latest.DepartDate
		stops = latest.Stops
		priceNow = latest.Price
		currency = latest.Currency
		observedDate = latest.ObservedDate
	} else if len(history) > 0 {
		departDate = history[0].DepartDate
		stops = history[0].Stops
		priceNow = history[0].Price
		currency = history[0].Currency
		observedDate = history[0].ObservedDate
	}

	reqBody := predictRequest{
		RouteID:      route.RouteID,
		Origin:       route.Origin,
		Destination:  route.Destination,
		DepartDate:   departDate.Format("2006-01-02"),
		Stops:        stops,
		PriceNow:     priceNow,
		Currency:     currency,
		HorizonDays:  horizonDays,
		PriceHistory: records,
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

		pred, retryable, err := c.doPredict(ctx, route.RouteID, observedDate, departDate, stops, priceNow, horizonDays, payload)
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
	observedDate, departDate time.Time,
	stops int16,
	priceNow float64,
	requestedHorizon int,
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
	if parsed.HorizonDays <= 0 {
		parsed.HorizonDays = requestedHorizon
	}
	if parsed.ModelName == "" {
		parsed.ModelName = "baseline-v1"
	}

	dropPredicted := parsed.PDrop >= 0.5
	if parsed.DropPredicted != nil {
		dropPredicted = *parsed.DropPredicted
	}

	return domain.Prediction{
		PredictedAt:   time.Now().UTC(),
		ModelName:     parsed.ModelName,
		ObservedDate:  observedDate,
		RouteID:       routeID,
		DepartDate:    departDate,
		Stops:         stops,
		PriceNow:      priceNow,
		HorizonDays:   parsed.HorizonDays,
		PDrop:         parsed.PDrop,
		DropPredicted: dropPredicted,
	}, false, nil
}
