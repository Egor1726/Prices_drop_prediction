# ML: обучение и инференс

Пакет `ml/` запускается **из корня репозитория** (`python -m ml.<module>`).

| Файл | Назначение |
|---|---|
| `features.py` | признаки; один и тот же код используется при обучении и в сервисе (нет train/serve skew) |
| `dataset.py` | разметка таргета (падение цены на ≥ `drop_pct` от текущей в течение `horizon_days`, но не позже даты вылета рейса) |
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

Ответ: `{"p_drop":…,"drop_predicted":…,"horizon_days":14,"effective_horizon_days":14,"model_horizon_days":14,"model_name":"gb-14d-<дата>"}`.

* `horizon_days` — то, что запросил пользователь (7/14/30/60); возвращается как есть.
* `effective_horizon_days = min(horizon_days, дней до вылета)` — реальное окно наблюдения.
* `model_horizon_days` — горизонт модели, которая реально считала прогноз.

Для `depart_date` не позже даты наблюдения (рейс вылетел или вылетает сегодня) сервис отвечает `422`.

## Ранняя остановка: рейс ближе, чем горизонт

Пользователь выбирает дату вылета и горизонт (7/14/30/60), а окно наблюдения не может выходить за дату вылета.
Если до рейса 31 день, а выбрано 60 — цена отслеживается только 31 день. Это сделано одинаково в обучении и на инференсе:

* **Обучение** (`dataset.add_target`): окно метки — `[t, min(t + horizon, depart_date)]`. Падение цены после вылета рейса
  в метку не попадает (покрыто тестом `test_target_window_stops_at_departure`).
* **Признаки** (`features.effective_horizon`, `window_days`, `window_truncated`): окно `min(horizon модели, days_to_departure)`
  и флаг, что окно урезано датой вылета. Считаются тем же `row_features`, что и при обучении.
* **Инференс** (`Predictor.predict`): `effective = min(horizon_days, days_to_departure)`, модель выбирается по **фактическому** окну
  как ближайший обученный горизонт (при равенстве — меньший). Например, при моделях 7/14/30/60: до рейса 11 дней → модель 14 дней,
  на следующий день (10 дней) → модель 7 дней; запрос на 60 дней для рейса через 31 день → модель 30 дней.

После изменения набора признаков модели нужно переобучить (`python -m ml.train_gb ...`): старые артефакты продолжат работать
(лишние колонки они игнорируют), но без признаков окна.

## Что модель видит на инференсе

Только то, что присылает backend: маршрут, `depart_date`, `stops`, `price_now`, `horizon_days`, `price_history`.
Backend присылает историю **выбранного рейса** (его `depart_date` + `stops`, до 60 дней) и срез маршрута за последний день наблюдений
(цены других рейсов — для признака «цена относительно медианы маршрута»). Из истории модель берёт записи того же рейса
(более ранние даты) и цены маршрута за последний день истории.
Поэтому `found_age_minutes`, `duration_min`, `price_per_km` и т.п. в модели не используются.

## Известные ограничения

* Модель ищет падение цены у **самого дешёвого варианта рейса** выбранной даты (если `stops` не указан в запросе backend).
* Данных в `scripts/data/observations.csv` пока мало (около суток сбора): горизонты почти не различаются по меткам, а метрики
  не лучше «всегда нет падения». Содержательные прогнозы появятся только после нескольких недель сбора и переобучения.
