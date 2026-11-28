package service

import (
	"context"
	"fmt"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/google/uuid"
)

type UpsertAlertInput struct {
	UserID         uuid.UUID
	RouteID        int
	TargetPrice    *float64
	MinProbability float64
	IsEnabled      bool
}

type AlertService struct {
	alerts domain.AlertRepository
	routes domain.RouteRepository
}

func NewAlertService(alerts domain.AlertRepository, routes domain.RouteRepository) *AlertService {
	return &AlertService{
		alerts: alerts,
		routes: routes,
	}
}

func (s *AlertService) UpsertAlert(ctx context.Context, input UpsertAlertInput) (domain.WatchlistAlert, error) {
	if input.MinProbability < 0.0 || input.MinProbability > 1.0 {
		return domain.WatchlistAlert{}, fmt.Errorf("%w: min_probability must be between 0.0 and 1.0", domain.ErrValidation)
	}
	if input.TargetPrice != nil && *input.TargetPrice <= 0 {
		return domain.WatchlistAlert{}, fmt.Errorf("%w: target_price must be positive", domain.ErrValidation)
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
		TargetPrice:    input.TargetPrice,
		MinProbability: input.MinProbability,
		IsEnabled:      input.IsEnabled,
	})
}

func (s *AlertService) ListAlerts(ctx context.Context, userID uuid.UUID) ([]domain.AlertStatus, error) {
	items, err := s.alerts.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.AlertStatus{}
	}
	for i := range items {
		items[i].Triggered, items[i].TriggerReason = evaluateAlertTrigger(items[i])
	}
	return items, nil
}

func (s *AlertService) DeleteAlert(ctx context.Context, userID uuid.UUID, routeID int) error {
	return s.alerts.DeleteByUserAndRoute(ctx, userID, routeID)
}

func evaluateAlertTrigger(status domain.AlertStatus) (bool, string) {
	if !status.Alert.IsEnabled {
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
