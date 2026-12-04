-- Predictions and alerts are now tied to ONE flight: (route, depart_date) + a horizon (7/14/30/60 days).
--
-- predictions_log.horizon_days stays the horizon REQUESTED by the user (the key predictions are looked up by).
-- predictions_log.effective_horizon_days is the real window = min(horizon_days, days to departure).

ALTER TABLE predictions_log ADD COLUMN IF NOT EXISTS effective_horizon_days INT;
UPDATE predictions_log SET effective_horizon_days = horizon_days WHERE effective_horizon_days IS NULL;
ALTER TABLE predictions_log ALTER COLUMN effective_horizon_days SET NOT NULL;
ALTER TABLE predictions_log
    ADD CONSTRAINT predictions_log_effective_horizon_check
    CHECK (effective_horizon_days > 0 AND effective_horizon_days <= 365);

CREATE INDEX IF NOT EXISTS idx_predictions_log_flight_horizon
    ON predictions_log (route_id, depart_date, horizon_days, predicted_at DESC);

-- Alerts used to be per route and carried no flight date, so they cannot be mapped onto the new
-- (route, depart_date, horizon) key. Existing route-level alerts are removed and have to be re-created.
DELETE FROM watchlist_alerts;

ALTER TABLE watchlist_alerts
    ADD COLUMN depart_date DATE NOT NULL,
    ADD COLUMN horizon_days INT NOT NULL CHECK (horizon_days > 0 AND horizon_days <= 365);

ALTER TABLE watchlist_alerts DROP CONSTRAINT IF EXISTS watchlist_alerts_user_id_route_id_key;
ALTER TABLE watchlist_alerts
    ADD CONSTRAINT watchlist_alerts_flight_key UNIQUE (user_id, route_id, depart_date, horizon_days);
