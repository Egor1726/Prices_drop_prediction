# HTTP API SkyDrop MVP

Пользовательские и служебные пути начинаются с `/api/v1`. В таблицах ниже этот префикс сокращён. Проверки состояния расположены в корне. По умолчанию API доступен на `http://localhost:8080`; веб-интерфейс использует прокси Nginx на порту 3000.

Обозначения доступа: **JWT** — `Authorization: Bearer <access_token>`, **ключ** — `X-Internal-API-Key`, **открытый** — заголовок авторизации не требуется. Тела и ответы используют JSON. Прочерк означает отсутствие параметров или тела. Идентификаторы маршрутов — положительные целые. Даты во входных строках календаря используют `YYYY-MM-DD`, временные метки — RFC 3339. Ошибки API возвращаются в форме `{"error":"сообщение"}`, проверка готовности дополнительно возвращает `status`.

## Общие ошибки

- `400` — некорректный JSON, неизвестное поле тела, неверный параметр или нарушение правила запроса. Для JSON-тел действует лимит 1 МиБ по умолчанию, при превышении возвращается `413`.
- `401` — отсутствует или неверен JWT/ключ, либо ошибочны данные пользователя или сессии. Для служебных путей при отсутствии настройки ключа возвращается `503`.
- `429` — лимит запросов по IP для группы auth или API. При ошибке приложения или хранилища возможен `500`. Предзапрос `OPTIONS` возвращает `204`, заголовки CORS добавляются только для разрешённых origin.
- `404` — объект из контракта не найден. `409` — конфликт уникальности или лимит маршрутов. Ошибки конкретных операций указаны в таблицах.

## Состояние, сессия и профиль

| Метод и путь | Доступ | Назначение и вход | Успех | Ошибки операции |
|---|---|---|---|---|
| `GET /healthz` (в корне) | Открытый | Живость, — | 200 `{"status":"ok"}` | — |
| `GET /readyz` (в корне) | Открытый | Готовность PostgreSQL, — | 200 `{"status":"ready"}` | 503 `{"status":"degraded","error":"database unreachable"}` |
| `POST /auth/register` | Открытый | Создать аккаунт, JSON `email, password, full_name` | 201 объект Session | 400 валидация, 409 email занят |
| `POST /auth/login` | Открытый | Войти, JSON `email, password` | 200 Session | 400 некорректный JSON, 401 неверные данные, 403 неактивный пользователь |
| `POST /auth/refresh` | Открытый | Обновить пару токенов, JSON `refresh_token` | 200 Session | 401 отсутствующий или недействительный токен, 403 неактивный пользователь |
| `POST /auth/logout` | Открытый | Отозвать refresh-токен, JSON `refresh_token` | 200 `{"status":"logged_out"}` | 400 некорректный JSON |
| `GET /account` | JWT | Прочитать профиль, — | 200 `{user: User}` | 403 неактивный аккаунт, 404 аккаунт отсутствует |
| `PATCH /account` | JWT | Изменить имя, JSON `full_name` | 200 `{user: User}` | 400 имя не прошло валидацию, 404 аккаунт отсутствует |
| `POST /account/password` | JWT | Сменить пароль, JSON `current_password, new_password` | 200 `{"status":"password_updated"}` | 400 валидация, 401 неверный текущий пароль, 403 неактивный аккаунт, 404 аккаунт отсутствует |

Query и path-параметров в этой группе нет. Email нормализуется, максимальная длина — 254 байта. Имя после удаления пробелов по краям — 2–100 байт, новый пароль — 8–128 байт и содержит букву и цифру. Refresh-токен ротируется. При повторном использовании отозванного токена сервис пытается отозвать токены пользователя. Смена пароля отзывает refresh-токены. Выпущенный access-токен действует до истечения срока.

## Аэропорты, маршруты и алерты

| Метод и путь | Доступ | Назначение и вход | Успех | Ошибки операции |
|---|---|---|---|---|
| `GET /airports` | JWT | Справочник, — | 200 `{airports: Airport[]}` | — |
| `GET /tickets` | JWT | Активные маршруты с ценой и прогнозом, — | 200 `{tickets: Overview[], count, max_analyzed_flights}` | — |
| `POST /tickets` | JWT | Добавить в общий список, JSON `origin, destination` | 201 `{route: Route}` | 400 одинаковые или неизвестные IATA-коды, 409 дубликат/лимит |
| `GET /tickets/:id` | JWT | Карточка маршрута или одного рейса, path `id`, query ниже, тело — | 200 `{route, latest_prices: LatestPrice[], latest_prediction?: Prediction, price_history: Snapshot[], selected_flight?: LatestPrice, days_to_departure?, effective_horizon_days?}` | 400 неверный ID, дата, пересадки или горизонт, 404 нет маршрута |
| `GET /tickets/:id/available-dates` | JWT | Даты вылета для календаря, path `id`, тело — | 200 `{route_id, dates: AvailableDate[], allowed_horizons: int[]}` | 400 неверный ID, 404 нет маршрута |
| `DELETE /tickets/:id` | JWT | Деактивировать маршрут, path `id`, тело — | 200 `{"status":"deactivated"}` | 400 неверный ID, 404 нет активного маршрута |
| `POST /tickets/:id/prediction/refresh` | JWT | Рассчитать прогноз **для одного рейса**, path `id`, JSON `depart_date` (обязателен), `horizon_days?`, `stops?` (одноимённые query как запасной вариант) | 200 `{prediction: Prediction}` | 400 ID, дата (не указана, формат, сегодня или в прошлом, нет цены на эту дату), горизонт вне `7/14/30/60`, пересадки или неактивный маршрут, 404 нет маршрута, 502 ML недоступен/ответ непригоден |
| `GET /alerts` | JWT | Алерты пользователя и их состояние, — | 200 `{alerts: AlertStatus[]}` | — |
| `PUT /alerts/:route_id` | JWT | Создать или заменить алерт на рейс, path `route_id`, JSON `depart_date`, `horizon_days` (оба обязательны), `target_price?, min_probability?, is_enabled?` | 200 `{alert: Alert}` | 400 ID, дата (формат, не позже завтрашнего дня), горизонт вне `7/14/30/60`, порог или неактивный маршрут, 404 нет маршрута |
| `DELETE /alerts/:route_id` | JWT | Удалить свой алерт, path `route_id`, query `depart_date`, `horizon_days` (обязательны), тело — | 200 `{"status":"deleted"}` | 400 неверный ID, дата или горизонт, 404 алерт отсутствует |

### Прогноз для выбранного рейса

Прогноз строится не по маршруту, а по **одному рейсу**: пара «маршрут + дата вылета» (`depart_date`), для которой берётся самое дешёвое текущее предложение (или конкретный вариант по `stops`). Пользователь выбирает дату в календаре, а `GET /tickets/:id/available-dates` возвращает будущие даты с ценой (по одной самой дешёвой записи на дату) — недоступные даты в календаре не выбираются.

**Горизонт.** `horizon_days` — только `7`, `14`, `30` или `60` (настройка `ALLOWED_HORIZON_DAYS`): для каждого горизонта обучена отдельная модель. Любое другое значение даёт `400`. При отсутствии берётся `DEFAULT_HORIZON_DAYS` (60).

**Ранняя остановка.** Окно наблюдения не выходит за дату вылета: `effective_horizon_days = min(horizon_days, дней до вылета)`. Для 60 дней и рейса через 31 день цена отслеживается только 31 день. В `Prediction` сохраняются оба значения: `horizon_days` — запрошенный (по нему прогноз ищется), `effective_horizon_days` — фактическое окно. ML-сервис выбирает модель ближайшего к фактическому окну горизонта: при 11 днях до вылета и запросе 14 — модель 14 дней, на следующий день (10 дней) — модель 7 дней. Рейс, вылетающий сегодня или уже вылетевший, спрогнозировать нельзя (`400`).

Query карточки: `depart_date` (YYYY-MM-DD) и `stops` (0–10) фильтруют историю и выбирают рейс; с `depart_date` в ответе появляются `selected_flight` (самое дешёвое предложение даты), `days_to_departure` и, если указан и `horizon_days`, `effective_horizon_days`. `history_limit` допускает 1–180, при отсутствии или непригодном значении используется 60. `horizon_days` (только `7/14/30/60`) вместе с `depart_date` выбирает прогноз именно этого рейса и горизонта; без `depart_date` возвращается последний прогноз по маршруту. Витрина (`latest_prices`) содержит до 20 предложений с датой вылета не раньше сегодняшнего дня. Для POST обновления прогноза значения из тела имеют приоритет над query. Дашборд показывает маршрут, самое дешёвое предложение и последний прогноз по маршруту (с датой рейса, для которого он считался); выбрать дату и посчитать прогноз можно на странице маршрута.

Алерт привязан к рейсу и периоду: ключ — пользователь, маршрут, `depart_date` и `horizon_days` (на один рейс можно подписаться с разными горизонтами). `target_price` положителен либо отсутствует, `min_probability` лежит в 0–1 (по умолчанию 0,7), `is_enabled` по умолчанию `true`. Цена сравнивается с самым дешёвым предложением именно этой даты, вероятность берётся из последнего прогноза именно этого рейса и горизонта. При выполнении обоих порогов причина цены проверяется первой. Причины — `target_price_reached`, `predicted_drop_probability_met`. Отдельной рассылки нет.

**Динамика при приближении вылета.** При каждом чтении `GET /alerts` пересчитываются `days_to_departure` и `effective_horizon_days = min(horizon_days, days_to_departure)`. Если прогноз по алерту устарел (сделан в предыдущие сутки или при другом фактическом окне), он пересчитывается (не более 3 пересчётов за запрос, ошибка ML не ломает ответ — остаётся прежний прогноз). Так алерт на 14 дней за 11 дней до вылета использует модель 14 дней, а за 10 дней — модель 7 дней. У алерта на вылетевший рейс `expired = true`: он не срабатывает и не пересчитывается. Фонового планировщика нет — пересчёт происходит при открытии списка алертов.

## Служебный API

| Метод и путь | Доступ | Назначение и вход | Успех | Ошибки операции |
|---|---|---|---|---|
| `GET /internal/routes` | Ключ | Получить активные маршруты, — | 200 `{routes: Route[], count}` | — |
| `POST /internal/snapshots` | Ключ | Сохранить наблюдение цены, JSON ниже | 201 `{snapshot: Snapshot}` | 400 валидация или неактивный маршрут, 404 нет маршрута |
| `POST /internal/predictions` | Ключ | Сохранить внешний прогноз, JSON ниже | 201 `{prediction: Prediction}` | 400 валидация или неактивный маршрут, 404 нет маршрута |

Снимок принимает `route_id, depart_date, stops, price, currency` и необязательные `return_date, market, airline, flight_number, departure_at, duration_min, link, source`. Цена положительная, пересадки неотрицательные, валюта — три буквы, рынок — две (по умолчанию RU), дата возврата не раньше вылета, `source` по умолчанию `scraper` при пустой строке и не длиннее 32 байт. Ограничения SQL дополнительно применяются при записи, включая положительную продолжительность, если передана. `stops` при отсутствии получает нулевое значение.

Прогноз принимает `route_id, depart_date, stops, price_now, p_drop` и необязательные `horizon_days, model_name`. Цена и пересадки неотрицательны, вероятность 0–1, горизонт — один из `ALLOWED_HORIZON_DAYS` (0 трактуется как `DEFAULT_HORIZON_DAYS`), дата вылета не раньше завтрашнего дня, имя модели до 64 байт. `effective_horizon_days` сервер вычисляет сам. Отсутствующие числовые поля декодируются в Go как нули. Сервер выставляет время наблюдения и прогноза. У служебных операций нет query или path-параметров. При Pull backend передаёт внешнему `POST /predict` маршрут, цену и пересадки выбранного рейса, валюту, его дату вылета, запрошенный `horizon_days`, `effective_horizon_days` и наблюдения: историю этого рейса (до 60 дней) и срез маршрута за последний день наблюдений (цены других рейсов нужны признаку «цена относительно медианы маршрута»). Ожидается 200 с `p_drop` и полями `effective_horizon_days, model_name, drop_predicted`; `effective_horizon_days` сервис пересчитывает сам по датам, при его отсутствии backend подставляет свой. Запрошенный `horizon_days` сохраняется как есть.

## Модели ответа

Знак `?` означает поле, которое может отсутствовать. Числа сериализуются как JSON number, флаги как boolean, UUID и даты как строки. Даты в ответах Go представлены метками времени RFC 3339.

| Модель | Поля |
|---|---|
| Session | `access_token, refresh_token, token_type, expires_in` (секунды), `user: User` |
| User | `id, email, full_name, role, is_active, created_at, updated_at` |
| Airport | `iata_code, name, city_code, country_code, time_zone, lat, lon` |
| Route | `route_id, origin, destination, is_active, added_at` |
| Overview | `route: Route, latest_price?: LatestPrice, latest_prediction?: Prediction` |
| LatestPrice | `route_id, depart_date, stops, price, currency, airline, departure_at?, observed_date, link?` |
| Snapshot | `observed_date, observed_at, run_id?, route_id, depart_date, return_date?, stops, price, currency, market, airline, flight_number, departure_at?, duration_min?, found_at?, link?, source` |
| AvailableDate | `depart_date, stops, min_price, currency, airline, observed_date` — самое дешёвое текущее предложение на дату |
| Prediction | `prediction_id, predicted_at, model_id, model_name?, observed_date, route_id, depart_date, stops, price_now, horizon_days` (запрошенный), `effective_horizon_days` (фактическое окно), `p_drop, drop_predicted` |
| Alert | `id, user_id, route_id, depart_date, horizon_days, target_price?, min_probability, is_enabled, created_at, updated_at` |
| AlertStatus | `alert: Alert, route: Route, latest_price?: LatestPrice, latest_prediction?: Prediction, days_to_departure, effective_horizon_days, expired, triggered, trigger_reason?` |

## Примеры

Начать с регистрации либо входа. Примеры иллюстрируют форму ответов, фактические ID и токены генерируются сервером.

```bash
curl -i http://localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"student@example.com","password":"StrongPass1","full_name":"Иван Петров"}'
```

Ответ 201:

```json
{"access_token":"<jwt>","refresh_token":"<refresh>","token_type":"Bearer","expires_in":900,"user":{"id":"a55dfa44-1979-4ad0-88f9-bbe93010e687","email":"student@example.com","full_name":"Иван Петров","role":"user","is_active":true,"created_at":"2026-12-02T09:00:00Z","updated_at":"2026-12-02T09:00:00Z"}}
```

Создание маршрута и чтение карточки с ещё пустой историей:

```bash
curl -i http://localhost:8080/api/v1/tickets \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"origin":"LED","destination":"SVO"}'
curl -i 'http://localhost:8080/api/v1/tickets/1?history_limit=60' \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

Ответы 201 и 200 соответственно. Подставьте возвращённый `route_id` вместо `1`.

```json
{"route":{"route_id":1,"origin":"LED","destination":"SVO","is_active":true,"added_at":"2026-12-02T09:01:00Z"}}
```

```json
{"route":{"route_id":1,"origin":"LED","destination":"SVO","is_active":true,"added_at":"2026-12-02T09:01:00Z"},"latest_prices":[],"price_history":[]}
```

Выбор рейса и прогноз. Сначала даты для календаря, затем прогноз на 60 дней для рейса, вылетающего через 31 день: окно сокращается до 31 дня.

```bash
curl -i http://localhost:8080/api/v1/tickets/1/available-dates \
  -H "Authorization: Bearer $ACCESS_TOKEN"
curl -i -X POST http://localhost:8080/api/v1/tickets/1/prediction/refresh \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"depart_date":"2027-01-04","horizon_days":60}'
```

```json
{"route_id":1,"dates":[{"depart_date":"2027-01-04T00:00:00Z","stops":0,"min_price":8500,"currency":"RUB","airline":"SU","observed_date":"2026-12-04T00:00:00Z"}],"allowed_horizons":[7,14,30,60]}
```

```json
{"prediction":{"prediction_id":17,"predicted_at":"2026-12-04T09:05:00Z","model_id":4,"model_name":"gb-60d","observed_date":"2026-12-04T00:00:00Z","route_id":1,"depart_date":"2027-01-04T00:00:00Z","stops":0,"price_now":8500,"horizon_days":60,"effective_horizon_days":31,"p_drop":0.42,"drop_predicted":false}}
```

Алерт на рейс (дата вылета и горизонт обязательны). Последующий GET `/api/v1/alerts` возвращает вычисленный `triggered`, `days_to_departure` и `effective_horizon_days`; удаляется алерт по тем же `depart_date` и `horizon_days` в query.

```bash
curl -i -X PUT http://localhost:8080/api/v1/alerts/1 \
  -H "Authorization: Bearer $ACCESS_TOKEN" -H 'Content-Type: application/json' \
  -d '{"depart_date":"2027-01-04","horizon_days":14,"target_price":5000,"min_probability":0.7,"is_enabled":true}'
curl -i -X DELETE 'http://localhost:8080/api/v1/alerts/1?depart_date=2027-01-04&horizon_days=14' \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

Ответ 200 на PUT:

```json
{"alert":{"id":"31255fab-d9ff-4ad7-b0a2-922cc58d6827","user_id":"a55dfa44-1979-4ad0-88f9-bbe93010e687","route_id":1,"depart_date":"2027-01-04T00:00:00Z","horizon_days":14,"target_price":5000,"min_probability":0.7,"is_enabled":true,"created_at":"2026-12-02T09:02:00Z","updated_at":"2026-12-02T09:02:00Z"}}
```

## Время отклика

Числа ниже — проектные цели p95 по времени полного ответа backend при расчётном пике около 22 RPS из [модели нагрузки](load.md), без клиентской сети и загрузки статических файлов. Замеры для этих целей отсутствуют.

| Операция | Цель p95 | Обоснование |
|---|---:|---|
| Чтение справочника, профиля, маршрутов, истории и алертов | ≤ 300 мс | чтение ограниченных выборок, отдельная витрина текущих цен |
| CRUD маршрутов и алертов, загрузка снимка | ≤ 500 мс | дополнительный бюджет на транзакцию и ожидание записи |
| Регистрация, вход, смена пароля | ≤ 800 мс | Argon2id увеличивает вычислительное время |
| Синхронный прогноз с подключённым ML | ≤ 6 с | отдельный бюджет на сетевой вызов и вычисление, одна успешная попытка |

Таймаут ML по умолчанию — 5 с на попытку, при временной ошибке возможна вторая попытка с паузой 150 мс. Лимит времени записи HTTP backend по умолчанию — 15 с. Таймауты ограничивают ожидание и сами по себе не подтверждают p95.
