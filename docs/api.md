# API Контракт Backend (Go - Gin)

Базовый префикс: `/api/v1`  
Аутентификация: `Authorization: Bearer <access_token>` (кроме `/auth/*`, `/healthz`, `/readyz` и `/internal/*`).  
Ограничение MVP: максимум **5 активных маршрутов/рейсов** в `tracked_route` (`MAX_ANALYZED_FLIGHTS=5`).

## Health
- `GET /healthz` — проверка живости процесса (`200 OK`).
- `GET /readyz` — проверка подключения к PostgreSQL (`200 OK` / `503 Service Unavailable`).

## Auth (`/api/v1/auth`)
- `POST /api/v1/auth/register` — регистрация `{email, password, full_name}` (пароль >= 8 символов, минимум 1 буква и 1 цифра). Возвращает `access_token`, `refresh_token`, `user`.
- `POST /api/v1/auth/login` — вход `{email, password}`.
- `POST /api/v1/auth/refresh` — обновление токенов `{refresh_token}` с ротацией токена и защитой от повторного использования.
- `POST /api/v1/auth/logout` — отзыв refresh-токена `{refresh_token}`.

## Account (`/api/v1/account`)
- `GET /api/v1/account` — профиль текущего пользователя.
- `PATCH /api/v1/account` — обновление `{full_name}`.
- `POST /api/v1/account/password` — смена пароля `{current_password, new_password}` (отзывает активные refresh-токены).

## Airports & Tickets / Routes (`/api/v1/airports`, `/api/v1/tickets`)
- `GET /api/v1/airports` — список поддерживаемых аэропортов из таблицы `airports`.
- `GET /api/v1/tickets` — список активных маршрутов в анализе (<= 5) с `latest_price` и последним прогнозом из `predictions_log`.
- `POST /api/v1/tickets` — добавить маршрут в анализ `{origin, destination}` (3-буквенные коды IATA из `airports`). При достижении лимита 5 активных маршрутов возвращает `409 Conflict`.
- `GET /api/v1/tickets/:id?depart_date=YYYY-MM-DD&stops=0&horizon_days=7&history_limit=60` — карточка маршрута (`route_id` — целое число), массив `latest_prices`, последний прогноз `latest_prediction` (опционально с фильтром по `horizon_days` в пределах `1..365`) и история `price_history` из `price_snapshot`.
- `DELETE /api/v1/tickets/:id` — деактивировать маршрут (`is_active = false`, освобождает слот из 5).
- `POST /api/v1/tickets/:id/prediction/refresh` — запросить свежий прогноз у Python ML-сервиса и записать в `predictions_log`. Можно передать `{"horizon_days": 7}` (или `?horizon_days=7`, допустимо `1..365`; по умолчанию `DEFAULT_HORIZON_DAYS=60`).

## Alerts / Watchlist (`/api/v1/alerts` — уточнение блока `??`)
- `GET /api/v1/alerts` — список подписок пользователя с флагом `triggered` и `trigger_reason` (`target_price_reached` или `predicted_drop_probability_met`).
- `PUT /api/v1/alerts/:route_id` — создать/обновить алерт `{target_price?, min_probability?, is_enabled?}`.
- `DELETE /api/v1/alerts/:route_id` — удалить подписку.

## Internal ML / Scraper (`/api/v1/internal`, заголовок `X-Internal-API-Key`)
- `GET /api/v1/internal/routes` — список активных маршрутов (`tracked_route`, <= 5) для автообнаружения сборщиком цен.
- `POST /api/v1/internal/predictions` — загрузка прогноза от Python ML-модели `{route_id, depart_date, stops, price_now, horizon_days?, p_drop, model_name?}` в `predictions_log`.
- `POST /api/v1/internal/snapshots` — загрузка снимка цены от скрапера `{route_id, depart_date, return_date?, stops, price, currency, market?, airline?, flight_number?, departure_at?, duration_min?, link?, source?}`.
