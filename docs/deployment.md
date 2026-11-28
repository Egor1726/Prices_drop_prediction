# Документация по сборке, настройке и запуску сервиса

Сервис состоит из трёх независимых Docker-модулей (`backend/`, `frontend/`, `scripts/`), взаимодействующих по HTTP:

| Модуль | Контейнеры | Порт на хосте | Назначение |
|---|---|---|---|
| `backend/` | `pdp_postgres`, `pdp_backend` | `127.0.0.1:5432`, `:8080` | PostgreSQL 16 и REST API на Go + Gin |
| `frontend/` | `pdp_frontend` | `:3000` | React SPA + Nginx reverse proxy (`/api/` -> бэкенд) |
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

Запускайте модули по очереди из корня репозитория (или в отдельных терминалах):

```bash
# 1. База данных PostgreSQL и Go-бэкенд
cd backend
docker compose up --build -d

# 2. Фронтенд (React + Nginx)
cd ../frontend
docker compose up --build -d

# 3. Сборщик цен Aviasales (нужен реальный AVIASALES_API_TOKEN в scripts/.env)
cd ../scripts
docker compose up --build -d
```

При старте `pdp_backend` автоматически:
1. Дожидается готовности `pdp_postgres` (healthcheck `pg_isready` + ретраи подключения).
2. Идемпотентно применяет встроенную миграцию `001_init.sql` (таблицы `airports`, `tracked_route`, `price_snapshot`, `latest_price`, `predictions_log`, `users`, `refresh_tokens`, `watchlist_alerts` и др.).

### Проверка работоспособности

```bash
# Liveness и Readiness бэкенда
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz

# Проверка проксирования через фронтенд
curl http://localhost:3000/healthz
```

Открыть веб-интерфейс: `http://localhost:3000`.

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
| `ML_SERVICE_URL` | Для Pull ML | `""` | URL Python ML-сервиса (например, `http://host.docker.internal:8000`) |
| `ML_REQUEST_TIMEOUT` | Нет | `5s` | Таймаут HTTP-запроса к ML-сервису |
| `DEFAULT_HORIZON_DAYS` | Нет | `60` | Период прогноза по умолчанию в днях (`1..365`), если клиент не передал `horizon_days` |
| `MAX_ANALYZED_FLIGHTS` | Нет | `5` | Лимит активных маршрутов в MVP (допустимо `1..5`) |
| `ACCESS_TOKEN_TTL` | Нет | `15m` | Время жизни JWT access-токена |
| `REFRESH_TOKEN_TTL` | Нет | `168h` (`7*24h`) | Время жизни refresh-токена |
| `AUTH_RATE_LIMIT_RPS` / `BURST` | Нет | `1.0` / `10` | Лимит запросов на `/api/v1/auth/*` по IP |
| `API_RATE_LIMIT_RPS` / `BURST` | Нет | `10.0` / `30` | Общий лимит запросов к API по IP |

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
| `OUTPUT_CSV_PATH` | Нет | `/data/observations.csv` | Путь для авто-экспорта CSV для ML (пустая строка отключает) |
| `CSV_DEDUPE_MODE` | Нет | `min_price` | `none` (все строки) или `min_price` (минимум цены на дату/маршрут/пересадки) |
| `CSV_ONLY_ACTUAL` | Нет | `true` | Оставлять в CSV только актуальные предложения (`raw.actual == true`) |
| `CSV_MIN_DAYS_TO_DEPARTURE` | Нет | `0` | Нижняя граница дней до вылета |
| `CSV_MAX_DAYS_TO_DEPARTURE` | Нет | `60` | Верхняя граница дней до вылета (горизонт модели 60 дней) |
| `RUN_ONCE` | Нет | `false` | `true` — выполнить один цикл сбора и завершиться |

---

## 3. Частые команды управления Docker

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
  -d '{"origin":"LED","destination":"MOW"}'

# 4. Получение списка маршрутов и последних прогнозов
curl -s http://localhost:8080/api/v1/tickets \
  -H "Authorization: Bearer <ACCESS_TOKEN>"

# 5. Настройка алерта на снижение цены
curl -s -X PUT http://localhost:8080/api/v1/alerts/1 \
  -H "Authorization: Bearer <ACCESS_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"target_price":2500,"min_probability":0.7,"is_enabled":true}'
```

---

## 5. Локальный запуск автотестов

```bash
# Backend (Go)
cd backend
go test -v -count=1 ./...

# Frontend (React / Vitest / TypeScript)
cd frontend
npm ci
npm run typecheck
npm run test
npm run build

# Scripts (Python / pytest / ruff)
cd ..
python -m pytest -v scripts/tests
python -m ruff check scripts
```

---

## 6. Безопасность контейнеров

- Все прикладные контейнеры (`pdp_backend`, `pdp_frontend`, `pdp_collector`) запускаются от **непривилегированного пользователя** (`10001:10001` или `nginx` `101`).
- Для `pdp_backend` и `pdp_collector` включены `read_only: true`, `cap_drop: [ALL]` и `no-new-privileges:true`.
- PostgreSQL проброшен только на `127.0.0.1:5432` и не торчит во внешнюю сеть.
- Внутренние маршруты `/api/v1/internal/*` доступны только при передаче валидного `X-Internal-API-Key` (проверка в постоянном времени).
