package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound           = errors.New("resource not found")
	ErrConflict           = errors.New("resource already exists")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrValidation         = errors.New("validation failed")
	ErrFlightLimitReached = errors.New("mvp limit reached: maximum analyzed routes exceeded")
	ErrMLUnavailable      = errors.New("ml prediction service unavailable")
)

type UserRole string

const (
	RoleUser  UserRole = "user"
	RoleAdmin UserRole = "admin"
)

type User struct {
	ID           uuid.UUID `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	FullName     string    `json:"full_name"`
	Role         UserRole  `json:"role"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type RefreshToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	UserAgent string
	IPAddress string
	CreatedAt time.Time
}

type Airport struct {
	IATACode    string  `json:"iata_code"`
	Name        string  `json:"name"`
	CityCode    string  `json:"city_code"`
	CountryCode string  `json:"country_code"`
	TimeZone    string  `json:"time_zone"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
}

type TrackedRoute struct {
	RouteID     int       `json:"route_id"`
	Origin      string    `json:"origin"`
	Destination string    `json:"destination"`
	IsActive    bool      `json:"is_active"`
	AddedAt     time.Time `json:"added_at"`
}

type LatestPrice struct {
	RouteID      int        `json:"route_id"`
	DepartDate   time.Time  `json:"depart_date"`
	Stops        int16      `json:"stops"`
	Price        float64    `json:"price"`
	Currency     string     `json:"currency"`
	Airline      string     `json:"airline"`
	DepartureAt  *time.Time `json:"departure_at,omitempty"`
	ObservedDate time.Time  `json:"observed_date"`
	Link         string     `json:"link,omitempty"`
}

type PriceSnapshot struct {
	ObservedDate time.Time  `json:"observed_date"`
	ObservedAt   time.Time  `json:"observed_at"`
	RunID        *int64     `json:"run_id,omitempty"`
	RouteID      int        `json:"route_id"`
	DepartDate   time.Time  `json:"depart_date"`
	ReturnDate   *time.Time `json:"return_date,omitempty"`
	Stops        int16      `json:"stops"`
	Price        float64    `json:"price"`
	Currency     string     `json:"currency"`
	Market       string     `json:"market"`
	Airline      string     `json:"airline"`
	FlightNumber string     `json:"flight_number"`
	DepartureAt  *time.Time `json:"departure_at,omitempty"`
	DurationMin  *int       `json:"duration_min,omitempty"`
	FoundAt      *time.Time `json:"found_at,omitempty"`
	Link         string     `json:"link,omitempty"`
	Source       string     `json:"source"`
}

type ModelVersion struct {
	ModelID      int        `json:"model_id"`
	Name         string     `json:"name"`
	HorizonDays  int        `json:"horizon_days"`
	DropPct      float64    `json:"drop_pct"`
	TrainedAt    time.Time  `json:"trained_at"`
	TrainEndDate *time.Time `json:"train_end_date,omitempty"`
	ArtifactURI  string     `json:"artifact_uri,omitempty"`
	IsProduction bool       `json:"is_production"`
}

type Prediction struct {
	PredictionID int64     `json:"prediction_id"`
	PredictedAt  time.Time `json:"predicted_at"`
	ModelID      int       `json:"model_id"`
	ModelName    string    `json:"model_name,omitempty"`
	ObservedDate time.Time `json:"observed_date"`
	RouteID      int       `json:"route_id"`
	DepartDate   time.Time `json:"depart_date"`
	Stops        int16     `json:"stops"`
	PriceNow     float64   `json:"price_now"`
	// HorizonDays is the horizon the user asked for (7/14/30/60) and the key predictions are looked up by.
	HorizonDays int `json:"horizon_days"`
	// EffectiveHorizonDays = min(HorizonDays, days to departure at prediction time): the real window.
	EffectiveHorizonDays int     `json:"effective_horizon_days"`
	PDrop                float64 `json:"p_drop"`
	DropPredicted        bool    `json:"drop_predicted"`
}

// AvailableDate is the cheapest current offer for one departure date (used by the date picker).
type AvailableDate struct {
	DepartDate   time.Time `json:"depart_date"`
	Stops        int16     `json:"stops"`
	MinPrice     float64   `json:"min_price"`
	Currency     string    `json:"currency"`
	Airline      string    `json:"airline"`
	ObservedDate time.Time `json:"observed_date"`
}

type TicketOverview struct {
	Route            TrackedRoute `json:"route"`
	LatestPrice      *LatestPrice `json:"latest_price,omitempty"`
	LatestPrediction *Prediction  `json:"latest_prediction,omitempty"`
}

type WatchlistAlert struct {
	ID             uuid.UUID `json:"id"`
	UserID         uuid.UUID `json:"user_id"`
	RouteID        int       `json:"route_id"`
	DepartDate     time.Time `json:"depart_date"`
	HorizonDays    int       `json:"horizon_days"`
	TargetPrice    *float64  `json:"target_price,omitempty"`
	MinProbability float64   `json:"min_probability"`
	IsEnabled      bool      `json:"is_enabled"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type AlertStatus struct {
	Alert            WatchlistAlert `json:"alert"`
	Route            TrackedRoute   `json:"route"`
	LatestPrice      *LatestPrice   `json:"latest_price,omitempty"`
	LatestPrediction *Prediction    `json:"latest_prediction,omitempty"`
	// DaysToDeparture / EffectiveHorizonDays are recomputed on every read: as the flight gets closer the
	// window shrinks and the alert moves to the model of a shorter horizon (e.g. 14d -> 7d).
	DaysToDeparture      int    `json:"days_to_departure"`
	EffectiveHorizonDays int    `json:"effective_horizon_days"`
	Expired              bool   `json:"expired"`
	Triggered            bool   `json:"triggered"`
	TriggerReason        string `json:"trigger_reason,omitempty"`
}
