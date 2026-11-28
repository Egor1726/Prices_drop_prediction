# Сбор данных по API Aviasales (Travelpayouts)

Скрипт [fetch_aviasales.py](../fetch_aviasales.py) получает актуальные цены на авиабилеты через эндпоинт `/v2/prices/latest` и сохраняет наблюдения в формате JSONL (совместимом с `price_observations.jsonl`).

## Переменные окружения
- `AVIASALES_API_TOKEN` (или `TRAVELPAYOUTS_TOKEN`) — токен API Travelpayouts / Aviasales (передаётся в заголовке `X-Access-Token`).
- `INTERNAL_API_KEY` — опционально, при отправке снимков в Go-бэкенд (`--push-backend-url`).

## Пример запуска

```bash
export AVIASALES_API_TOKEN="your_token_here"
python scripts/fetch_aviasales.py \
  --route LED:MOW \
  --route LED:AER \
  --months 3 \
  --currency rub \
  --output data/price_observations.jsonl
```

Опциональная отправка в Go-бэкенд:
```bash
python scripts/fetch_aviasales.py \
  --route LED:MOW \
  --push-backend-url http://localhost:8080 \
  --route-map LED-MOW=1
```
