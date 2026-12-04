package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const routesLockKey int64 = 7429105

type FlightRepo struct {
	pool *pgxpool.Pool
}

func NewFlightRepo(pool *pgxpool.Pool) *FlightRepo {
	return &FlightRepo{pool: pool}
}

func (r *FlightRepo) ListAirports(ctx context.Context) ([]domain.Airport, error) {
	const query = `
		SELECT iata_code, name, city_code, country_code, time_zone, lat, lon
		FROM airports
		ORDER BY iata_code ASC`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list airports: %w", err)
	}
	defer rows.Close()

	var out []domain.Airport
	for rows.Next() {
		var a domain.Airport
		if err := rows.Scan(&a.IATACode, &a.Name, &a.CityCode, &a.CountryCode, &a.TimeZone, &a.Lat, &a.Lon); err != nil {
			return nil, fmt.Errorf("scan airport: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate airports: %w", err)
	}
	return out, nil
}

func (r *FlightRepo) AirportExists(ctx context.Context, iataCode string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM airports WHERE iata_code = $1)`, iataCode).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check airport exists: %w", err)
	}
	return exists, nil
}

// CreateWithLimit atomically enforces the MVP cap on active tracked routes.
func (r *FlightRepo) CreateWithLimit(ctx context.Context, origin, destination string, maxActiveRoutes int) (domain.TrackedRoute, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.TrackedRoute{}, fmt.Errorf("begin create route tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize active route creation so concurrent requests cannot bypass the 5-route MVP cap.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, routesLockKey); err != nil {
		return domain.TrackedRoute{}, fmt.Errorf("acquire routes lock: %w", err)
	}

	var activeCount int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM tracked_route WHERE is_active = TRUE`).Scan(&activeCount); err != nil {
		return domain.TrackedRoute{}, fmt.Errorf("count active routes: %w", err)
	}
	if activeCount >= maxActiveRoutes {
		return domain.TrackedRoute{}, domain.ErrFlightLimitReached
	}

	const insertQuery = `
		INSERT INTO tracked_route (origin, destination, is_active, added_at)
		VALUES ($1, $2, TRUE, $3)
		RETURNING route_id, origin, destination, is_active, added_at`

	var out domain.TrackedRoute
	err = tx.QueryRow(ctx, insertQuery, origin, destination, time.Now().UTC()).Scan(
		&out.RouteID, &out.Origin, &out.Destination, &out.IsActive, &out.AddedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.TrackedRoute{}, domain.ErrConflict
		}
		return domain.TrackedRoute{}, fmt.Errorf("insert tracked route: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.TrackedRoute{}, fmt.Errorf("commit create route tx: %w", err)
	}
	return out, nil
}

func (r *FlightRepo) ListActiveOverview(ctx context.Context, limit int) ([]domain.TicketOverview, error) {
	const query = `
		SELECT
			tr.route_id, tr.origin, tr.destination, tr.is_active, tr.added_at,
			lp.depart_date, lp.stops, lp.price::double precision, lp.currency, lp.airline, lp.departure_at, lp.observed_date, lp.link,
			p.prediction_id, p.predicted_at, p.model_id, mv.name, p.observed_date, p.depart_date, p.stops, p.price_now::double precision, p.horizon_days, p.effective_horizon_days, p.p_drop::double precision
		FROM tracked_route tr
		LEFT JOIN LATERAL (
			SELECT depart_date, stops, price, currency, airline, departure_at, observed_date, link
			FROM latest_price
			WHERE route_id = tr.route_id
			ORDER BY price ASC, depart_date ASC
			LIMIT 1
		) lp ON TRUE
		LEFT JOIN LATERAL (
			SELECT prediction_id, predicted_at, model_id, observed_date, depart_date, stops, price_now, horizon_days, effective_horizon_days, p_drop
			FROM predictions_log
			WHERE route_id = tr.route_id
			ORDER BY predicted_at DESC
			LIMIT 1
		) p ON TRUE
		LEFT JOIN model_version mv ON mv.model_id = p.model_id
		WHERE tr.is_active = TRUE
		ORDER BY tr.added_at DESC
		LIMIT $1`

	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("list active routes overview: %w", err)
	}
	defer rows.Close()

	var result []domain.TicketOverview
	for rows.Next() {
		var rt domain.TrackedRoute
		var lpDepart, lpObserved *time.Time
		var lpStops *int16
		var lpPrice *float64
		var lpCurrency, lpAirline, lpLink *string
		var lpDepartureAt *time.Time

		var pID *int64
		var pAt, pObsDate, pDepDate *time.Time
		var pModelID, pHorizon, pEffHorizon *int
		var pModelName *string
		var pStops *int16
		var pPriceNow, pDrop *float64

		if err := rows.Scan(
			&rt.RouteID, &rt.Origin, &rt.Destination, &rt.IsActive, &rt.AddedAt,
			&lpDepart, &lpStops, &lpPrice, &lpCurrency, &lpAirline, &lpDepartureAt, &lpObserved, &lpLink,
			&pID, &pAt, &pModelID, &pModelName, &pObsDate, &pDepDate, &pStops, &pPriceNow, &pHorizon, &pEffHorizon, &pDrop,
		); err != nil {
			return nil, fmt.Errorf("scan route overview: %w", err)
		}

		item := domain.TicketOverview{Route: rt}
		if lpDepart != nil && lpStops != nil && lpPrice != nil && lpCurrency != nil && lpObserved != nil {
			item.LatestPrice = &domain.LatestPrice{
				RouteID:      rt.RouteID,
				DepartDate:   *lpDepart,
				Stops:        *lpStops,
				Price:        *lpPrice,
				Currency:     *lpCurrency,
				Airline:      derefString(lpAirline),
				DepartureAt:  lpDepartureAt,
				ObservedDate: *lpObserved,
				Link:         derefString(lpLink),
			}
		}
		if pID != nil && pAt != nil && pModelID != nil && pObsDate != nil && pDepDate != nil && pStops != nil && pPriceNow != nil && pHorizon != nil && pEffHorizon != nil && pDrop != nil {
			item.LatestPrediction = &domain.Prediction{
				PredictionID:         *pID,
				PredictedAt:          *pAt,
				ModelID:              *pModelID,
				ModelName:            derefString(pModelName),
				ObservedDate:         *pObsDate,
				RouteID:              rt.RouteID,
				DepartDate:           *pDepDate,
				Stops:                *pStops,
				PriceNow:             *pPriceNow,
				HorizonDays:          *pHorizon,
				EffectiveHorizonDays: *pEffHorizon,
				PDrop:                *pDrop,
				DropPredicted:        *pDrop >= 0.5,
			}
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active routes overview: %w", err)
	}
	return result, nil
}

func (r *FlightRepo) GetByID(ctx context.Context, routeID int) (domain.TrackedRoute, error) {
	const query = `
		SELECT route_id, origin, destination, is_active, added_at
		FROM tracked_route
		WHERE route_id = $1`

	var out domain.TrackedRoute
	err := r.pool.QueryRow(ctx, query, routeID).Scan(
		&out.RouteID, &out.Origin, &out.Destination, &out.IsActive, &out.AddedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TrackedRoute{}, domain.ErrNotFound
		}
		return domain.TrackedRoute{}, fmt.Errorf("get route by id: %w", err)
	}
	return out, nil
}

func (r *FlightRepo) Deactivate(ctx context.Context, routeID int) error {
	const query = `
		UPDATE tracked_route
		SET is_active = FALSE
		WHERE route_id = $1 AND is_active = TRUE`

	tag, err := r.pool.Exec(ctx, query, routeID)
	if err != nil {
		return fmt.Errorf("deactivate route: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *FlightRepo) ListLatestPrices(ctx context.Context, routeID int, limit int) ([]domain.LatestPrice, error) {
	const query = `
		SELECT route_id, depart_date, stops, price::double precision, currency, airline, departure_at, observed_date, link
		FROM latest_price
		WHERE route_id = $1
		  AND depart_date >= (NOW() AT TIME ZONE 'UTC')::date
		ORDER BY depart_date ASC, stops ASC
		LIMIT $2`

	rows, err := r.pool.Query(ctx, query, routeID, limit)
	if err != nil {
		return nil, fmt.Errorf("list latest prices: %w", err)
	}
	defer rows.Close()

	var out []domain.LatestPrice
	for rows.Next() {
		var lp domain.LatestPrice
		if err := rows.Scan(
			&lp.RouteID, &lp.DepartDate, &lp.Stops, &lp.Price, &lp.Currency,
			&lp.Airline, &lp.DepartureAt, &lp.ObservedDate, &lp.Link,
		); err != nil {
			return nil, fmt.Errorf("scan latest price: %w", err)
		}
		out = append(out, lp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest prices: %w", err)
	}
	return out, nil
}

func (r *FlightRepo) GetCheapestLatestPrice(ctx context.Context, routeID int, departDate time.Time, stops *int16) (domain.LatestPrice, error) {
	const query = `
		SELECT route_id, depart_date, stops, price::double precision, currency, airline, departure_at, observed_date, link
		FROM latest_price
		WHERE route_id = $1
		  AND depart_date = $2::date
		  AND ($3::smallint IS NULL OR stops = $3::smallint)
		ORDER BY price ASC, stops ASC
		LIMIT 1`

	var lp domain.LatestPrice
	err := r.pool.QueryRow(ctx, query, routeID, departDate, stops).Scan(
		&lp.RouteID, &lp.DepartDate, &lp.Stops, &lp.Price, &lp.Currency,
		&lp.Airline, &lp.DepartureAt, &lp.ObservedDate, &lp.Link,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.LatestPrice{}, domain.ErrNotFound
		}
		return domain.LatestPrice{}, fmt.Errorf("get cheapest latest price: %w", err)
	}
	return lp, nil
}

func (r *FlightRepo) ListAvailableDates(ctx context.Context, routeID int, after time.Time) ([]domain.AvailableDate, error) {
	const query = `
		SELECT DISTINCT ON (depart_date)
		       depart_date, stops, price::double precision, currency, airline, observed_date
		FROM latest_price
		WHERE route_id = $1 AND depart_date > $2::date
		ORDER BY depart_date ASC, price ASC, stops ASC`

	rows, err := r.pool.Query(ctx, query, routeID, after)
	if err != nil {
		return nil, fmt.Errorf("list available dates: %w", err)
	}
	defer rows.Close()

	var out []domain.AvailableDate
	for rows.Next() {
		var d domain.AvailableDate
		if err := rows.Scan(&d.DepartDate, &d.Stops, &d.MinPrice, &d.Currency, &d.Airline, &d.ObservedDate); err != nil {
			return nil, fmt.Errorf("scan available date: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate available dates: %w", err)
	}
	return out, nil
}

func (r *FlightRepo) ListRouteDaySnapshots(ctx context.Context, routeID int, limit int) ([]domain.PriceSnapshot, error) {
	const query = `
		SELECT observed_date, observed_at, run_id, route_id, depart_date, return_date,
		       stops, price::double precision, currency, market, airline, flight_number,
		       departure_at, duration_min, found_at, link, source
		FROM price_snapshot
		WHERE route_id = $1
		  AND observed_date = (SELECT MAX(observed_date) FROM price_snapshot WHERE route_id = $1)
		ORDER BY depart_date ASC, stops ASC
		LIMIT $2`

	rows, err := r.pool.Query(ctx, query, routeID, limit)
	if err != nil {
		return nil, fmt.Errorf("list route day snapshots: %w", err)
	}
	defer rows.Close()

	var out []domain.PriceSnapshot
	for rows.Next() {
		var s domain.PriceSnapshot
		if err := rows.Scan(
			&s.ObservedDate, &s.ObservedAt, &s.RunID, &s.RouteID, &s.DepartDate, &s.ReturnDate,
			&s.Stops, &s.Price, &s.Currency, &s.Market, &s.Airline, &s.FlightNumber,
			&s.DepartureAt, &s.DurationMin, &s.FoundAt, &s.Link, &s.Source,
		); err != nil {
			return nil, fmt.Errorf("scan route day snapshot: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate route day snapshots: %w", err)
	}
	return out, nil
}

func (r *FlightRepo) ListPriceHistory(ctx context.Context, routeID int, departDate *time.Time, stops *int16, limit int) ([]domain.PriceSnapshot, error) {
	const query = `
		SELECT observed_date, observed_at, run_id, route_id, depart_date, return_date,
		       stops, price::double precision, currency, market, airline, flight_number,
		       departure_at, duration_min, found_at, link, source
		FROM price_snapshot
		WHERE route_id = $1
		  AND ($2::date IS NULL OR depart_date = $2::date)
		  AND ($3::smallint IS NULL OR stops = $3::smallint)
		ORDER BY observed_date DESC, observed_at DESC
		LIMIT $4`

	rows, err := r.pool.Query(ctx, query, routeID, departDate, stops, limit)
	if err != nil {
		return nil, fmt.Errorf("list price history: %w", err)
	}
	defer rows.Close()

	var history []domain.PriceSnapshot
	for rows.Next() {
		var s domain.PriceSnapshot
		if err := rows.Scan(
			&s.ObservedDate, &s.ObservedAt, &s.RunID, &s.RouteID, &s.DepartDate, &s.ReturnDate,
			&s.Stops, &s.Price, &s.Currency, &s.Market, &s.Airline, &s.FlightNumber,
			&s.DepartureAt, &s.DurationMin, &s.FoundAt, &s.Link, &s.Source,
		); err != nil {
			return nil, fmt.Errorf("scan price snapshot: %w", err)
		}
		history = append(history, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate price history: %w", err)
	}
	return history, nil
}

func (r *FlightRepo) UpsertPriceSnapshot(ctx context.Context, s domain.PriceSnapshot) (domain.PriceSnapshot, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.PriceSnapshot{}, fmt.Errorf("begin upsert snapshot tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	now := time.Now().UTC()
	if s.ObservedAt.IsZero() {
		s.ObservedAt = now
	}
	if s.ObservedDate.IsZero() {
		s.ObservedDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	if s.Market == "" {
		s.Market = "RU"
	}
	if s.Source == "" {
		s.Source = "api"
	}

	const snapQuery = `
		INSERT INTO price_snapshot (
			observed_date, observed_at, run_id, route_id, depart_date, return_date,
			stops, price, currency, market, airline, flight_number,
			departure_at, duration_min, found_at, link, source
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		ON CONFLICT (observed_date, route_id, depart_date, stops)
		DO UPDATE SET
			observed_at = EXCLUDED.observed_at,
			price = EXCLUDED.price,
			currency = EXCLUDED.currency,
			airline = EXCLUDED.airline,
			flight_number = EXCLUDED.flight_number,
			departure_at = EXCLUDED.departure_at,
			duration_min = EXCLUDED.duration_min,
			link = EXCLUDED.link,
			source = EXCLUDED.source
		RETURNING observed_date, observed_at, run_id, route_id, depart_date, return_date,
		          stops, price::double precision, currency, market, airline, flight_number,
		          departure_at, duration_min, found_at, link, source`

	var out domain.PriceSnapshot
	err = tx.QueryRow(ctx, snapQuery,
		s.ObservedDate, s.ObservedAt, s.RunID, s.RouteID, s.DepartDate, s.ReturnDate,
		s.Stops, s.Price, s.Currency, s.Market, s.Airline, s.FlightNumber,
		s.DepartureAt, s.DurationMin, s.FoundAt, s.Link, s.Source,
	).Scan(
		&out.ObservedDate, &out.ObservedAt, &out.RunID, &out.RouteID, &out.DepartDate, &out.ReturnDate,
		&out.Stops, &out.Price, &out.Currency, &out.Market, &out.Airline, &out.FlightNumber,
		&out.DepartureAt, &out.DurationMin, &out.FoundAt, &out.Link, &out.Source,
	)
	if err != nil {
		return domain.PriceSnapshot{}, fmt.Errorf("upsert price snapshot: %w", err)
	}

	const latestQuery = `
		INSERT INTO latest_price (route_id, depart_date, stops, price, currency, airline, departure_at, observed_date, link)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (route_id, depart_date, stops)
		DO UPDATE SET
			price = EXCLUDED.price,
			currency = EXCLUDED.currency,
			airline = EXCLUDED.airline,
			departure_at = EXCLUDED.departure_at,
			observed_date = EXCLUDED.observed_date,
			link = EXCLUDED.link`

	if _, err := tx.Exec(ctx, latestQuery,
		out.RouteID, out.DepartDate, out.Stops, out.Price, out.Currency,
		out.Airline, out.DepartureAt, out.ObservedDate, out.Link,
	); err != nil {
		return domain.PriceSnapshot{}, fmt.Errorf("upsert latest price: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.PriceSnapshot{}, fmt.Errorf("commit upsert snapshot tx: %w", err)
	}
	return out, nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
