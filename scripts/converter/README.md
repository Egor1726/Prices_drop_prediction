# Конвертер JSONL -> CSV для ML-модели

Скрипт [convert_to_csv.py](../convert_to_csv.py) преобразует JSONL-наблюдения Aviasales (`price_observations.jsonl`) в табличный CSV-датасет с признаками для модели предсказания падения цен.

## Колонки и ML-признаки
- Базовые поля: `fetched_at`, `observed_date`, `observed_hour`, `source`, `origin`, `destination`, `route`, `depart_date`, `departure_at`, `return_date`, `is_round_trip`, `price`, `currency`, `transfers`, `duration_min`, `distance_km`, `gate`, `trip_class`, `actual`, `show_to_affiliates`, `found_at`.
- Вычисляемые признаки:
  - `days_to_departure` — дней от `observed_date` до `depart_date`;
  - `found_age_minutes` — возраст кэша предложения (`fetched_at - found_at` в минутах);
  - `depart_dayofweek` (`0..6`), `depart_month` (`1..12`), `is_weekend_departure` (`1` для сб/вс);
  - `price_per_km`, `price_per_min`.

## Пример запуска

Полная выгрузка без потерь:
```bash
python scripts/convert_to_csv.py \
  --input "price_observations (2).jsonl" \
  --output data/observations.csv
```

Датасет под горизонт 60 дней с дедупликацией по минимальной цене на день/маршрут/дату вылета/пересадки:
```bash
python scripts/convert_to_csv.py \
  --input "price_observations (2).jsonl" \
  --output data/observations_60d.csv \
  --dedupe min_price \
  --only-actual \
  --min-days-to-departure 0 \
  --max-days-to-departure 60
```
