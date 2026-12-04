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

type PredictionRepo struct {
	pool *pgxpool.Pool
}

func NewPredictionRepo(pool *pgxpool.Pool) *PredictionRepo {
	return &PredictionRepo{pool: pool}
}

func (r *PredictionRepo) EnsureModelVersion(ctx context.Context, name string, horizonDays int) (domain.ModelVersion, error) {
	if name == "" {
		name = "baseline-v1"
	}
	if horizonDays <= 0 {
		horizonDays = 60
	}

	const query = `
		INSERT INTO model_version (name, horizon_days, is_production)
		VALUES ($1, $2, FALSE)
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
		RETURNING model_id, name, horizon_days, drop_pct::double precision, trained_at, train_end_date, artifact_uri, is_production`

	var mv domain.ModelVersion
	err := r.pool.QueryRow(ctx, query, name, horizonDays).Scan(
		&mv.ModelID, &mv.Name, &mv.HorizonDays, &mv.DropPct, &mv.TrainedAt,
		&mv.TrainEndDate, &mv.ArtifactURI, &mv.IsProduction,
	)
	if err != nil {
		return domain.ModelVersion{}, fmt.Errorf("ensure model version: %w", err)
	}
	return mv, nil
}

func (r *PredictionRepo) GetProductionModel(ctx context.Context) (domain.ModelVersion, error) {
	const query = `
		SELECT model_id, name, horizon_days, drop_pct::double precision, trained_at, train_end_date, artifact_uri, is_production
		FROM model_version
		ORDER BY is_production DESC, trained_at DESC
		LIMIT 1`

	var mv domain.ModelVersion
	err := r.pool.QueryRow(ctx, query).Scan(
		&mv.ModelID, &mv.Name, &mv.HorizonDays, &mv.DropPct, &mv.TrainedAt,
		&mv.TrainEndDate, &mv.ArtifactURI, &mv.IsProduction,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return r.EnsureModelVersion(ctx, "baseline-v1", 60)
		}
		return domain.ModelVersion{}, fmt.Errorf("get production model: %w", err)
	}
	return mv, nil
}

func (r *PredictionRepo) Create(ctx context.Context, pred domain.Prediction) (domain.Prediction, error) {
	if pred.PredictedAt.IsZero() {
		pred.PredictedAt = time.Now().UTC()
	}
	if pred.ObservedDate.IsZero() {
		now := pred.PredictedAt.UTC()
		pred.ObservedDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	if pred.HorizonDays <= 0 {
		pred.HorizonDays = 60
	}
	if pred.EffectiveHorizonDays <= 0 {
		pred.EffectiveHorizonDays = pred.HorizonDays
	}
	if pred.ModelID == 0 {
		var mv domain.ModelVersion
		var err error
		if pred.ModelName != "" {
			mv, err = r.EnsureModelVersion(ctx, pred.ModelName, pred.HorizonDays)
		} else {
			mv, err = r.GetProductionModel(ctx)
		}
		if err != nil {
			return domain.Prediction{}, err
		}
		pred.ModelID = mv.ModelID
		pred.ModelName = mv.Name
	}

	const query = `
		INSERT INTO predictions_log (
			predicted_at, model_id, observed_date, route_id, depart_date,
			stops, price_now, horizon_days, effective_horizon_days, p_drop
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING prediction_id, predicted_at, model_id, observed_date, route_id,
		          depart_date, stops, price_now::double precision, horizon_days, effective_horizon_days, p_drop::double precision`

	var out domain.Prediction
	err := r.pool.QueryRow(ctx, query,
		pred.PredictedAt, pred.ModelID, pred.ObservedDate, pred.RouteID, pred.DepartDate,
		pred.Stops, pred.PriceNow, pred.HorizonDays, pred.EffectiveHorizonDays, pred.PDrop,
	).Scan(
		&out.PredictionID, &out.PredictedAt, &out.ModelID, &out.ObservedDate, &out.RouteID,
		&out.DepartDate, &out.Stops, &out.PriceNow, &out.HorizonDays, &out.EffectiveHorizonDays, &out.PDrop,
	)
	if err != nil {
		return domain.Prediction{}, fmt.Errorf("insert prediction log: %w", err)
	}
	out.ModelName = pred.ModelName
	out.DropPredicted = out.PDrop >= 0.5
	return out, nil
}

func (r *PredictionRepo) GetLatest(ctx context.Context, routeID int, departDate *time.Time, horizonDays *int) (domain.Prediction, error) {
	const query = `
		SELECT p.prediction_id, p.predicted_at, p.model_id, mv.name, p.observed_date,
		       p.route_id, p.depart_date, p.stops, p.price_now::double precision, p.horizon_days,
		       p.effective_horizon_days, p.p_drop::double precision
		FROM predictions_log p
		JOIN model_version mv ON mv.model_id = p.model_id
		WHERE p.route_id = $1
		  AND ($2::date IS NULL OR p.depart_date = $2::date)
		  AND ($3::int IS NULL OR p.horizon_days = $3::int)
		ORDER BY p.predicted_at DESC
		LIMIT 1`

	var out domain.Prediction
	err := r.pool.QueryRow(ctx, query, routeID, departDate, horizonDays).Scan(
		&out.PredictionID, &out.PredictedAt, &out.ModelID, &out.ModelName, &out.ObservedDate,
		&out.RouteID, &out.DepartDate, &out.Stops, &out.PriceNow, &out.HorizonDays, &out.EffectiveHorizonDays, &out.PDrop,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Prediction{}, domain.ErrNotFound
		}
		return domain.Prediction{}, fmt.Errorf("get latest prediction: %w", err)
	}
	out.DropPredicted = out.PDrop >= 0.5
	return out, nil
}
