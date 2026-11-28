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
	ListLatestPrices(ctx context.Context, routeID int, limit int) ([]LatestPrice, error)
	ListPriceHistory(ctx context.Context, routeID int, departDate *time.Time, stops *int16, limit int) ([]PriceSnapshot, error)
	UpsertPriceSnapshot(ctx context.Context, snapshot PriceSnapshot) (PriceSnapshot, error)
}

type PredictionRepository interface {
	EnsureModelVersion(ctx context.Context, name string, horizonDays int) (ModelVersion, error)
	GetProductionModel(ctx context.Context) (ModelVersion, error)
	Create(ctx context.Context, pred Prediction) (Prediction, error)
	GetLatestByRouteID(ctx context.Context, routeID int, horizonDays *int) (Prediction, error)
}

type AlertRepository interface {
	Upsert(ctx context.Context, alert WatchlistAlert) (WatchlistAlert, error)
	ListByUser(ctx context.Context, userID uuid.UUID) ([]AlertStatus, error)
	DeleteByUserAndRoute(ctx context.Context, userID uuid.UUID, routeID int) error
}

type HealthChecker interface {
	Ping(ctx context.Context) error
}

type MLClient interface {
	Predict(ctx context.Context, route TrackedRoute, latest *LatestPrice, history []PriceSnapshot, horizonDays int) (Prediction, error)
}
