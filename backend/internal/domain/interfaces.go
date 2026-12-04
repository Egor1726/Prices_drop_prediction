package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type UserRepository interface {
	Create(ctx context.Context, user User) (User, error)
	GetByEmail(ctx context.Context, email string) (User, error)
	GetByID(ctx context.Context, id uuid.UUID) (User, error)
	UpdateProfile(ctx context.Context, id uuid.UUID, fullName string) (User, error)
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
}

type RefreshTokenRepository interface {
	Create(ctx context.Context, token RefreshToken) error
	GetByHash(ctx context.Context, tokenHash string) (RefreshToken, error)
	RevokeByHash(ctx context.Context, tokenHash string, revokedAt time.Time) error
	RevokeAllForUser(ctx context.Context, userID uuid.UUID, revokedAt time.Time) error
}

type RouteRepository interface {
	ListAirports(ctx context.Context) ([]Airport, error)
	AirportExists(ctx context.Context, iataCode string) (bool, error)
	CreateWithLimit(ctx context.Context, origin, destination string, maxActiveRoutes int) (TrackedRoute, error)
	ListActiveOverview(ctx context.Context, limit int) ([]TicketOverview, error)
	GetByID(ctx context.Context, routeID int) (TrackedRoute, error)
	Deactivate(ctx context.Context, routeID int) error
	// ListLatestPrices returns current offers for departures from today on (earliest first).
	ListLatestPrices(ctx context.Context, routeID int, limit int) ([]LatestPrice, error)
	// GetCheapestLatestPrice returns the cheapest current offer for one departure date (optionally one stops variant).
	GetCheapestLatestPrice(ctx context.Context, routeID int, departDate time.Time, stops *int16) (LatestPrice, error)
	// ListAvailableDates returns the cheapest current offer per departure date strictly after `after`.
	ListAvailableDates(ctx context.Context, routeID int, after time.Time) ([]AvailableDate, error)
	// ListRouteDaySnapshots returns all route snapshots of the most recent observed day (cross-section for ML).
	ListRouteDaySnapshots(ctx context.Context, routeID int, limit int) ([]PriceSnapshot, error)
	ListPriceHistory(ctx context.Context, routeID int, departDate *time.Time, stops *int16, limit int) ([]PriceSnapshot, error)
	UpsertPriceSnapshot(ctx context.Context, snapshot PriceSnapshot) (PriceSnapshot, error)
}

type PredictionRepository interface {
	EnsureModelVersion(ctx context.Context, name string, horizonDays int) (ModelVersion, error)
	GetProductionModel(ctx context.Context) (ModelVersion, error)
	Create(ctx context.Context, pred Prediction) (Prediction, error)
	// GetLatest returns the newest prediction of a route, optionally for one departure date and/or horizon.
	GetLatest(ctx context.Context, routeID int, departDate *time.Time, horizonDays *int) (Prediction, error)
}

type AlertRepository interface {
	Upsert(ctx context.Context, alert WatchlistAlert) (WatchlistAlert, error)
	ListByUser(ctx context.Context, userID uuid.UUID) ([]AlertStatus, error)
	DeleteByUserFlight(ctx context.Context, userID uuid.UUID, routeID int, departDate time.Time, horizonDays int) error
}

type HealthChecker interface {
	Ping(ctx context.Context) error
}

type MLClient interface {
	// Predict scores one flight (the cheapest offer of the chosen departure date). requestedHorizon is what the
	// user picked; effectiveHorizon = min(requestedHorizon, days to departure) is the real observation window.
	Predict(ctx context.Context, route TrackedRoute, flight LatestPrice, history []PriceSnapshot, requestedHorizon, effectiveHorizon int) (Prediction, error)
}
