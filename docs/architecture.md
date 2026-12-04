# Архитектура SkyDrop MVP

## C1. Контекст системы

```mermaid
C4Context
    title C1 — Контекст SkyDrop MVP
    Person(passenger, "Пассажир", "Смотрит историю цен и настраивает алерты")
    System(sky, "SkyDrop MVP", "Отслеживает цены и показывает полученные прогнозы")
    System_Ext(av, "Aviasales / Travelpayouts Data API", "Источник ценовых наблюдений")
    System_Ext(ml, "Внешний ML-сервис", "Опциональная интеграция, реализация вне репозитория")
    Rel(passenger, sky, "Управляет маршрутами и алертами", "Веб")
    Rel(sky, av, "Запрашивает предложения", "HTTPS / JSON")
    Rel(sky, ml, "Запрашивает прогноз", "HTTP / JSON")
    Rel(ml, sky, "Передаёт рассчитанный прогноз", "HTTP / JSON")
```

## C2. Контейнеры

```mermaid
C4Container
    title C2 — Контейнеры SkyDrop MVP
    Person(passenger, "Пассажир", "Пользуется веб-интерфейсом")
    System_Ext(av, "Aviasales / Travelpayouts Data API", "Отдаёт цены")
    System_Ext(ml, "Внешний ML-сервис", "Опциональный, не поставляется с Compose")
    Container_Boundary(sky, "SkyDrop MVP") {
        Container(ui, "Веб-приложение", "React / TypeScript", "Работает в браузере")
        Container(proxy, "Веб-сервер", "Nginx", "Раздаёт SPA и проксирует API")
        Container(api, "Backend", "Go / Gin", "Авторизация, маршруты, история, прогнозы и алерты")
        ContainerDb(db, "Хранилище приложения", "PostgreSQL 16", "Цены, прогнозы и данные пользователей")
        Container(collector, "Сборщик", "Python 3.12", "Опрос источника, JSONL, экспорт CSV и загрузка снимков")
        ContainerDb(data, "Данные сборщика", "Том Docker /data", "JSONL и CSV")
    }
    Rel(passenger, proxy, "Открывает сайт", "HTTP")
    Rel(passenger, ui, "Пользуется интерфейсом", "Браузер")
    Rel(proxy, ui, "Раздаёт файлы приложения", "HTTP")
    Rel(ui, proxy, "Вызывает API того же origin", "HTTP / JSON")
    Rel(proxy, api, "Проксирует", "HTTP")
    Rel(api, db, "Читает и записывает", "SQL / pgx")
    Rel(collector, av, "Опрос по направлениям и месяцам", "HTTPS / JSON")
    Rel(collector, api, "Читает маршруты и загружает снимки", "HTTP / внутренний ключ")
    Rel(collector, data, "Дописывает JSONL и обновляет CSV", "Файловый ввод-вывод")
    Rel(api, ml, "Запрашивает прогноз при настроенном URL", "HTTP POST /predict")
    Rel(ml, api, "Может загрузить готовый прогноз", "HTTP / внутренний ключ")
```

Диаграмма показывает локальное развёртывание через Compose. SPA получает снимки и прогнозы через API. При отсутствии ML URL обновление прогноза возвращает 502. Запись `baseline-v1` в справочнике моделей представляет метаданные, а CSV содержит признаки для последующей работы с моделью. Статус алерта вычисляется при GET, фоновой отправки уведомлений нет.

## Схема базы данных

Источник схемы — [001_init.sql](../backend/internal/repository/postgres/migrations/001_init.sql). Диаграмма показывает логические таблицы и основные поля. Физические DEFAULT-партиции перечислены ниже.

```mermaid
erDiagram
    airports ||..o{ tracked_route : origin
    airports ||..o{ tracked_route : destination
    tracked_route ||..o{ collection_request : route
    collection_run ||..o{ collection_request : run
    collection_request ||--o{ raw_response : payload
    collection_run |o..o{ price_snapshot : run
    tracked_route ||--o{ price_snapshot : history
    tracked_route ||--o{ latest_price : current_prices
    tracked_route ||..o{ predictions_log : forecasts
    model_version ||..o{ predictions_log : model
    users ||..o{ refresh_tokens : tokens
    users ||..o{ watchlist_alerts : configures
    tracked_route ||..o{ watchlist_alerts : monitored
    airports {
        char iata_code PK
        text name
        char city_code
        char country_code
        text time_zone
    }
    calendar {
        date day PK
        char country_code PK
        boolean is_holiday
        text holiday_name
        boolean is_school_break
    }
    tracked_route {
        int route_id PK
        char origin FK
        char destination FK
        boolean is_active
        timestamptz added_at
    }
    collection_run {
        bigint run_id PK
        timestamptz started_at
        timestamptz finished_at
        text status
    }
    collection_request {
        bigint request_id PK
        bigint run_id FK
        int route_id FK
        date depart_month
        int http_status
        int n_results
    }
    raw_response {
        bigint request_id PK, FK
        timestamptz requested_at PK
        jsonb payload
    }
    price_snapshot {
        date observed_date PK
        int route_id PK, FK
        date depart_date PK
        smallint stops PK
        bigint run_id FK
        timestamptz observed_at
        date return_date
        numeric price
        char currency
    }
    latest_price {
        int route_id PK, FK
        date depart_date PK
        smallint stops PK
        numeric price
        char currency
        date observed_date
    }
    model_version {
        int model_id PK
        text name UK
        int horizon_days
        numeric drop_pct
        jsonb metrics
        boolean is_production
    }
    predictions_log {
        bigint prediction_id PK
        timestamptz predicted_at PK
        int model_id FK
        int route_id FK
        date observed_date
        date depart_date
        smallint stops
        numeric price_now
        int horizon_days
        int effective_horizon_days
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
        date depart_date
        int horizon_days
        numeric target_price
        real min_probability
        boolean is_enabled
    }
    schema_migrations {
        text version PK
        timestamptz applied_at
    }
```

| Таблицы | Назначение и ограничения |
|---|---|
| `airports`, `calendar` | Справочники аэропортов и календарных признаков. Коды состоят из заглавных букв. Календарь предусмотрен схемой, текущий поток его не заполняет. |
| `tracked_route` | Общий список пар разных аэропортов. Создание сериализовано транзакционной advisory-блокировкой для проверки лимита. Деактивация сохраняет историю. |
| `collection_run`, `collection_request`, `raw_response` | Таблицы учёта циклов, запросов и сырых ответов предусмотрены миграцией. Текущий Python-процесс хранит наблюдения в JSONL и не заполняет эти таблицы. |
| `price_snapshot`, `latest_price` | Дневная история и витрина по комбинации направления, даты и пересадок. Цена положительна, число пересадок неотрицательно, код валюты состоит из трёх заглавных букв. Оба UPSERT выполняются атомарно. Повторный снимок за тот же UTC-день обновляет запись. |
| `model_version`, `predictions_log` | Метаданные модели и журнал прогнозов. Прогноз относится к одному рейсу (`route_id` + `depart_date`). `horizon_days` — запрошенный горизонт (по нему прогноз ищется), `effective_horizon_days` — фактическое окно `min(horizon_days, дней до вылета)`, оба 1–365 (допустимые значения горизонта ограничивает настройка `ALLOWED_HORIZON_DAYS`, по умолчанию 7/14/30/60). Вероятность 0–1, цена прогноза неотрицательна. |
| `users`, `refresh_tokens`, `watchlist_alerts` | Профиль и хеш пароля, хеши refresh-токенов и алерты. Роль ограничена `user/admin`, алерт привязан к рейсу и периоду: уникально сочетание пользователя, маршрута, `depart_date` и `horizon_days`, цена алерта положительна или отсутствует, порог вероятности 0–1. |
| `schema_migrations` | Журнал применения версий SQL. |

FK на маршрут в запросах, снимках, витрине, прогнозах и алертах использует CASCADE при физическом удалении. Удаление цикла каскадно удаляет его запросы и устанавливает `price_snapshot.run_id` в NULL. Удаление запроса каскадно удаляет сырой ответ. Удаление пользователя каскадно удаляет токены и алерты. Модель с прогнозами защищена RESTRICT. У таблиц `raw_response`, `price_snapshot` и `predictions_log` есть RANGE-разбиение по `requested_at`, `observed_date` и `predicted_at` соответственно. Миграция создаёт для каждой только DEFAULT-партицию.

Кроме индексов PK и UNIQUE существуют:

| Индекс | Колонки и назначение |
|---|---|
| `idx_tracked_route_active_unique` | Уникальность пары `(origin, destination)` среди активных маршрутов |
| `idx_tracked_route_is_active` | `(is_active, added_at DESC)`, выбор активных маршрутов |
| `idx_price_snapshot_route_time` | `(route_id, observed_date DESC, depart_date)`, чтение истории по маршруту |
| `idx_predictions_log_route_time` | `(route_id, predicted_at DESC)`, поиск последнего прогноза |
| `idx_predictions_log_flight_horizon` | `(route_id, depart_date, horizon_days, predicted_at DESC)`, последний прогноз рейса и горизонта (карточка, алерты) |
| `idx_refresh_tokens_user_id` | `(user_id)`, отзыв токенов пользователя |

### Пригодность схемы для расчётной нагрузки

В базовой [модели нагрузки](load.md) PostgreSQL хранит около 5 ГБ полезных данных с индексами, а backend принимает около 22 запросов/с на пике. Витрина отделяет чтение текущих предложений от многолетней истории. Индексы по маршруту и времени ограничивают область поиска, а API ограничивает длину истории. Пара UPSERT обеспечивает согласованность. Это обоснование выбора схемы. Для подтверждения p95 нужны профили запросов, проверка диска и замеры при одновременных чтениях и записи. Для обзора маршрутов с сортировкой цены и поиском прогноза по горизонту следует проверить `EXPLAIN (ANALYZE, BUFFERS)` и по результатам оценить дополнительные индексы.

## Поток аутентификации и получения прогноза по маршруту

```mermaid
sequenceDiagram
    autonumber
    actor User as UI (React)
    participant API as Go Gin Backend
    participant DB as PostgreSQL
    participant ML as Внешний ML-сервис (при подключении)

    User->>API: POST /api/v1/auth/login (email, password)
    API->>DB: SELECT user by normalized email
    API->>API: Argon2id verify + issue JWT (15m по умолчанию) и Refresh (7d по умолчанию)
    API->>DB: INSERT hashed refresh_token
    API-->>User: 200 OK {access_token, refresh_token}

    User->>API: GET /api/v1/tickets (Bearer JWT)
    API->>API: Validate JWT + RateLimit
    API->>DB: SELECT tracked_route (is_active=true, <=5) + latest_price + predictions_log
    API-->>User: 200 OK (маршруты, текущие цены и p_drop)

    User->>API: GET /api/v1/tickets/:id/available-dates
    API->>DB: SELECT latest_price (по одной самой дешёвой записи на будущую дату)
    API-->>User: 200 OK (даты для календаря)

    User->>API: POST /api/v1/tickets/:id/prediction/refresh {depart_date, horizon_days}
    API->>API: horizon in 7/14/30/60, depart_date >= завтра, effective = min(horizon, дней до вылета)
    API->>DB: SELECT latest_price (самое дешёвое предложение даты) + price_snapshot (история рейса и срез маршрута)
    API->>ML: POST /predict (рейс + horizon_days + effective_horizon_days + price_history)
    ML->>ML: выбрать модель ближайшего к effective горизонта
    ML-->>API: {p_drop, effective_horizon_days, model_name}
    API->>DB: INSERT predictions_log (horizon_days запрошенный, effective_horizon_days фактический)
    API-->>User: 200 OK (свежий прогноз рейса)

    User->>API: GET /api/v1/alerts
    API->>DB: SELECT watchlist_alerts + цена и прогноз именно этого рейса и горизонта
    API->>API: effective = min(horizon, дней до вылета); устаревший прогноз пересчитать (<=3 за запрос)
    API-->>User: 200 OK (алерты, effective_horizon_days, expired)
```


## Масштабирование при росте в 10 раз

Перспективная архитектура рассчитана на 100 000 DAU, 2 млн пользовательских запросов в сутки и около 216 RPS backend на совмещённом пике. Потребуется обработать 24 000 запросов к Aviasales и 480 000 наблюдений в сутки, хранить около 131 млн ценовых снимков и выделить ориентировочно 100 ГБ под PostgreSQL с рабочим запасом. Подробный пересчёт приведён в [модели нагрузки](load.md).

```mermaid
flowchart LR
    Web["Веб-клиент"] --> Edge["HTTP-балансировщик и раздача SPA"]
    Edge --> API["Реплики Go API"]
    API -->|Запись и чтение после записи| PG[("PostgreSQL primary")]
    PG -->|Репликация при необходимости| Read[("Реплика чтения")]
    API -->|Исторические чтения при допустимом отставании| Read
    Schedule["Планировщик с лимитом вызовов"] --> Workers["Сборщики с разделением направлений"]
    Workers -->|Получают список и отправляют снимки| API
    Workers -->|Запрашивают предложения| Av["Aviasales API"]
    Workers -->|Пишут порциями| Archive[("Архив наблюдений")]
    API -->|Прогноз при подключении| ML["Внешний ML-сервис"]
```

1. **API.** Распределять запросы между репликами с общим PostgreSQL и единым ключом JWT. Пересмотреть общий лимит в пять маршрутов, размер справочника и выдачу списка. Ограничения на уровне IP пересмотреть для пользователей за NAT и пакетного импорта. Локальные лимитеры на репликах не образуют общий лимит, поэтому при необходимости применять его на входе. Учитывать стоимость Argon2id и ожидание ML при оценке числа реплик.
2. **База.** Начать с измерения планов SQL, размера пулов и задержки записи. Для истории и прогнозов создавать календарные партиции заранее, архивировать и удалять истёкшие интервалы. Проверить индексы для выборки по горизонту и срокам очистки витрины. Реплику чтения добавлять при подтверждённой нагрузке. Чтение после записи оставлять на основном узле, если отставание реплики нарушает сценарий.
3. **Сбор.** Разделить список направлений между воркерами без дублирования с единым лимитом на источник. В модели 3000 вызовов на цикл, то есть около 5 вызовов/с при окне 10 минут. Один последовательный сборщик с паузой 0,25 с только на паузах потратит 750 с. Объединять снимки в ограниченные пакеты, сохранять идемпотентность и обновлять CSV порциями, чтобы исключить полный перечитывание истории каждый цикл.
4. **Зависимости.** Сверить допустимые квоты и частоту с условиями аккаунта Travelpayouts. При недостаточной квоте удлинить окно сбора или уменьшить частоту опроса малоактивных направлений. Учитывать повторные вызовы и ограничивать их при сбоях. Для ML измерить время вычисления и нагрузку по направлениям и горизонтам. При необходимости объединять одинаковые запросы и использовать сохранённые результаты с контролем свежести.
