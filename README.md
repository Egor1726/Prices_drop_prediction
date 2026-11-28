# Prices_drop_prediction

Проект по предсказанию вероятности падения цен на авиабилеты за 60 последующих дней (MVP: до 5 одновременно анализируемых рейсов).

## Backend (Go + Gin)

Документация:
- [Обновлённые архитектурные диаграммы (Mermaid)](docs/architecture.md)
- [API-контракт](docs/api.md)

### Основные возможности MVP
- **Аутентификация и аккаунт**: регистрация, вход, ротация refresh-токенов с защитой от повторного использования, смена пароля, хеширование Argon2id, короткоживущие JWT (HS256).
- **Рейсы и история цен (`/api/v1/tickets`)**: строгий лимит **до 5 активных рейсов** в анализе (`MAX_ANALYZED_FLIGHTS=5`, защита через транзакцию PostgreSQL + `pg_advisory_xact_lock`).
- **Интеграция с Python ML-моделью**: запрос прогнозов по HTTP с ретраями и таймаутами + защищённый внутренний push-эндпоинт `/api/v1/internal/predictions` (`X-Internal-API-Key`).
- **Алерты / Watchlist (`/api/v1/alerts`)**: подписки пользователей на снижение цены или достижение вероятности падения (реализация блока `??` на исходной схеме).
- **Безопасность и надёжность**: per-IP rate limiting, строгий JSON-парсинг (`DisallowUnknownFields`), ограничение размера тела запроса, CORS allowlist, security headers, graceful shutdown, `/healthz` и `/readyz`.

### Запуск в Docker

```bash
cd backend
cp .env.example .env
docker compose up --build -d
```

Проверка готовности:
```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
```

### Локальный запуск тестов

```bash
cd backend
go test -v -race ./...
```
