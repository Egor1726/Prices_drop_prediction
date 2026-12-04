# Документация по сборке, настройке и запуску сервиса

Весь проект поднимается одной командой из корня (`cp .env.example .env && docker compose up --build -d`, сайт на `http://localhost:3000`). Ниже описан запуск по отдельности: Docker-модули `backend/`, `frontend/`, `scripts/`, `ml/` взаимодействуют по HTTP:

| Модуль | Контейнеры | Порт на хосте | Назначение |
|---|---|---|---|
| `backend/` | `pdp_postgres`, `pdp_backend` | `127.0.0.1:5432`, `:8080` | PostgreSQL 16 и REST API на Go + Gin |
| `frontend/` | `pdp_frontend` | `:3000` | React SPA + Nginx reverse proxy (`/api/` -> бэкенд) |
| `ml/` | `pdp_ml` | `127.0.0.1:8000` | Python ML-сервис прогноза (`POST /predict`) |
| `scripts/` | `pdp_collector` | — (том `collector_data:/data`) | Периодический опрос Aviasales API, push в бэкенд и экспорт CSV |

---

## 1. Подготовка и сборка контейнеров

Перед запуском убедитесь, что установлен **Docker** (с плагином `docker compose`) и запущен Docker Engine / Docker Desktop.

### Шаг 1. Подготовьте `.env` файлы

В каждом модуле скопируйте шаблон `.env.example` в `.env`:

```bash
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env
cp scripts/.env.example scripts/.env
```

> **Важно для связи `scripts` <-> `backend`:** значение `INTERNAL_API_KEY` в `backend/.env` и `scripts/.env` должно быть **одинаковым** и длиной не менее 24 символов.  
> Значение `JWT_SECRET` в `backend/.env` должно быть длиной **не менее 32 символов**.

### Шаг 2. Сборка и запуск

Запускайте модули по очереди из корня репозитория:

```bash
# 1. База данных PostgreSQL и Go-бэкенд
cd backend
docker compose up --build -d
# Дождитесь HTTP 200 от curl -f http://localhost:8080/readyz

# 2. Фронтенд (React + Nginx)
cd ../frontend
docker compose up --build -d

# 3. Сборщик цен Aviasales (нужен реальный AVIASALES_API_TOKEN в scripts/.env)
cd ../scripts
docker compose up --build -d
```

При старте `pdp_backend` автоматически:
1. Дожидается готовности `pdp_postgres` (healthcheck `pg_isready` + ретраи подключения).
2. Идемпотентно применяет встроенные миграции (`001_init.sql` — таблицы `airports`, `tracked_route`, `price_snapshot`, `latest_price`, `predictions_log`, `users`, `refresh_tokens`, `watchlist_alerts` и др.; `002_more_airports.sql`; `003_flight_level_predictions.sql`).

> **Обновление существующей БД и миграция `003`.** Прогнозы и алерты теперь относятся к конкретному рейсу (маршрут + дата вылета) и горизонту. Миграция добавляет `predictions_log.effective_horizon_days` (старые строки получают значение `horizon_days`) и индекс по рейсу, а в `watchlist_alerts` — `depart_date` и `horizon_days`. Прежние алерты были привязаны только к маршруту, без даты рейса, поэтому **миграция удаляет все существующие алерты** — пользователям нужно создать их заново, указав дату вылета и период. Если алерты нужно сохранить, сделайте выгрузку таблицы `watchlist_alerts` до обновления.

### Проверка работоспособности

```bash
# Liveness и Readiness бэкенда
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz

# Проверка проксирования через фронтенд
curl -f http://localhost:3000/healthz
curl -f http://localhost:3000/readyz
```

Откройте веб-интерфейс на `http://localhost:3000`. Для проверки сбора зарегистрируйтесь, добавьте маршрут из справочника (например, LED → SVO) и после следующего цикла посмотрите `docker compose logs --tail=100 collector` из `scripts/` и историю в карточке. Healthcheck сборщика проверяет наличие heartbeat с неотрицательным возрастом. Свежесть heartbeat и успешную доставку цен проверяйте по журналу и карточке. Первый цикл начинается сразу, затем пауза `POLL_INTERVAL` отсчитывается от завершения цикла. Если при старте активных маршрутов ещё нет, сборщик может опросить статический список. При нестандартном порте backend обновите `API_UPSTREAM` и `BACKEND_URL`, при нестандартном порте frontend проверьте `ALLOWED_ORIGINS`.

---

## 2. Настройка переменных окружения

### `backend/.env`

| Переменная | Обязательна | По умолчанию (в compose) | Описание |
|---|---|---|---|
| `APP_ENV` | Нет | `development` | Режим работы (`development` / `production`). В `production` включает Gin ReleaseMode и требует `INTERNAL_API_KEY` |
| `BACKEND_PORT` | Нет | `8080` | Порт бэкенда на хосте |
| `POSTGRES_DB` | Нет | `prices_drop` | Имя базы данных PostgreSQL |
| `POSTGRES_USER` | Нет | `pdp_user` | Пользователь PostgreSQL |
| `POSTGRES_PASSWORD` | Рекомендуется | `pdp_dev_password_change_me` | Пароль PostgreSQL |
| `JWT_SECRET` | **Да (>= 32 симв.)** | dev-заглушка в compose | Секрет подписи HS256 JWT access-токенов |
| `INTERNAL_API_KEY` | **Да в prod (>= 24 симв.)** | dev-заглушка в compose | Ключ доступа для `/api/v1/internal/*` (ML и сборщик) |
| `ALLOWED_ORIGINS` | Нет | `http://localhost:3000,http://localhost:5173` | Белый список CORS через запятую |
| `ML_SERVICE_URL` | Для Pull ML | `""` | URL Python ML-сервиса (доступный из контейнера) |
| `DEFAULT_HORIZON_DAYS` | Нет | `60` | Период прогноза по умолчанию в днях, если клиент не передал `horizon_days`. Должен входить в `ALLOWED_HORIZON_DAYS` |
| `ALLOWED_HORIZON_DAYS` | Нет | `7,14,30,60` | Допустимые периоды прогноза (дни, через запятую, каждый `1..365`). Должны совпадать с горизонтами обученных моделей в `ml/artifacts/registry.json` — для каждого горизонта своя модель. Любой другой `horizon_days` → `400` |
| `MAX_ANALYZED_FLIGHTS` | Нет | `5` | Лимит активных маршрутов в MVP (допустимо `1..5`) |
| `SERVER_ADDR` | Задаёт Compose | `:8080` | Внутренний адрес HTTP-сервера |
| `DATABASE_URL` | Задаёт Compose | Формируется из `POSTGRES_*` | Строка подключения к `postgres:5432` в сети модуля |

`ML_REQUEST_TIMEOUT` (5 с), `ACCESS_TOKEN_TTL` (15 мин), `REFRESH_TOKEN_TTL` (7 суток), `AUTH_RATE_LIMIT_RPS` / `AUTH_RATE_LIMIT_BURST` (1 / 10) и `API_RATE_LIMIT_RPS` / `API_RATE_LIMIT_BURST` (10 / 30) читаются Go-процессом. Штатный Compose их не передаёт, поэтому запись в `.env` сама по себе не переопределяет значения. Ограничения действуют по IP. Для прямого запуска Go доступны также настройки таймаутов HTTP, доверенных прокси, пула PostgreSQL, максимального тела и параметров JWT из [config.go](../backend/internal/config/config.go).

ML-сервис находится в [ml/](../ml/README.md) и входит в корневой `docker-compose.yml` под именем `ml-service` (там `ML_SERVICE_URL=http://ml-service:8000` задаётся автоматически). При запуске модулей по отдельности поднимите `ml/docker-compose.yml` после backend: он подключается к сети `backend_default`, и значение `http://ml-service:8000` из шаблона backend работает как есть. Без ML оставьте `ML_SERVICE_URL` пустым: остальные операции работают, а запрос обновления прогноза вернёт 502.

### `frontend/.env`

| Переменная | Обязательна | По умолчанию | Описание |
|---|---|---|---|
| `FRONTEND_PORT` | Нет | `3000` | Порт Nginx на хосте |
| `API_UPSTREAM` | Нет | `host.docker.internal:8080` | Адрес бэкенда, куда Nginx проксирует `/api/`, `/healthz`, `/readyz` |

### `scripts/.env`

| Переменная | Обязательна | По умолчанию | Описание |
|---|---|---|---|
| `AVIASALES_API_TOKEN` | **Да** | — | Токен Travelpayouts / Aviasales Data API (передаётся в `X-Access-Token`) |
| `AVIASALES_BASE_URL` | Нет | `https://api.travelpayouts.com` | Базовый URL API Aviasales |
| `POLL_INTERVAL` | Нет | `3h` | Период опроса API (`30m`, `3h`, `6h`, `1d` или число секунд) |
| `AVIASALES_ROUTES` | Если `AUTO_DISCOVER_ROUTES=false` | `LED:MOW,SVO:AER` | Маршруты через запятую (используются напрямую или как fallback) |
| `AUTO_DISCOVER_ROUTES` | Нет | `true` | Запрашивать активные маршруты из бэкенда (`GET /api/v1/internal/routes`) |
| `BACKEND_URL` | Для sync с БД | `http://host.docker.internal:8080` | URL Go-бэкенда для автообнаружения маршрутов и загрузки снимков |
| `INTERNAL_API_KEY` | Для sync с БД | `""` | Должен совпадать с `INTERNAL_API_KEY` в `backend/.env` |
| `ROUTE_MAP` | Нет | `""` | Явное соответствие `ORIGIN-DEST=ROUTE_ID` (если выключен `AUTO_DISCOVER_ROUTES`) |
| `AVIASALES_MONTHS` | Нет | `3` | На сколько ближайших месяцев вперёд запрашивать цены |
| `AVIASALES_CURRENCY` | Нет | `rub` | Код валюты (3 буквы) |
| `AVIASALES_ONE_WAY` | Нет | `true` | `true` — в одну сторону, `false` — туда-обратно |
| `AVIASALES_LIMIT` | Нет | `1000` | Лимит строк в одном ответе API (`1..1000`) |
| `AVIASALES_MAX_ROUTES` | Нет | `5` | Ограничение числа маршрутов за цикл (MVP = 5; `0` отключает) |
| `REQUEST_PAUSE_SECONDS` | Нет | `0.25` | Пауза между HTTP-запросами к Aviasales внутри цикла |
| `OUTPUT_JSONL_PATH` | Нет | `/data/price_observations.jsonl` | Файл накопления сырых наблюдений |
| `OUTPUT_CSV_PATH` | Нет | `/data/observations.csv` | Путь для авто-экспорта CSV для ML (при прямом запуске пустая строка отключает, в Compose пустое значение подставляет путь по умолчанию) |
| `CSV_DEDUPE_MODE` | Нет | `min_price` | `none` (все строки) или `min_price` (минимум цены на дату/маршрут/пересадки) |
| `CSV_ONLY_ACTUAL` | Нет | `true` | Оставлять в CSV только актуальные предложения (`raw.actual == true`) |
| `CSV_MIN_DAYS_TO_DEPARTURE` | Нет | `0` | Нижняя граница дней до вылета |
| `CSV_MAX_DAYS_TO_DEPARTURE` | Нет | `60` | Верхняя граница дней до вылета (фильтр дат вылета для экспорта) |
| `RUN_ONCE` | Нет | `false` | `true` — выполнить один цикл сбора и завершиться |

---

## 3. Частые команды управления Docker

Для остановки всего стенда из корня выполните по порядку:

```bash
(cd scripts && docker compose down)
(cd frontend && docker compose down)
(cd backend && docker compose down)
```


```bash
# Статус и логи конкретного модуля (выполнять из backend/, frontend/ или scripts/)
docker compose ps
docker compose logs -f --tail=100

# Пересобрать и перезапустить после изменения кода или .env
docker compose up --build -d

# Остановить контейнеры с сохранением данных БД и тома /data
docker compose down

# Полная очистка вместе с данными PostgreSQL (ОСТОРОЖНО: удалит таблицы и пользователей)
docker compose down -v
```

### Копирование собранного CSV из тома сборщика на хост

```bash
docker cp pdp_collector:/data/observations.csv ./observations.csv
docker cp pdp_collector:/data/price_observations.jsonl ./price_observations.jsonl
```

### Одноразовый тестовый прогон сборщика в Docker

```bash
cd scripts
RUN_ONCE=true docker compose up --build --abort-on-container-exit collector
```

---

## 4. Примеры проверки API через `curl`

```bash
# 1. Регистрация пользователя
curl -s -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"email":"user@example.com","password":"StrongPass1","full_name":"Ivan"}'

# 2. Вход (сохраните access_token из ответа)
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"user@example.com","password":"StrongPass1"}'

# 3. Добавление маршрута в анализ (максимум 5 активных; 6-й вернёт 409 Conflict)
curl -s -X POST http://localhost:8080/api/v1/tickets \
  -H "Authorization: Bearer <ACCESS_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"origin":"LED","destination":"SVO"}'

# 4. Получение списка маршрутов и последних прогнозов
curl -s http://localhost:8080/api/v1/tickets \
  -H "Authorization: Bearer <ACCESS_TOKEN>"

# 5. Даты вылета с ценами (для календаря) и прогноз для выбранного рейса.
#    horizon_days — только 7, 14, 30 или 60; depart_date — дата из списка выше.
curl -s http://localhost:8080/api/v1/tickets/1/available-dates \
  -H "Authorization: Bearer <ACCESS_TOKEN>"
curl -s -X POST http://localhost:8080/api/v1/tickets/1/prediction/refresh \
  -H "Authorization: Bearer <ACCESS_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"depart_date":"2027-01-15","horizon_days":30}'

# 6. Настройка алерта на рейс. Подставьте route_id из ответа создания вместо 1
curl -s -X PUT http://localhost:8080/api/v1/alerts/1 \
  -H "Authorization: Bearer <ACCESS_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"depart_date":"2027-01-15","horizon_days":30,"target_price":2500,"min_probability":0.7,"is_enabled":true}'
```

---

## 5. Локальный запуск автотестов

Команды и требования к локальным зависимостям собраны в разделе [Unit-тестирование](development.md#unit-тестирование).

## 6. Безопасность контейнеров

- Все прикладные контейнеры (`pdp_backend`, `pdp_frontend`, `pdp_collector`) запускаются от **непривилегированного пользователя** (`10001:10001` или `nginx` `101`).
- Для `pdp_backend` и `pdp_collector` включены `read_only: true`, `cap_drop: [ALL]` и `no-new-privileges:true`.
- PostgreSQL проброшен только на `127.0.0.1:5432` и не торчит во внешнюю сеть.
- Внутренние маршруты `/api/v1/internal/*` доступны только при передаче валидного `X-Internal-API-Key` (проверка в постоянном времени).
