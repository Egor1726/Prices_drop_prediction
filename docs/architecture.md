# Архитектура MVP сервиса предсказания падения цен на авиабилеты

В этом документе зафиксирована актуализированная архитектура бэкенда (на базе `диаграмма.png` и схемы БД из `bd.png`), адаптированная под безопасный и надёжный MVP с ограничением **до 5 одновременно анализируемых направлений/рейсов**.

## Что уточнено и совмещено относительно исходных диаграмм

1. **Схема БД из `bd.png` взята за основу**:
   - Справочники: `airports`, `calendar`.
   - Маршруты в анализе: `tracked_route` (ровно на ней на уровне транзакции с `pg_advisory_xact_lock` удерживается MVP-лимит **<= 5 активных записей**).
   - Пайплайн скрапера: `collection_run`, `collection_request`, партиционированная `raw_response`, партиционированная `price_snapshot` и витрина `latest_price`.
   - ML-слой: `model_version` и партиционированная `predictions_log` (`p_drop`, `horizon_days = 60`).
   - Для всех партиционированных таблиц (`raw_response`, `price_snapshot`, `predictions_log`) созданы `DEFAULT`-партиции, чтобы вставки из скрапера и бэкенда работали надёжно сразу после старта.
2. **Расширения БД для бэкенда (`users`, `refresh_tokens`, `watchlist_alerts`)**: добавлены для реализации `login`, `register`, `account` и блока **`??` -> `alerts`** (подписки пользователей на падение цены или достижение `min_probability` по `tracked_route.route_id`).
3. **Двухканальная интеграция с `1. ML модель (python)`**:
   - **Pull**: `POST /api/v1/tickets/:id/prediction/refresh` запрашивает прогноз у Python ML-сервиса с таймаутом и ретраями и пишет результат в `predictions_log`.
   - **Push**: `POST /api/v1/internal/predictions` принимает прогноз (`p_drop`, `price_now`, `horizon_days`, `model_name`) от Python-сервиса по `X-Internal-API-Key`.

---

## 1. Общая схема взаимодействия компонентов

```mermaid
flowchart LR
    UI["UI (React)"]
    ML["1. ML модель (Python)"]
    Scraper["scripts (API / Scraper)"]
    PG[("3. PostgreSQL\n(схема bd.png + users/alerts)")]

    subgraph Backend["2. Backend (Go - Gin)"]
        MW["Security Middleware\n(RateLimit, CORS, Headers, JWT, BodyLimit)"]
        AuthAPI["API: /auth/*\n(login, register, refresh, logout)"]
        AccountAPI["API: /account/*\n(profile, password)"]
        TicketsAPI["API: /tickets/* и /airports\n(max 5 tracked_route, history, prediction)"]
        AlertsAPI["API: /alerts/*\n(price drop watchlist - бывш. ??)"]
        InternalAPI["Internal API: /internal/*\n(predictions, snapshots + X-Internal-API-Key)"]
        HealthAPI["Health: /healthz, /readyz"]
    end

    UI <-->|"HTTPS / JSON + Bearer JWT"| MW
    MW --> AuthAPI
    MW --> AccountAPI
    MW --> TicketsAPI
    MW --> AlertsAPI
    MW --> HealthAPI

    ML -->|"Push: predictions_log\n(X-Internal-API-Key)"| InternalAPI
    TicketsAPI -->|"Pull: запрос прогноза (timeout + retry)"| ML

    Scraper -->|"collection_run / price_snapshot / latest_price"| PG
    AuthAPI <--> PG
    AccountAPI <--> PG
    TicketsAPI <--> PG
    AlertsAPI <--> PG
    InternalAPI --> PG
```

---

## 2. Схема базы данных PostgreSQL (ER-диаграмма на базе `bd.png` + Auth/Alerts)

```mermaid
erDiagram
    airports ||--o{ tracked_route : "origin / destination"
    tracked_route ||--o{ collection_request : "requests for route"
    collection_run ||--o{ collection_request : "contains"
    collection_request ||--o{ raw_response : "saves payload in"
    collection_run ||--o{ price_snapshot : "generates"
    tracked_route ||--o{ price_snapshot : "snapshots of route"
    tracked_route ||--o{ latest_price : "current price for route"
    tracked_route ||--o{ predictions_log : "predictions for route"
    model_version ||--o{ predictions_log : "produces"
    users ||--o{ refresh_tokens : "has"
    users ||--o{ watchlist_alerts : "configures"
    tracked_route ||--o{ watchlist_alerts : "monitored by"

    airports {
        char3 iata_code PK
        text name
        char3 city_code
        char2 country_code
        text time_zone
        float lat
        float lon
    }

    calendar {
        date day PK
        char2 country_code PK
        boolean is_holiday
        text holiday_name
        boolean is_school_break
    }

    tracked_route {
        int route_id PK
        char3 origin FK
        char3 destination FK
        boolean is_active
        timestamptz added_at
    }

    latest_price {
        int route_id PK,FK
        date depart_date PK
        smallint stops PK
        numeric price
        char3 currency
        varchar airline
        timestamptz departure_at
        date observed_date
        text link
    }

    price_snapshot {
        date observed_date PK
        int route_id PK,FK
        date depart_date PK
        smallint stops PK
        numeric price
        char3 currency
        varchar airline
        varchar flight_number
        text source
    }

    model_version {
        int model_id PK
        text name UK
        int horizon_days
        numeric drop_pct
        boolean is_production
    }

    predictions_log {
        bigint prediction_id PK
        timestamptz predicted_at PK
        int model_id FK
        date observed_date
        int route_id FK
        date depart_date
        smallint stops
        numeric price_now
        int horizon_days
        real p_drop
    }

    users {
        uuid id PK
        text email UK
        text password_hash
        text full_name
        text role
        boolean is_active
    }

    refresh_tokens {
        uuid id PK
        uuid user_id FK
        text token_hash UK
        timestamptz expires_at
        timestamptz revoked_at
    }

    watchlist_alerts {
        uuid id PK
        uuid user_id FK
        int route_id FK
        numeric target_price
        real min_probability
        boolean is_enabled
    }
```

---

## 3. Поток аутентификации и получения прогноза по маршруту

```mermaid
sequenceDiagram
    autonumber
    actor User as UI (React)
    participant API as Go Gin Backend
    participant DB as PostgreSQL
    participant ML as Python ML Service

    User->>API: POST /api/v1/auth/login (email, password)
    API->>DB: SELECT user by normalized email
    API->>API: Argon2id verify + issue JWT (15m) & Refresh (7d)
    API->>DB: INSERT hashed refresh_token
    API-->>User: 200 OK {access_token, refresh_token}

    User->>API: GET /api/v1/tickets (Bearer JWT)
    API->>API: Validate JWT + RateLimit
    API->>DB: SELECT tracked_route (is_active=true, <=5) + latest_price + predictions_log
    API-->>User: 200 OK (маршруты, текущие цены и p_drop)

    User->>API: POST /api/v1/tickets/:id/prediction/refresh {horizon_days}
    API->>DB: SELECT tracked_route + latest_price + price_snapshot
    API->>ML: POST /predict (route + horizon_days + price_history)
    ML-->>API: {p_drop, horizon_days, model_name}
    API->>DB: INSERT predictions_log
    API-->>User: 200 OK (свежий прогноз на заданный период)
```
