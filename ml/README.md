# ML: обучение и инференс

Пакет `ml/` запускается **из корня репозитория** (`python -m ml.<module>`).

| Файл | Назначение |
|---|---|
| `features.py` | признаки; один и тот же код используется при обучении и в сервисе (нет train/serve skew) |
| `dataset.py` | разметка таргета (падение цены на ≥ `drop_pct` от текущей в течение `horizon_days`) |
| `train_gb.py` | градиентный бустинг, логирование accuracy, по одной модели на горизонт |
| `predictor.py` | инференс без зависимости от фреймворка (читает `artifacts/registry.json`) |
| `app.py` | FastAPI: `POST /predict`, `GET /healthz` — контракт из `ml_integration_guide.md` (вариант A) |
| `tests/` | `python -m pytest ml/tests` |

## Обучение

```bash
pip install -r ml/requirements-train.txt
python -m ml.train_gb --csv scripts/data/observations.csv --horizons 7,14,30,60
```

Результат: `ml/artifacts/gb_<h>d.joblib` + `registry.json`; логи — `ml/logs/train_gb.log`,
`ml/logs/runs.jsonl` (параметры и метрики каждого запуска), `ml/logs/stage_accuracy_<h>d_<ts>.csv`
(accuracy на train/test после каждой итерации бустинга).

* Сплит `--split auto`: по времени (последний размеченный запуск сборщика — тест, метки train считаются только
  по данным до этого момента), если размеченных запусков ≥ 2; иначе по рейсам (`group`) с предупреждением в логе.
* Модели из `artifacts/` обучены на `scikit-learn==1.9.1`; после обучения на другой версии держите её же в `requirements.txt`.

## Запуск сервиса

```bash
# локально
pip install -r ml/requirements.txt
INTERNAL_API_KEY=dev-internal-ml-api-key-24chars uvicorn ml.app:app --port 8000

# Docker (после docker compose up в backend/)
cd ml && cp .env.example .env && docker compose up --build -d
```

В `backend/.env`: `ML_SERVICE_URL=http://ml-service:8000` (для локального uvicorn — `http://host.docker.internal:8000`),
`INTERNAL_API_KEY` должен совпадать. Затем пересоздать backend: `docker compose up -d --force-recreate backend`.

Проверка:

```bash
curl -s localhost:8000/predict -H "Content-Type: application/json" -H "X-Internal-API-Key: <key>" -d '{
  "route_id":1,"origin":"LED","destination":"MOW","depart_date":"2026-12-20","stops":0,
  "price_now":3000,"currency":"RUB","horizon_days":14,"price_history":[]}'
```

Ответ: `{"p_drop":…,"drop_predicted":…,"horizon_days":14,"model_horizon_days":14,"model_name":"gb-14d-<дата>"}`.
Для `horizon_days`, на который модель не обучена, берётся ближайшая по горизонту модель (`model_horizon_days` это показывает).

## Что модель видит на инференсе

Только то, что присылает backend: маршрут, `depart_date`, `stops`, `price_now`, `price_history`.
Из истории берутся записи **того же рейса** (`depart_date` + `stops`, более ранние даты) и цены маршрута за последний день истории.
Поэтому `found_age_minutes`, `duration_min`, `price_per_km` и т.п. в модели не используются.

## Известные ограничения backend (стоит поправить)

* `TicketService.RefreshPrediction` берёт `ListLatestPrices(routeID, 1)` — это самая ранняя `depart_date` маршрута
  (`ORDER BY depart_date ASC`), которая может быть уже в прошлом (витрина не чистится), а `ListPriceHistory(routeID, nil, nil, 60)` —
  60 последних строк **всего маршрута**, а не этого рейса. Из-за этого история конкретного рейса почти всегда пустая.
  Лучше передавать `latest.DepartDate` и `latest.Stops` в `ListPriceHistory` и выбирать ближайший будущий рейс.
* Сервис не падает на прошедшей дате вылета (ставит `days_to_departure = 0` и пишет предупреждение в лог).
