# Prices_drop_prediction (SkyDrop MVP)

Сервис мониторинга цен на авиабилеты и предсказания вероятности их падения на горизонте 60 дней.  
Разработан в рамках MVP с ограничением **до 5 одновременно анализируемых маршрутов**.

## Состав проекта

- `backend/` — REST API на **Go + Gin** и **PostgreSQL 16** (JWT + Argon2id, ротация refresh-токенов, rate limiting, внутренние ручки для скрапера и ML, миграции БД).
- `frontend/` — веб-интерфейс на **React + TypeScript + Vite** за **Nginx** (дашборд маршрутов с лимитом 5/5, график истории цен, алерты, профиль).
- `scripts/` — сборщик цен из **Aviasales / Travelpayouts API** (`run_collector.py`, `fetch_aviasales.py`) и конвертер JSONL -> CSV с ML-признаками (`convert_to_csv.py`).
- `docs/` — документация и схемы:
  - [Руководство по Docker, сборке и настройке сервиса](docs/deployment.md)
  - [Архитектура и Mermaid-диаграммы](docs/architecture.md)
  - [API-контракт](docs/api.md)

## Быстрый старт (Docker)

1. **PostgreSQL + Go Backend** (`http://localhost:8080`):
   ```bash
   cd backend
   cp .env.example .env
   docker compose up --build -d
   ```

2. **React Frontend** (`http://localhost:3000`):
   ```bash
   cd frontend
   cp .env.example .env
   docker compose up --build -d
   ```

3. **Сборщик цен Aviasales** (в фоне по расписанию `POLL_INTERVAL`):
   ```bash
   cd scripts
   cp .env.example .env
   # Впишите AVIASALES_API_TOKEN (и INTERNAL_API_KEY, совпадающий с backend/.env)
   docker compose up --build -d
   ```

Подробная инструкция по всем переменным окружения, командам управления и тестированию находится в [docs/deployment.md](docs/deployment.md).
