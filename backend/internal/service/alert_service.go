package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/google/uuid"
)

// maxRefreshesPerList bounds how many stale predictions one GET /alerts may re-score (ML calls are slow).
const maxRefreshesPerList = 3

// FlightPredictor re-scores one flight and knows which horizons are valid. TicketService implements it.
type FlightPredictor interface {
	RefreshPrediction(ctx context.Context, in RefreshPredictionInput) (domain.Prediction, error)
	ValidateHorizon(days int) error
}

// UpsertAlertInput describes an alert on ONE flight: (route, departure date) watched on a chosen horizon.
type UpsertAlertInput struct {
	UserID         uuid.UUID
	RouteID        int
	DepartDate     string
	HorizonDays    int
	TargetPrice    *float64
	MinProbability float64
	IsEnabled      bool
}

type AlertService struct {
	alerts    domain.AlertRepository
	routes    domain.RouteRepository
	predictor FlightPredictor
	now       func() time.Time
}

// AlertOption customizes AlertService.
type AlertOption func(*AlertService)

// WithAlertClock replaces time.Now (tests).
func WithAlertClock(now func() time.Time) AlertOption {
	return func(s *AlertService) { s.now = now }
}

// NewAlertService wires the alert use cases. predictor may not be nil: it validates horizons and
// keeps the predictions behind the alerts fresh.
func NewAlertService(alerts domain.AlertRepository, routes domain.RouteRepository, predictor FlightPredictor, opts ...AlertOption) *AlertService {
	s := &AlertService{
		alerts:    alerts,
		routes:    routes,
		predictor: predictor,
		now:       time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *AlertService) UpsertAlert(ctx context.Context, input UpsertAlertInput) (domain.WatchlistAlert, error) {
	if input.MinProbability < 0.0 || input.MinProbability > 1.0 {
		return domain.WatchlistAlert{}, fmt.Errorf("%w: min_probability must be between 0.0 and 1.0", domain.ErrValidation)
	}
	if input.TargetPrice != nil && *input.TargetPrice <= 0 {
		return domain.WatchlistAlert{}, fmt.Errorf("%w: target_price must be positive", domain.ErrValidation)
	}
	if err := s.predictor.ValidateHorizon(input.HorizonDays); err != nil {
		return domain.WatchlistAlert{}, err
	}
	depart, err := parseDepartDate(input.DepartDate)
	if err != nil {
		return domain.WatchlistAlert{}, err
	}
	if domain.DaysUntil(depart, s.now()) < 1 {
		return domain.WatchlistAlert{}, fmt.Errorf("%w: depart_date must be tomorrow or later", domain.ErrValidation)
	}

	route, err := s.routes.GetByID(ctx, input.RouteID)
	if err != nil {
		return domain.WatchlistAlert{}, err
	}
	if !route.IsActive {
		return domain.WatchlistAlert{}, fmt.Errorf("%w: cannot watch inactive route", domain.ErrValidation)
	}

	return s.alerts.Upsert(ctx, domain.WatchlistAlert{
		ID:             uuid.New(),
		UserID:         input.UserID,
		RouteID:        input.RouteID,
		DepartDate:     depart,
		HorizonDays:    input.HorizonDays,
		TargetPrice:    input.TargetPrice,
		MinProbability: input.MinProbability,
		IsEnabled:      input.IsEnabled,
	})
}

// ListAlerts returns the user's alerts with their state computed for TODAY.
//
// The window of an alert is min(horizon, days to departure), so it shrinks as the flight gets closer and the
// alert moves to the model of a shorter horizon (14d -> 7d once the nearest model changes). Predictions that
// were made on an earlier day, or for a different effective window, are re-scored here (best effort, at most
// maxRefreshesPerList per call). Alerts of flights that already left are marked expired and never fire.
func (s *AlertService) ListAlerts(ctx context.Context, userID uuid.UUID) ([]domain.AlertStatus, error) {
	items, err := s.alerts.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.AlertStatus{}
	}

	today := domain.DateOnly(s.now())
	refreshed := 0
	for i := range items {
		item := &items[i]
		days := domain.DaysUntil(item.Alert.DepartDate, today)
		item.DaysToDeparture = days
		if days < 1 {
			item.Expired = true
			continue
		}
		item.EffectiveHorizonDays = domain.EffectiveHorizon(item.Alert.HorizonDays, days)

		if item.Alert.IsEnabled && refreshed < maxRefreshesPerList && predictionIsStale(item, today) {
			refreshed++
			pred, err := s.predictor.RefreshPrediction(ctx, RefreshPredictionInput{
				RouteID:     item.Alert.RouteID,
				DepartDate:  item.Alert.DepartDate.Format("2006-01-02"),
				HorizonDays: item.Alert.HorizonDays,
			})
			if err != nil {
				slog.Warn("alert prediction refresh failed", "alert_id", item.Alert.ID, "route_id", item.Alert.RouteID, "error", err)
			} else {
				item.LatestPrediction = &pred
			}
		}
		item.Triggered, item.TriggerReason = evaluateAlertTrigger(*item)
	}
	return items, nil
}

func (s *AlertService) DeleteAlert(ctx context.Context, userID uuid.UUID, routeID int, departDate string, horizonDays int) error {
	depart, err := parseDepartDate(departDate)
	if err != nil {
		return err
	}
	if err := s.predictor.ValidateHorizon(horizonDays); err != nil {
		return err
	}
	return s.alerts.DeleteByUserFlight(ctx, userID, routeID, depart, horizonDays)
}

// predictionIsStale reports whether the stored prediction no longer describes today's situation.
func predictionIsStale(item *domain.AlertStatus, today time.Time) bool {
	p := item.LatestPrediction
	if p == nil {
		return true
	}
	if domain.DateOnly(p.PredictedAt).Before(today) {
		return true
	}
	return p.EffectiveHorizonDays != item.EffectiveHorizonDays
}

func evaluateAlertTrigger(status domain.AlertStatus) (bool, string) {
	if !status.Alert.IsEnabled || status.Expired {
		return false, ""
	}
	if status.Alert.TargetPrice != nil && status.LatestPrice != nil &&
		status.LatestPrice.Price > 0 && status.LatestPrice.Price <= *status.Alert.TargetPrice {
		return true, "target_price_reached"
	}
	if status.LatestPrediction != nil && status.LatestPrediction.PDrop >= status.Alert.MinProbability {
		return true, "predicted_drop_probability_met"
	}
	return false, ""
}
