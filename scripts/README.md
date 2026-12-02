# Сборщик цен Aviasales и конвертер в CSV (Docker + CLI)

Модуль периодически опрашивает API Aviasales (`/v2/prices/latest`), сохраняет сырые наблюдения в JSONL, опционально отправляет снимки в Go-бэкенд и обновляет CSV-датасет для ML-модели.

## Запуск в Docker (все параметры в `.env`)

```bash
cd scripts
cp .env.example .env
# Впишите AVIASALES_API_TOKEN (и при необходимости INTERNAL_API_KEY)
docker compose up --build -d
```

Просмотр логов:
```bash
docker compose logs -f collector
```

## Основные переменные окружения
- `AVIASALES_API_TOKEN` — токен Travelpayouts / Aviasales API (обязателен).
- `POLL_INTERVAL` — период опроса API (`30m`, `3h`, `6h`, `1d`, по умолчанию `3h`).
- `AVIASALES_ROUTES` — маршруты через запятую (`LED:MOW,SVO:AER`), лимит MVP задаётся `AVIASALES_MAX_ROUTES=5`.
- `AUTO_DISCOVER_ROUTES` — если `true` и заданы `BACKEND_URL` + `INTERNAL_API_KEY`, перед каждым циклом автоматически запрашивает активные маршруты из Go-бэкенда (`GET /api/v1/internal/routes`) и при наличии соответствий ID может загружать снимки через `POST /api/v1/internal/snapshots`.
- `AVIASALES_MONTHS` — на сколько месяцев вперёд запрашивать цены (`3`).
- `OUTPUT_JSONL_PATH` — путь к JSONL (`/data/price_observations.jsonl`).
- `OUTPUT_CSV_PATH` — путь к итоговому CSV для ML (`/data/observations.csv`; при прямом запуске пустая строка отключает автоэкспорт, Compose подставляет путь по умолчанию).
- `CSV_DEDUPE_MODE`, `CSV_ONLY_ACTUAL`, `CSV_MIN_DAYS_TO_DEPARTURE`, `CSV_MAX_DAYS_TO_DEPARTURE` — параметры подготовки CSV.
- `RUN_ONCE=true` — выполнить один цикл и завершиться.
