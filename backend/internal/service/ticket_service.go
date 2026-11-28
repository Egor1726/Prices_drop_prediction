package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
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

type TicketDetails struct {
	Route            domain.TrackedRoute    `json:"route"`
	LatestPrices     []domain.LatestPrice   `json:"latest_prices"`
	LatestPrediction *domain.Prediction     `json:"latest_prediction,omitempty"`
	PriceHistory     []domain.PriceSnapshot `json:"price_history"`
}

type TicketService struct {
	routes             domain.RouteRepository
	predictions        domain.PredictionRepository
	mlClient           domain.MLClient
	maxAnalyzedFlights int
	defaultHorizonDays int
}

func NewTicketService(
	routes domain.RouteRepository,
	predictions domain.PredictionRepository,
	mlClient domain.MLClient,
	maxAnalyzedFlights int,
	defaultHorizonDays ...int,
) *TicketService {
	horizon := 60
	if len(defaultHorizonDays) > 0 && defaultHorizonDays[0] > 0 {
		horizon = defaultHorizonDays[0]
	}
	return &TicketService{
		routes:             routes,
		predictions:        predictions,
		mlClient:           mlClient,
		maxAnalyzedFlights: maxAnalyzedFlights,
		defaultHorizonDays: horizon,
	}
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
	if horizonDays != nil && (*horizonDays < 1 || *horizonDays > 365) {
		return TicketDetails{}, fmt.Errorf("%w: horizon_days must be between 1 and 365", domain.ErrValidation)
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

	var latestPred *domain.Prediction
	pred, err := s.predictions.GetLatestByRouteID(ctx, routeID, horizonDays)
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
		Route:            route,
		LatestPrices:     latestPrices,
		LatestPrediction: latestPred,
		PriceHistory:     history,
	}, nil
}

func (s *TicketService) DeactivateRoute(ctx context.Context, routeID int) error {
	return s.routes.Deactivate(ctx, routeID)
}

func (s *TicketService) RefreshPrediction(ctx context.Context, routeID int, horizonDays int) (domain.Prediction, error) {
	if horizonDays == 0 {
		horizonDays = s.defaultHorizonDays
	}
	if horizonDays < 1 || horizonDays > 365 {
		return domain.Prediction{}, fmt.Errorf("%w: horizon_days must be between 1 and 365", domain.ErrValidation)
	}

	route, err := s.routes.GetByID(ctx, routeID)
	if err != nil {
		return domain.Prediction{}, err
	}
	if !route.IsActive {
		return domain.Prediction{}, fmt.Errorf("%w: cannot predict for inactive route", domain.ErrValidation)
	}

	latestPrices, err := s.routes.ListLatestPrices(ctx, routeID, 1)
	if err != nil {
		return domain.Prediction{}, err
	}
	var latest *domain.LatestPrice
	if len(latestPrices) > 0 {
		latest = &latestPrices[0]
	}

	history, err := s.routes.ListPriceHistory(ctx, routeID, nil, nil, 60)
	if err != nil {
		return domain.Prediction{}, err
	}

	pred, err := s.mlClient.Predict(ctx, route, latest, history, horizonDays)
	if err != nil {
		return domain.Prediction{}, err
	}

	return s.predictions.Create(ctx, pred)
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
		horizon = 60
	}
	if horizon < 1 || horizon > 365 {
		return domain.Prediction{}, fmt.Errorf("%w: horizon_days must be between 1 and 365", domain.ErrValidation)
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

	now := time.Now().UTC()
	return s.predictions.Create(ctx, domain.Prediction{
		PredictedAt:   now,
		ModelName:     modelName,
		ObservedDate:  time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
		RouteID:       input.RouteID,
		DepartDate:    depDate,
		Stops:         input.Stops,
		PriceNow:      input.PriceNow,
		HorizonDays:   horizon,
		PDrop:         input.PDrop,
		DropPredicted: input.PDrop >= 0.5,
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
