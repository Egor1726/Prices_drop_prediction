CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ============================================================================
-- Reference tables (from bd.png)
-- ============================================================================

CREATE TABLE IF NOT EXISTS airports (
    iata_code CHAR(3) PRIMARY KEY CHECK (iata_code ~ '^[A-Z]{3}$'),
    name TEXT NOT NULL,
    city_code CHAR(3) NOT NULL CHECK (city_code ~ '^[A-Z]{3}$'),
    country_code CHAR(2) NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    time_zone TEXT NOT NULL DEFAULT 'UTC',
    lat DOUBLE PRECISION NOT NULL DEFAULT 0,
    lon DOUBLE PRECISION NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS calendar (
    day DATE NOT NULL,
    country_code CHAR(2) NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    is_holiday BOOLEAN NOT NULL DEFAULT FALSE,
    holiday_name TEXT NOT NULL DEFAULT '',
    is_school_break BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (day, country_code)
);

-- ============================================================================
-- Core MVP route tracking (max 5 active routes)
-- ============================================================================

CREATE TABLE IF NOT EXISTS tracked_route (
    route_id SERIAL PRIMARY KEY,
    origin CHAR(3) NOT NULL REFERENCES airports(iata_code),
    destination CHAR(3) NOT NULL REFERENCES airports(iata_code),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (origin <> destination)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_tracked_route_active_unique
    ON tracked_route (origin, destination)
    WHERE is_active = TRUE;

CREATE INDEX IF NOT EXISTS idx_tracked_route_is_active
    ON tracked_route (is_active, added_at DESC);

-- ============================================================================
-- Scraper / API collection pipeline tables (from bd.png)
-- ============================================================================

CREATE TABLE IF NOT EXISTS collection_run (
    run_id BIGSERIAL PRIMARY KEY,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'running',
    requests_total INT NOT NULL DEFAULT 0,
    requests_failed INT NOT NULL DEFAULT 0,
    rows_inserted INT NOT NULL DEFAULT 0,
    note TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS collection_request (
    request_id BIGSERIAL PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES collection_run(run_id) ON DELETE CASCADE,
    route_id INT NOT NULL REFERENCES tracked_route(route_id) ON DELETE CASCADE,
    depart_month DATE NOT NULL,
    direct_only BOOLEAN NOT NULL DEFAULT FALSE,
    http_status INT,
    n_results INT NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS raw_response (
    request_id BIGINT NOT NULL REFERENCES collection_request(request_id) ON DELETE CASCADE,
    requested_at TIMESTAMPTZ NOT NULL,
    payload JSONB NOT NULL,
    PRIMARY KEY (request_id, requested_at)
) PARTITION BY RANGE (requested_at);

CREATE TABLE IF NOT EXISTS raw_response_default PARTITION OF raw_response DEFAULT;

CREATE TABLE IF NOT EXISTS price_snapshot (
    observed_date DATE NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    run_id BIGINT REFERENCES collection_run(run_id) ON DELETE SET NULL,
    route_id INT NOT NULL REFERENCES tracked_route(route_id) ON DELETE CASCADE,
    depart_date DATE NOT NULL,
    return_date DATE,
    stops SMALLINT NOT NULL DEFAULT 0 CHECK (stops >= 0),
    price NUMERIC(12, 2) NOT NULL CHECK (price > 0),
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    market CHAR(2) NOT NULL DEFAULT 'RU',
    airline VARCHAR(120) NOT NULL DEFAULT '',
    flight_number VARCHAR(32) NOT NULL DEFAULT '',
    departure_at TIMESTAMPTZ,
    duration_min INT CHECK (duration_min IS NULL OR duration_min > 0),
    found_at TIMESTAMPTZ,
    link TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT 'scraper',
    PRIMARY KEY (observed_date, route_id, depart_date, stops)
) PARTITION BY RANGE (observed_date);

CREATE TABLE IF NOT EXISTS price_snapshot_default PARTITION OF price_snapshot DEFAULT;

CREATE INDEX IF NOT EXISTS idx_price_snapshot_route_time
    ON price_snapshot (route_id, observed_date DESC, depart_date);

CREATE TABLE IF NOT EXISTS latest_price (
    route_id INT NOT NULL REFERENCES tracked_route(route_id) ON DELETE CASCADE,
    depart_date DATE NOT NULL,
    stops SMALLINT NOT NULL DEFAULT 0 CHECK (stops >= 0),
    price NUMERIC(12, 2) NOT NULL CHECK (price > 0),
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    airline VARCHAR(120) NOT NULL DEFAULT '',
    departure_at TIMESTAMPTZ,
    observed_date DATE NOT NULL,
    link TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (route_id, depart_date, stops)
);

-- ============================================================================
-- ML Model versions & Predictions log (from bd.png)
-- ============================================================================

CREATE TABLE IF NOT EXISTS model_version (
    model_id SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    horizon_days INT NOT NULL DEFAULT 60 CHECK (horizon_days > 0 AND horizon_days <= 365),
    drop_pct NUMERIC(5, 2) NOT NULL DEFAULT 10.00,
    trained_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    train_end_date DATE,
    metrics JSONB NOT NULL DEFAULT '{}'::jsonb,
    artifact_uri TEXT NOT NULL DEFAULT '',
    is_production BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE IF NOT EXISTS predictions_log (
    prediction_id BIGSERIAL,
    predicted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    model_id INT NOT NULL REFERENCES model_version(model_id) ON DELETE RESTRICT,
    observed_date DATE NOT NULL,
    route_id INT NOT NULL REFERENCES tracked_route(route_id) ON DELETE CASCADE,
    depart_date DATE NOT NULL,
    stops SMALLINT NOT NULL DEFAULT 0 CHECK (stops >= 0),
    price_now NUMERIC(12, 2) NOT NULL CHECK (price_now >= 0),
    horizon_days INT NOT NULL DEFAULT 60 CHECK (horizon_days > 0 AND horizon_days <= 365),
    p_drop REAL NOT NULL CHECK (p_drop >= 0.0 AND p_drop <= 1.0),
    PRIMARY KEY (prediction_id, predicted_at)
) PARTITION BY RANGE (predicted_at);

CREATE TABLE IF NOT EXISTS predictions_log_default PARTITION OF predictions_log DEFAULT;

CREATE INDEX IF NOT EXISTS idx_predictions_log_route_time
    ON predictions_log (route_id, predicted_at DESC);

-- ============================================================================
-- Auth, Accounts & User Watchlist Alerts (backend extensions)
-- ============================================================================

CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    full_name TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    user_agent TEXT NOT NULL DEFAULT '',
    ip_address TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user_id ON refresh_tokens(user_id);

CREATE TABLE IF NOT EXISTS watchlist_alerts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    route_id INT NOT NULL REFERENCES tracked_route(route_id) ON DELETE CASCADE,
    target_price NUMERIC(12, 2) CHECK (target_price IS NULL OR target_price > 0),
    min_probability REAL NOT NULL DEFAULT 0.7 CHECK (min_probability >= 0.0 AND min_probability <= 1.0),
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, route_id)
);

-- ============================================================================
-- Seed core airports & default production model row for immediate MVP start
-- ============================================================================

INSERT INTO airports (iata_code, name, city_code, country_code, time_zone, lat, lon) VALUES
    ('SVO', 'Sheremetyevo International Airport', 'MOW', 'RU', 'Europe/Moscow', 55.9726, 37.4146),
    ('DME', 'Domodedovo International Airport', 'MOW', 'RU', 'Europe/Moscow', 55.4088, 37.9063),
    ('VKO', 'Vnukovo International Airport', 'MOW', 'RU', 'Europe/Moscow', 55.5915, 37.2615),
    ('LED', 'Pulkovo Airport', 'LED', 'RU', 'Europe/Moscow', 59.8003, 30.2625),
    ('AER', 'Sochi International Airport', 'AER', 'RU', 'Europe/Moscow', 43.4499, 39.9566),
    ('KZN', 'Kazan International Airport', 'KZN', 'RU', 'Europe/Moscow', 55.6062, 49.2787),
    ('OVB', 'Tolmachevo Airport', 'OVB', 'RU', 'Asia/Novosibirsk', 55.0126, 82.6507),
    ('SVX', 'Koltsovo Airport', 'SVX', 'RU', 'Asia/Yekaterinburg', 56.7431, 60.8027),
    ('MRV', 'Mineralnye Vody Airport', 'MRV', 'RU', 'Europe/Moscow', 44.2251, 43.0819),
    ('VVO', 'Vladivostok International Airport', 'VVO', 'RU', 'Asia/Vladivostok', 43.3990, 132.1480),
    ('IST', 'Istanbul Airport', 'IST', 'TR', 'Europe/Istanbul', 41.2753, 28.7519),
    ('AYT', 'Antalya Airport', 'AYT', 'TR', 'Europe/Istanbul', 36.8987, 30.8005),
    ('DXB', 'Dubai International Airport', 'DXB', 'AE', 'Asia/Dubai', 25.2532, 55.3657),
    ('MOW', 'Moscow (all airports)', 'MOW', 'RU', 'Europe/Moscow', 55.7558, 37.6173),
    ('STW', 'Stavropol Shpakovskoye Airport', 'STW', 'RU', 'Europe/Moscow', 45.1092, 42.1128),
    ('ABA', 'Abakan Airport', 'ABA', 'RU', 'Asia/Krasnoyarsk', 53.7400, 91.3850),
    ('IJK', 'Izhevsk Airport', 'IJK', 'RU', 'Europe/Samara', 56.8281, 53.4575)

ON CONFLICT (iata_code) DO NOTHING;

INSERT INTO model_version (name, horizon_days, drop_pct, is_production)
VALUES ('baseline-v1', 60, 10.00, TRUE)
ON CONFLICT (name) DO NOTHING;
