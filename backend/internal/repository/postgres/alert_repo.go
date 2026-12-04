package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AlertRepo struct {
	pool *pgxpool.Pool
}

func NewAlertRepo(pool *pgxpool.Pool) *AlertRepo {
	return &AlertRepo{pool: pool}
}

func (r *AlertRepo) Upsert(ctx context.Context, alert domain.WatchlistAlert) (domain.WatchlistAlert, error) {
	if alert.ID == uuid.Nil {
		alert.ID = uuid.New()
	}
	now := time.Now().UTC()

	const query = `
		INSERT INTO watchlist_alerts (id, user_id, route_id, depart_date, horizon_days, target_price, min_probability, is_enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
		ON CONFLICT (user_id, route_id, depart_date, horizon_days)
		DO UPDATE SET
			target_price = EXCLUDED.target_price,
			min_probability = EXCLUDED.min_probability,
			is_enabled = EXCLUDED.is_enabled,
			updated_at = EXCLUDED.updated_at
		RETURNING id, user_id, route_id, depart_date, horizon_days, target_price::double precision, min_probability::double precision, is_enabled, created_at, updated_at`

	var out domain.WatchlistAlert
	err := r.pool.QueryRow(ctx, query,
		alert.ID, alert.UserID, alert.RouteID, alert.DepartDate, alert.HorizonDays,
		alert.TargetPrice, alert.MinProbability, alert.IsEnabled, now,
	).Scan(
		&out.ID, &out.UserID, &out.RouteID, &out.DepartDate, &out.HorizonDays, &out.TargetPrice, &out.MinProbability,
		&out.IsEnabled, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return domain.WatchlistAlert{}, fmt.Errorf("upsert watchlist alert: %w", err)
	}
	return out, nil
}

func (r *AlertRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]domain.AlertStatus, error) {
	const query = `
		SELECT
			a.id, a.user_id, a.route_id, a.depart_date, a.horizon_days, a.target_price::double precision, a.min_probability::double precision, a.is_enabled, a.created_at, a.updated_at,
			tr.origin, tr.destination, tr.is_active, tr.added_at,
			lp.depart_date, lp.stops, lp.price::double precision, lp.currency, lp.airline, lp.departure_at, lp.observed_date, lp.link,
			p.prediction_id, p.predicted_at, p.model_id, mv.name, p.observed_date, p.depart_date, p.stops, p.price_now::double precision, p.horizon_days, p.effective_horizon_days, p.p_drop::double precision
		FROM watchlist_alerts a
		JOIN tracked_route tr ON tr.route_id = a.route_id
		LEFT JOIN LATERAL (
			SELECT depart_date, stops, price, currency, airline, departure_at, observed_date, link
			FROM latest_price
			WHERE route_id = tr.route_id AND depart_date = a.depart_date
			ORDER BY price ASC, stops ASC
			LIMIT 1
		) lp ON TRUE
		LEFT JOIN LATERAL (
			SELECT prediction_id, predicted_at, model_id, observed_date, depart_date, stops, price_now, horizon_days, effective_horizon_days, p_drop
			FROM predictions_log
			WHERE route_id = tr.route_id
			  AND depart_date = a.depart_date
			  AND horizon_days = a.horizon_days
			ORDER BY predicted_at DESC
			LIMIT 1
		) p ON TRUE
		LEFT JOIN model_version mv ON mv.model_id = p.model_id
		WHERE a.user_id = $1 AND tr.is_active = TRUE
		ORDER BY a.updated_at DESC`

	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list user alerts: %w", err)
	}
	defer rows.Close()

	var result []domain.AlertStatus
	for rows.Next() {
		var a domain.WatchlistAlert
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
			&a.ID, &a.UserID, &a.RouteID, &a.DepartDate, &a.HorizonDays, &a.TargetPrice, &a.MinProbability, &a.IsEnabled, &a.CreatedAt, &a.UpdatedAt,
			&rt.Origin, &rt.Destination, &rt.IsActive, &rt.AddedAt,
			&lpDepart, &lpStops, &lpPrice, &lpCurrency, &lpAirline, &lpDepartureAt, &lpObserved, &lpLink,
			&pID, &pAt, &pModelID, &pModelName, &pObsDate, &pDepDate, &pStops, &pPriceNow, &pHorizon, &pEffHorizon, &pDrop,
		); err != nil {
			return nil, fmt.Errorf("scan alert status: %w", err)
		}
		rt.RouteID = a.RouteID

		status := domain.AlertStatus{
			Alert: a,
			Route: rt,
		}
		if lpDepart != nil && lpStops != nil && lpPrice != nil && lpCurrency != nil && lpObserved != nil {
			status.LatestPrice = &domain.LatestPrice{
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
			status.LatestPrediction = &domain.Prediction{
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
		result = append(result, status)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user alerts: %w", err)
	}
	return result, nil
}

func (r *AlertRepo) DeleteByUserFlight(ctx context.Context, userID uuid.UUID, routeID int, departDate time.Time, horizonDays int) error {
	const query = `
		DELETE FROM watchlist_alerts
		WHERE user_id = $1 AND route_id = $2 AND depart_date = $3::date AND horizon_days = $4`
	tag, err := r.pool.Exec(ctx, query, userID, routeID, departDate, horizonDays)
	if err != nil {
		return fmt.Errorf("delete watchlist alert: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
