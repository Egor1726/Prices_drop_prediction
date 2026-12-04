package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
)

var iataRegexp = regexp.MustCompile(`^[A-Z]{3}$`)
var marketRegexp = regexp.MustCompile(`^[A-Z]{2}$`)

type CreateRouteInput struct {
	Origin      string
	Destination string
}

type RecordSnapshotInput struct {
	RouteID      int
	DepartDate   string
	ReturnDate   *string
	Stops        int16
	Price        float64
	Currency     string
	Market       string
	Airline      string
	FlightNumber string
	DepartureAt  *time.Time
	DurationMin  *int
	Link         string
	Source       string
}

type IngestPredictionInput struct {
	RouteID     int
	DepartDate  string
	Stops       int16
	PriceNow    float64
	HorizonDays int
	PDrop       float64
	ModelName   string
}

// RefreshPredictionInput identifies ONE flight (route + departure date, optionally a stops variant) and the
// horizon to predict for. Without Stops the cheapest current offer of that date is used.
type RefreshPredictionInput struct {
	RouteID     int
	DepartDate  string
	Stops       *int16
	HorizonDays int
}

type TicketDetails struct {
	Route            domain.TrackedRoute    `json:"route"`
	LatestPrices     []domain.LatestPrice   `json:"latest_prices"`
	LatestPrediction *domain.Prediction     `json:"latest_prediction,omitempty"`
	PriceHistory     []domain.PriceSnapshot `json:"price_history"`
	// Filled when depart_date is given: the flight the prediction is about and how far away it is.
	SelectedFlight       *domain.LatestPrice `json:"selected_flight,omitempty"`
	DaysToDeparture      *int                `json:"days_to_departure,omitempty"`
	EffectiveHorizonDays *int                `json:"effective_horizon_days,omitempty"`
}

type TicketService struct {
	routes             domain.RouteRepository
	predictions        domain.PredictionRepository
	mlClient           domain.MLClient
	maxAnalyzedFlights int
	defaultHorizonDays int
	allowedHorizons    []int
	now                func() time.Time
}

// TicketOption customizes TicketService.
type TicketOption func(*TicketService)

// WithDefaultHorizon sets the horizon used when a request does not carry one.
func WithDefaultHorizon(days int) TicketOption {
	return func(s *TicketService) {
		if days > 0 {
			s.defaultHorizonDays = days
		}
	}
}

// WithAllowedHorizons restricts horizons to the ones the ML service has a model for (default 7/14/30/60).
func WithAllowedHorizons(days []int) TicketOption {
	return func(s *TicketService) {
		if len(days) > 0 {
			s.allowedHorizons = slices.Sorted(slices.Values(days))
		}
	}
}

// WithClock replaces time.Now (tests).
func WithClock(now func() time.Time) TicketOption {
	return func(s *TicketService) { s.now = now }
}

func NewTicketService(
	routes domain.RouteRepository,
	predictions domain.PredictionRepository,
	mlClient domain.MLClient,
	maxAnalyzedFlights int,
	opts ...TicketOption,
) *TicketService {
	s := &TicketService{
		routes:             routes,
		predictions:        predictions,
		mlClient:           mlClient,
		maxAnalyzedFlights: maxAnalyzedFlights,
		defaultHorizonDays: 60,
		allowedHorizons:    slices.Clone(domain.DefaultAllowedHorizons),
		now:                time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// AllowedHorizons returns the horizons (days) predictions can be requested for.
func (s *TicketService) AllowedHorizons() []int {
	return slices.Clone(s.allowedHorizons)
}

// ValidateHorizon rejects horizons without a dedicated model (anything but 7/14/30/60 by default).
func (s *TicketService) ValidateHorizon(days int) error {
	return validateHorizon(days, s.allowedHorizons)
}

func validateHorizon(days int, allowed []int) error {
	if slices.Contains(allowed, days) {
		return nil
	}
	parts := make([]string, len(allowed))
	for i, h := range allowed {
		parts[i] = fmt.Sprint(h)
	}
	return fmt.Errorf("%w: horizon_days must be one of %s", domain.ErrValidation, strings.Join(parts, ", "))
}

// parseDepartDate parses a required YYYY-MM-DD departure date.
func parseDepartDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("%w: depart_date is required (YYYY-MM-DD)", domain.ErrValidation)
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: depart_date must be YYYY-MM-DD", domain.ErrValidation)
	}
	return parsed, nil
}

func (s *TicketService) MaxAnalyzedFlights() int {
	return s.maxAnalyzedFlights
}

func (s *TicketService) ListAirports(ctx context.Context) ([]domain.Airport, error) {
	airports, err := s.routes.ListAirports(ctx)
	if err != nil {
		return nil, err
	}
	if airports == nil {
		airports = []domain.Airport{}
	}
	return airports, nil
}

func (s *TicketService) CreateRoute(ctx context.Context, input CreateRouteInput) (domain.TrackedRoute, error) {
	origin := strings.ToUpper(strings.TrimSpace(input.Origin))
	dest := strings.ToUpper(strings.TrimSpace(input.Destination))

	if !iataRegexp.MatchString(origin) || !iataRegexp.MatchString(dest) {
		return domain.TrackedRoute{}, fmt.Errorf("%w: origin and destination must be 3-letter IATA codes", domain.ErrValidation)
	}
	if origin == dest {
		return domain.TrackedRoute{}, fmt.Errorf("%w: origin and destination cannot be identical", domain.ErrValidation)
	}

	originOK, err := s.routes.AirportExists(ctx, origin)
	if err != nil {
		return domain.TrackedRoute{}, err
	}
	destOK, err := s.routes.AirportExists(ctx, dest)
	if err != nil {
		return domain.TrackedRoute{}, err
	}
	if !originOK || !destOK {
		return domain.TrackedRoute{}, fmt.Errorf("%w: unknown airport IATA code", domain.ErrValidation)
	}

	return s.routes.CreateWithLimit(ctx, origin, dest, s.maxAnalyzedFlights)
}

func (s *TicketService) ListTickets(ctx context.Context) ([]domain.TicketOverview, error) {
	items, err := s.routes.ListActiveOverview(ctx, s.maxAnalyzedFlights)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.TicketOverview{}
	}
	return items, nil
}

func (s *TicketService) GetTicketDetails(ctx context.Context, routeID int, departDateStr string, stops *int16, horizonDays *int, historyLimit int) (TicketDetails, error) {
	if historyLimit <= 0 || historyLimit > 180 {
		historyLimit = 60
	}
	if horizonDays != nil {
		if err := s.ValidateHorizon(*horizonDays); err != nil {
			return TicketDetails{}, err
		}
	}
	route, err := s.routes.GetByID(ctx, routeID)
	if err != nil {
		return TicketDetails{}, err
	}

	var departDate *time.Time
	if strings.TrimSpace(departDateStr) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(departDateStr))
		if err != nil {
			return TicketDetails{}, fmt.Errorf("%w: depart_date must be YYYY-MM-DD", domain.ErrValidation)
		}
		departDate = &parsed
	}

	latestPrices, err := s.routes.ListLatestPrices(ctx, routeID, 20)
	if err != nil {
		return TicketDetails{}, err
	}
	if latestPrices == nil {
		latestPrices = []domain.LatestPrice{}
	}

	var selected *domain.LatestPrice
	var daysToDeparture, effective *int
	if departDate != nil {
		days := domain.DaysUntil(*departDate, s.now())
		daysToDeparture = &days
		if horizonDays != nil && days >= 1 {
			eff := domain.EffectiveHorizon(*horizonDays, days)
			effective = &eff
		}
		flight, err := s.routes.GetCheapestLatestPrice(ctx, routeID, *departDate, stops)
		switch {
		case err == nil:
			selected = &flight
			if stops == nil { // follow the cheapest variant of that date in the chart
				stops = &flight.Stops
			}
		case !errors.Is(err, domain.ErrNotFound):
			return TicketDetails{}, err
		}
	}

	var latestPred *domain.Prediction
	pred, err := s.predictions.GetLatest(ctx, routeID, departDate, horizonDays)
	if err == nil {
		latestPred = &pred
	} else if !errors.Is(err, domain.ErrNotFound) {
		return TicketDetails{}, err
	}

	history, err := s.routes.ListPriceHistory(ctx, routeID, departDate, stops, historyLimit)
	if err != nil {
		return TicketDetails{}, err
	}
	if history == nil {
		history = []domain.PriceSnapshot{}
	}

	return TicketDetails{
		Route:                route,
		LatestPrices:         latestPrices,
		LatestPrediction:     latestPred,
		PriceHistory:         history,
		SelectedFlight:       selected,
		DaysToDeparture:      daysToDeparture,
		EffectiveHorizonDays: effective,
	}, nil
}

// ListAvailableDates returns the cheapest current offer per future departure date of a route:
// the dates the user can pick a prediction for.
func (s *TicketService) ListAvailableDates(ctx context.Context, routeID int) ([]domain.AvailableDate, error) {
	if _, err := s.routes.GetByID(ctx, routeID); err != nil {
		return nil, err
	}
	dates, err := s.routes.ListAvailableDates(ctx, routeID, domain.DateOnly(s.now()))
	if err != nil {
		return nil, err
	}
	if dates == nil {
		dates = []domain.AvailableDate{}
	}
	return dates, nil
}

func (s *TicketService) DeactivateRoute(ctx context.Context, routeID int) error {
	return s.routes.Deactivate(ctx, routeID)
}

// RefreshPrediction predicts a price drop for ONE flight: the cheapest current offer of the chosen departure date.
//
// Early stopping: the observation window never extends past the departure date, so a 60-day request for a
// flight leaving in 31 days is effectively a 31-day window (EffectiveHorizonDays). The prediction is stored
// under the requested horizon.
func (s *TicketService) RefreshPrediction(ctx context.Context, in RefreshPredictionInput) (domain.Prediction, error) {
	horizon := in.HorizonDays
	if horizon == 0 {
		horizon = s.defaultHorizonDays
	}
	if err := s.ValidateHorizon(horizon); err != nil {
		return domain.Prediction{}, err
	}
	depart, err := parseDepartDate(in.DepartDate)
	if err != nil {
		return domain.Prediction{}, err
	}
	if in.Stops != nil && (*in.Stops < 0 || *in.Stops > 10) {
		return domain.Prediction{}, fmt.Errorf("%w: stops must be between 0 and 10", domain.ErrValidation)
	}
	days := domain.DaysUntil(depart, s.now())
	if days < 1 {
		return domain.Prediction{}, fmt.Errorf("%w: depart_date must be tomorrow or later", domain.ErrValidation)
	}
	effective := domain.EffectiveHorizon(horizon, days)

	route, err := s.routes.GetByID(ctx, in.RouteID)
	if err != nil {
		return domain.Prediction{}, err
	}
	if !route.IsActive {
		return domain.Prediction{}, fmt.Errorf("%w: cannot predict for inactive route", domain.ErrValidation)
	}

	flight, err := s.routes.GetCheapestLatestPrice(ctx, in.RouteID, depart, in.Stops)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.Prediction{}, fmt.Errorf("%w: no current price for departure date %s", domain.ErrValidation, depart.Format("2006-01-02"))
		}
		return domain.Prediction{}, err
	}

	history, err := s.mlHistory(ctx, in.RouteID, flight)
	if err != nil {
		return domain.Prediction{}, err
	}

	pred, err := s.mlClient.Predict(ctx, route, flight, history, horizon, effective)
	if err != nil {
		return domain.Prediction{}, err
	}
	pred.RouteID = route.RouteID
	pred.DepartDate = flight.DepartDate
	pred.Stops = flight.Stops
	pred.HorizonDays = horizon
	if pred.EffectiveHorizonDays <= 0 {
		pred.EffectiveHorizonDays = effective
	}

	return s.predictions.Create(ctx, pred)
}

// mlHistory builds what the model sees: the daily history of THIS flight plus the cross-section of the route
// (all offers of the latest observed day) used for the "price vs route median" feature.
func (s *TicketService) mlHistory(ctx context.Context, routeID int, flight domain.LatestPrice) ([]domain.PriceSnapshot, error) {
	depart := flight.DepartDate
	flightHistory, err := s.routes.ListPriceHistory(ctx, routeID, &depart, &flight.Stops, 60)
	if err != nil {
		return nil, err
	}
	crossSection, err := s.routes.ListRouteDaySnapshots(ctx, routeID, 200)
	if err != nil {
		return nil, err
	}
	return mergeSnapshots(flightHistory, crossSection), nil
}

func mergeSnapshots(parts ...[]domain.PriceSnapshot) []domain.PriceSnapshot {
	seen := make(map[string]struct{})
	var out []domain.PriceSnapshot
	for _, part := range parts {
		for _, snap := range part {
			key := fmt.Sprintf("%s|%s|%d", snap.ObservedDate.Format("2006-01-02"), snap.DepartDate.Format("2006-01-02"), snap.Stops)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, snap)
		}
	}
	return out
}

func (s *TicketService) IngestPrediction(ctx context.Context, input IngestPredictionInput) (domain.Prediction, error) {
	if input.PDrop < 0.0 || input.PDrop > 1.0 {
		return domain.Prediction{}, fmt.Errorf("%w: p_drop must be between 0.0 and 1.0", domain.ErrValidation)
	}
	if input.PriceNow < 0 {
		return domain.Prediction{}, fmt.Errorf("%w: price_now cannot be negative", domain.ErrValidation)
	}
	if input.Stops < 0 {
		return domain.Prediction{}, fmt.Errorf("%w: stops cannot be negative", domain.ErrValidation)
	}
	depDate, err := time.Parse("2006-01-02", strings.TrimSpace(input.DepartDate))
	if err != nil {
		return domain.Prediction{}, fmt.Errorf("%w: depart_date must be YYYY-MM-DD", domain.ErrValidation)
	}

	horizon := input.HorizonDays
	if horizon == 0 {
		horizon = s.defaultHorizonDays
	}
	if err := s.ValidateHorizon(horizon); err != nil {
		return domain.Prediction{}, err
	}
	days := domain.DaysUntil(depDate, s.now())
	if days < 1 {
		return domain.Prediction{}, fmt.Errorf("%w: depart_date must be tomorrow or later", domain.ErrValidation)
	}

	modelName := strings.TrimSpace(input.ModelName)
	if len(modelName) > 64 {
		return domain.Prediction{}, fmt.Errorf("%w: model_name too long", domain.ErrValidation)
	}

	route, err := s.routes.GetByID(ctx, input.RouteID)
	if err != nil {
		return domain.Prediction{}, err
	}
	if !route.IsActive {
		return domain.Prediction{}, fmt.Errorf("%w: route is not active", domain.ErrValidation)
	}

	now := s.now().UTC()
	return s.predictions.Create(ctx, domain.Prediction{
		PredictedAt:          now,
		ModelName:            modelName,
		ObservedDate:         domain.DateOnly(now),
		RouteID:              input.RouteID,
		DepartDate:           depDate,
		Stops:                input.Stops,
		PriceNow:             input.PriceNow,
		HorizonDays:          horizon,
		EffectiveHorizonDays: domain.EffectiveHorizon(horizon, days),
		PDrop:                input.PDrop,
		DropPredicted:        input.PDrop >= 0.5,
	})
}

func (s *TicketService) RecordPriceSnapshot(ctx context.Context, input RecordSnapshotInput) (domain.PriceSnapshot, error) {
	if input.Price <= 0 {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: price must be positive", domain.ErrValidation)
	}
	if input.Stops < 0 {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: stops cannot be negative", domain.ErrValidation)
	}
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if !iataRegexp.MatchString(currency) {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: currency must be a 3-letter ISO code", domain.ErrValidation)
	}
	market := strings.ToUpper(strings.TrimSpace(input.Market))
	if market == "" {
		market = "RU"
	}
	if !marketRegexp.MatchString(market) {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: market must be a 2-letter country code", domain.ErrValidation)
	}
	depDate, err := time.Parse("2006-01-02", strings.TrimSpace(input.DepartDate))
	if err != nil {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: depart_date must be YYYY-MM-DD", domain.ErrValidation)
	}
	var retDate *time.Time
	if input.ReturnDate != nil && strings.TrimSpace(*input.ReturnDate) != "" {
		parsedRet, err := time.Parse("2006-01-02", strings.TrimSpace(*input.ReturnDate))
		if err != nil {
			return domain.PriceSnapshot{}, fmt.Errorf("%w: return_date must be YYYY-MM-DD", domain.ErrValidation)
		}
		if parsedRet.Before(depDate) {
			return domain.PriceSnapshot{}, fmt.Errorf("%w: return_date cannot precede depart_date", domain.ErrValidation)
		}
		retDate = &parsedRet
	}

	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = "api"
	}
	if len(source) > 32 {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: source too long", domain.ErrValidation)
	}

	route, err := s.routes.GetByID(ctx, input.RouteID)
	if err != nil {
		return domain.PriceSnapshot{}, err
	}
	if !route.IsActive {
		return domain.PriceSnapshot{}, fmt.Errorf("%w: route is not active", domain.ErrValidation)
	}

	now := time.Now().UTC()
	return s.routes.UpsertPriceSnapshot(ctx, domain.PriceSnapshot{
		ObservedDate: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
		ObservedAt:   now,
		RouteID:      input.RouteID,
		DepartDate:   depDate,
		ReturnDate:   retDate,
		Stops:        input.Stops,
		Price:        input.Price,
		Currency:     currency,
		Market:       market,
		Airline:      strings.TrimSpace(input.Airline),
		FlightNumber: strings.ToUpper(strings.TrimSpace(input.FlightNumber)),
		DepartureAt:  input.DepartureAt,
		DurationMin:  input.DurationMin,
		FoundAt:      &now,
		Link:         strings.TrimSpace(input.Link),
		Source:       source,
	})
}
