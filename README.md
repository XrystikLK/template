# TripGo: Trip Service

### 1. Запуск окружения

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
```

### 2. Применение миграций
Примените схему базы данных:

```bash
make migrate
```

### 3. Запуск сервиса
```bash
make run
```
Сервис поднимется на порту из переменной `HTTP_ADDR`, по умолчанию `:8080`.

---

## Переменные окружения

Все параметры конфигурации передаются через переменные окружения или локальный файл `.env`:

| Переменная | По умолчанию | Описание |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Адрес и порт HTTP-сервера |
| `HTTP_READ_TIMEOUT` | `5s` | Таймаут на чтение запроса целиком |
| `HTTP_READ_HEADER_TIMEOUT` | `2s` | Таймаут на чтение заголовков запроса |
| `HTTP_WRITE_TIMEOUT` | `5s` | Таймаут на запись ответа |
| `HTTP_IDLE_TIMEOUT` | `30s` | Таймаут простоя keep-alive соединения |
| `LOG_LEVEL` | `info` | Уровень логирования: `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | `10s` | Бюджет времени на graceful shutdown |
| `DATABASE_URL` | обязательная | DSN строка подключения к PostgreSQL |
| `DATABASE_MAX_CONNS` | `10` | Максимальное количество соединений в пуле `pgxpool` |
| `DATABASE_MIN_CONNS` | `2` | Минимальное количество поддерживаемых соединений в пуле |
| `DATABASE_MAX_CONN_LIFETIME` | `30m` | Максимальное время жизни одного соединения |
| `DATABASE_CONNECT_TIMEOUT` | `5s` | Таймаут на установку соединения с БД |
| `DATABASE_QUERY_TIMEOUT` | `3s` | Таймаут на выполнение одного SQL-запроса |
| `OTEL_SERVICE_NAME` | `trip-service` | Имя сервиса для телеметрии |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://localhost:22318` | Адрес OTLP-приемника телеметрии |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` | Протокол экспорта OTLP: `grpc`, `http/protobuf`, `http/json` |
| `OTEL_RESOURCE_ATTRIBUTES` | `service.namespace=tripgo...` | Дополнительные атрибуты ресурса OpenTelemetry |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | Сэмплирование трейсов: `always_on`, `always_off`, `traceidratio`, `parentbased_always_on`, `parentbased_always_off`, `parentbased_traceidratio` |
| `POSITION_CHECK_INTERVAL` | `30s` | Период срабатывания сканера устаревших поездок |
| `POSITION_STALE_AFTER` | `60s` | Порог отсутствия координат для отправки пуша |
| `POSITION_WORKERS` | `4` | Количество воркеров в пуле |
| `POSITION_QUEUE_SIZE` | `100` | Емкость очереди задач опроса |
| `PUSH_GRPC_ADDR` | `localhost:9090` | Адрес gRPC-сервера Push Service |
| `PUSH_REQUEST_TIMEOUT` | `1s` | Таймаут запроса к Push Service |
| `GRPC_ADDR` | `:9091` | Адрес и порт gRPC-сервера TripService |
| `BROKER_BROKERS` | обязательная | Список брокеров Kafka/Redpanda через запятую |
| `BROKER_PUBLISH_TIMEOUT` | `1s` | Таймаут публикации сообщения в Kafka |
| `BROKER_COMMIT_TIMEOUT` | `5s` | Таймаут коммита оффсета и опроса лага в Kafka |
| `BROKER_LAG_POLL_INTERVAL` | `10s` | Интервал опроса лага consumer-группы |
| `TRIP_EVENTS_TOPIC` | `trip.events.v1` | Топик публикации событий `TripCompletedEvent` |
| `TRIP_COMMANDS_TOPIC` | `trip.commands.v1` | Топик входящих команд `CreateTripCommand` |
| `TRIP_COMMANDS_DLQ_TOPIC` | `trip.commands.v1.dlq` | Топик DLQ для необработанных команд |
| `CONSUMER_GROUP` | `trip-service` | Имя consumer-группы Kafka |

---

## Команды Makefile

* `make run` — запуск сервиса локально.
* `make migrate` — накат всех миграций БД.
* `make migrate-down` — откат последней миграции.
* `make generate` — генерация типов и серверов из OpenAPI (`oapi-codegen`), protobuf/gRPC (`buf generate`) и моков (`mockgen`).
* `make test` — запуск unit-тестов с расчетом покрытия `domain` и `usecase` (покрытие > 95%).
* `make test-integration` — запуск интеграционных тестов с тегом `integration` на реальном PostgreSQL и Kafka/Redpanda.
* `make lint` — запуск `golangci-lint` с правилами `depguard`.

---

## Архитектура (Лабораторная работа 2)

Сервис разделен на слои с однонаправленными зависимостями внутрь: транспорт и репозиторий знают про usecase, usecase знает про domain, domain не знает ни про кого.

```
[cmd/main] ──> [internal/container]
                     │
       ┌─────────────┼──────────────┐
       ▼             ▼              ▼
[internal/http] [internal/usecase] [internal/repository]
       │             │              │
       │             ▼              ▼
       │     [internal/domain] [internal/model]
       │             ▲
       └─────────────┘
```

### Слои сервиса
* `cmd/main.go` — точка входа: считывает конфигурацию, создает зависимости через `container`, запускает HTTP-сервер и обрабатывает сигналы остановки `SIGINT`/`SIGTERM` с graceful shutdown.
* `internal/container/` — composition root: единственное место в сервисе, где создаются конкретные реализации (`pgxpool`, OpenTelemetry, репозитории, юзкейсы, хендлеры) и связываются между собой вручную без DI-фреймворка.
* `internal/domain/trip/` — правила поездки, валидация полей при создании, переходы состояний в методе `Finish`, доменные ошибки (`ErrTripNotFound`, `ErrTripCompleted`, `ErrDriverBusy`, `ValidationError`). Не зависит от HTTP, SQL и внешних библиотек.
* `internal/model/` — структуры данных, передаваемые между слоями.
* `internal/usecase/trip/` — сценарии бизнес-логики (`create`, `get`, `finish`). Пакет на каждое действие со своим `contract.go`.
* `internal/http/trip/` — HTTP-хендлеры (`create`, `get`, `finish`). Валидируют запросы, вызывают юзкейс и отдают JSON.
* `internal/http/domainerror/` — единое место маппинга доменных ошибок в RFC 9457 `application/problem+json`. Внутренние ошибки отдаются как 500 `internal_error` без раскрытия деталей бд.
* `internal/http/middleware/` — цепочка middleware: `Recover -> Tracing -> Logging -> Metrics -> router`.
* `internal/repository/trip/` — реализация хранилища на PostgreSQL (`pgx/v5`) и squirrel.
* `internal/infra/postgres/` — пул `pgxpool` с трейсером `otelpgx` и менеджер транзакций.
* `internal/infra/telemetry/` — настройка OpenTelemetry SDK и логгера `slog`.

### Правила зависимостей (`depguard`)
* `internal/domain` не импортирует `net/http`, `chi`, `pgx`, `squirrel`, `otel`, `api`.
* `internal/usecase` не импортирует `net/http`, `chi`, `pgx`, `squirrel`, `api`.
* `internal/http/*` не импортирует `internal/repository/*`, `internal/infra/*`.
Соблюдение правил проверяется линтером `depguard` в `.golangci.yml`.

### Где объявлены интерфейсы и почему
Интерфейсы объявляются на стороне потребителя в `contract.go`:
* `usecase/trip/create/contract.go` объявляет `tripRepository`, `txManager`, `logger` и `metrics`.
* `http/trip/create/contract.go` объявляет `useCase`.
* `http/server.go` объявляет `pinger` для ручки `/ready`.

**Почему интерфейсы там:**
1. **Инверсия зависимостей:** юзкейс диктует свои требования к репозиторию, а не подстраивается под него.
2. **Узкие интерфейсы:** каждому компоненту видны только нужные методы, что упрощает написание моков в тестах.
3. **Подготовка к gRPC (лабораторная работа 4):** при добавлении второго транспорта создается пакет `internal/grpc/` со своими контрактами к тем же юзкейсам. Домен и юзкейсы при этом не меняются.

### Наблюдаемость (Observability)
* **Логи (`slog`):** вывод в stdout в формате JSON. Каждая запись содержит `trace_id` и `span_id` через `TraceHandler`. В middleware пишется одна запись по завершении HTTP-запроса (`method`, `route`, `status`, `duration_ms`). Бизнес-события логируются в юзкейсах с указанием `trip_id` после успешного коммита транзакции.
* **Трейсы (OTel):** Корневой спан на входящий HTTP-запрос `{method} {http.route}` создается в middleware `Tracing`. Запросы к БД инструментируются на уровне пула через `otelpgx`.
* **Метрики (Prometheus):** `http.server.request.duration`, `http.server.active_requests`, `tripgo.trips.created`, `tripgo.trips.completed`. В атрибут `http.route` пишется строго шаблон маршрута (например, `/api/v1/trips/{tripId}`), а не URL с UUID, чтобы не раздувать кардинальность в Prometheus.
* **Middleware `Recover`:** перехватывает паники, логирует их со стектрейсом и возвращает клиенту 500 `internal_error`, не роняя сервис.

---

## Принятые технические решения

### 1. Уровень изоляции транзакций
Для транзакций в методе `txManager.Do` выбран уровень изоляции `ReadCommitted`. Это стандартный уровень в PostgreSQL с минимальными накладными расходами на блокировки.

Защита от аномалий обеспечивается схемой данных и логикой запросов:
1. Создание двух активных поездок предотвращается частичным уникальным индексом `WHERE status = 'active'`.
2. Завершение поездки защищено условием `WHERE status = 'active'` в запросе `UPDATE`.

Более тяжелые уровни (`RepeatableRead`, `Serializable`) не требуются и привели бы к лишним ошибкам сериализации с кодом 40001.

### 2. Менеджер транзакций
Менеджер транзакций реализован в пакете `internal/infra/postgres/transaction`. Метод `Do(ctx, fn)` открывает транзакцию `pgx.Tx` и передает её в контекст по приватному ключу `txKey{}`.

Репозиторий не принимает транзакцию аргументом: функция `transaction.GetExecutor(ctx, pool)` проверяет контекст и выбирает активную транзакцию или пул соединений.

При ошибке или панике внутри переданной функции транзакция откатывается, а при успехе фиксируется. Если внутри вызывается вложенный `Do`, менеджер повторно использует уже существующую транзакцию.

### 3. Запрет двух активных поездок на одного водителя
Ограничение задано в схеме базы данных:
```sql
CREATE UNIQUE INDEX trips_driver_active_idx ON trips (driver_id) WHERE status = 'active';
```
При попытке создать две активные поездки на одного водителя база возвращает ошибку уникальности с кодом 23505. Репозиторий перехватывает её и возвращает `ErrDriverBusy`, который хендлер преобразует в статус 409 Conflict со структурой `driver_busy`.

### 4. Защита от состояния гонки при завершении поездки
Завершение поездки выполняется атомарно через условие в SQL-запросе:
```sql
UPDATE trips
SET status = 'completed', finished_at = $1, updated_at = now()
WHERE id = $2 AND status = 'active'
RETURNING id, user_id, driver_id, start_latitude, start_longitude, end_latitude, end_longitude, price, status, started_at, finished_at, created_at, updated_at;
```
Если несколько параллельных запросов пытаются завершить одну поездку, строку обновит только один из них. Если затронуто 0 строк, репозиторий проверяет причину: если поездка уже завершена, возвращается `409 trip_completed`, если не найдена — `404 trip_not_found`.

### 5. Ручки мониторинга
* `/health` проверяет жизнеспособность процесса HTTP-сервера и возвращает 200 OK. Ручка намеренно не опрашивает базу данных, чтобы временная недоступность БД не приводила к аварийному перезапуску контейнера оркестратором.
* `/ready` проверяет готовность сервиса принимать пользовательский трафик через `pool.Ping(ctx)`. При недоступности базы возвращается 503 Service Unavailable, при доступности — 200 OK.

---

## Опрос устаревших поездок (Лабораторная работа 3)

### Архитектурная схема

```
┌─────────────────────────────────┐
│     Сканер (time.Ticker)        │
│   (POSITION_CHECK_INTERVAL)     │
└────────────────┬────────────────┘
                 │ Выборка устаревших поездок (POSITION_STALE_AFTER)
                 ▼
┌─────────────────────────────────┐
│     Ограниченная очередь        │ <─── Отмена (Cancel) при получении координаты
│   (POSITION_QUEUE_SIZE)         │      (inFlight дедупликация)
└────────────────┬────────────────┘
                 │
                 ▼
┌─────────────────────────────────┐
│    Пул воркеров (fixed size)    │
│       (POSITION_WORKERS)        │
└────────────────┬────────────────┘
                 │ POST /api/v1/push (PUSH_REQUEST_TIMEOUT)
                 ▼
┌─────────────────────────────────┐
│          Push Service           │
└─────────────────────────────────┘
```

1. **Сканер:** фоновая горутина, срабатывающая с интервалом `POSITION_CHECK_INTERVAL`. На каждом тике выполняет SQL-запрос за активными поездками, у которых с момента последней координаты (или старта поездки) прошло более `POSITION_STALE_AFTER`. Защищен от наложений тиков.
2. **Очередь и дедупликация:** буферизованный канал ёмкостью `POSITION_QUEUE_SIZE` и синхронизированное множество `inFlight`. Если поездка уже ожидает обработки, повторно в очередь она не ставится (метрика `tripgo.stale_checks{result="duplicate"}`).
3. **Отмена при получении координаты:** при вызове `POST /api/v1/trips/{tripId}/positions` поездка немедленно удаляется из `inFlight`. Когда воркер извлекает задачу из канала, он проверяет актуальность — отмененные задачи отбрасываются без похода в Push Service.
4. **Worker Pool:** фиксированное количество горутин (`POSITION_WORKERS`). Каждая задача обрабатывается с таймаутом `PUSH_REQUEST_TIMEOUT`. Ошибки внешнего сервиса логируются и учитываются в телеметрии, но не приводят к падению воркера. Вызов связывается со спаном сканера через OpenTelemetry span link.

### Параметры конфигурации

| Переменная | По умолчанию | Описание |
|---|---|---|
| `POSITION_CHECK_INTERVAL` | `30s` | Период срабатывания сканера устаревших поездок |
| `POSITION_STALE_AFTER` | `60s` | Порог времени молчания координаты для признания поездки устаревшей |
| `POSITION_WORKERS` | `4` | Количество горутин в пуле воркеров |
| `POSITION_QUEUE_SIZE` | `100` | Максимальная емкость буфера очереди задач |
| `PUSH_GRPC_ADDR` | `localhost:9090` | Адрес gRPC-сервера внешнего сервиса Push Service |
| `PUSH_REQUEST_TIMEOUT` | `1s` | Таймаут на выполнение одного запроса к Push Service |

### Поведение при исчерпании очереди

Если буфер очереди заполнен (в очереди находится `POSITION_QUEUE_SIZE` задач), постановка новых задач не блокирует работу сканера и других компонентов:
1. Новая задача немедленно отбрасывается (неблокирующий `select / default`).
2. Инкрементируются счетчики метрик:
   - `tripgo.stale_checks{result="dropped"}`
   - `tripgo.position_requests{result="dropped"}`
3. В лог пишется предупреждение уровня `Warn` с идентификатором отброшенной поездки:
   `"positions queue is full, task dropped"`
4. Сканер продолжает обход остальных поездок без задержек. На следующем тике сканера (через `POSITION_CHECK_INTERVAL`), если воркеры освободили очередь, поездка будет повторно отобрана и поставлена на опрос.

---

## gRPC, события Kafka и стриминг (Лабораторная работа 4)

### Генерация контрактов

Для воспроизводимой генерации без установки системного бинаря `protoc` используется `buf` через `go tool` (`buf.yaml`, `buf.gen.yaml`). Команда `make generate` генерирует:
1. OpenAPI-типы и сервер (`oapi-codegen`).
2. Protobuf и gRPC-код для `TripService` (`internal/generated/trip/v1`) и `PushService` (`internal/generated/push/v1`) через `go tool buf generate`.
3. Моки интерфейсов через `go generate ./...` (`mockgen`).

### Список gRPC-методов (`tripgo.trip.v1.TripService`)

gRPC-сервер поднимается параллельно с HTTP на адресе `GRPC_ADDR` (`:9091`), использует те же usecase без дублирования бизнес-логики, включает `grpc_health_v1` и server reflection (для `grpcurl`), а также цепочку interceptor'ов `Tracing -> Logging -> Metrics -> Recover`.

| Метод | Тип | Назначение |
|---|---|---|
| `CreateTrip` | Unary | Создание новой поездки |
| `GetTrip` | Unary | Получение поездки по `trip_id` |
| `FinishTrip` | Unary | Завершение поездки и публикация `TripCompletedEvent` |
| `AddPosition` | Unary | Сохранение координаты и рассылка подписчикам |
| `ListPositions` | Unary | Получение всех точек маршрута поездки |
| `WatchTripPositions` | Server-streaming | Подписка на новые координаты активной поездки в реальном времени |

### Маппинг ошибок (домен ↔ gRPC ↔ HTTP)

Единая точка преобразования — `internal/grpc/domainerror.FromError`:

| Доменная ошибка | gRPC-код | HTTP-код |
|---|---|---|
| `*domainTrip.ValidationError` | `INVALID_ARGUMENT` | `400` |
| `ErrTripNotFound` | `NOT_FOUND` | `404` |
| `ErrTripCompleted` | `FAILED_PRECONDITION` | `409` |
| `ErrDriverBusy` | `ALREADY_EXISTS` | `409` |
| Прочие внутренние ошибки | `INTERNAL` | `500` |

### Перевод Push Service на gRPC

HTTP-реализация в `internal/gateway/push` полностью заменена на gRPC-клиент поверх `pushv1.PushServiceClient`. Соединение `grpc.ClientConn` создаётся один раз при старте сервиса и закрывается при `Shutdown`. Интерфейс `pushGateway` в `internal/worker/positions` не менялся; коды `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `RESOURCE_EXHAUSTED` различаются в логах и метрике `rpc.client.duration`.

### Топики Kafka, ключи и заголовки

| Топик | Направление | Ключ | Заголовки |
|---|---|---|---|
| `trip.events.v1` | Producer | `trip_id` | `event_type=trip.completed`, `event_id` (UUID = `event_id` в теле), `content-type=application/json`, W3C `traceparent` |
| `trip.commands.v1` | Consumer (`trip-service`) | `driver_id` | `content-type=application/json`, опционально W3C `traceparent` |
| `trip.commands.v1.dlq` | Producer (DLQ) | исходный ключ | исходные заголовки + `dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at`, W3C `traceparent` |

Ключ `driver_id` в `trip.commands.v1` гарантирует, что команды по одному водителю попадают в одну партицию и обрабатываются последовательно; ключ `trip_id` в `trip.events.v1` сохраняет порядок событий одной поездки.

### Схема обработки ошибок consumer'а и DLQ

```
trip.commands.v1 ──► per-partition worker (по порядку внутри партиции)
                          │
                          ├── 1. Извлечение W3C TraceContext из заголовков
                          ├── 2. Парсинг и валидация JSON (лишние поля игнорируются)
                          │        └── ошибка ──► publish в trip.commands.v1.dlq + Error лог + commit offset (result=dlq)
                          ├── 3. Транзакция БД: проверка/вставка command_id в processed_commands + создание поездки
                          │        ├── command_id уже был ──► пропуск + commit offset (result=duplicate)
                          │        ├── ErrDriverBusy / ошибка БД ──► publish в trip.commands.v1.dlq + Error лог + commit offset (result=dlq)
                          │        └── успех ──► commit offset (result=ok)
```

Оффсет коммитится вручную (`kgo.DisableAutoCommit()`) строго после успешной обработки или успешной записи в DLQ.

### Где может потеряться событие

При завершении поездки (`FinishTrip`) сначала фиксируется транзакция в PostgreSQL (`UPDATE trips ...`), и только после коммита вызывается `Producer.PublishTripCompleted` в Kafka. Ошибка публикации логируется и учитывается в `tripgo.events.published{result="error"}`, но не откатывает транзакцию и не ломает ответ `200`/`OK` клиенту.

**Окно потери события (dual-write):**
1. Брокер Kafka недоступен или вернул ошибку в момент публикации — поездка уже `completed` в БД, а событие не попало в `trip.events.v1`.
2. Процесс сервиса аварийно завершился (`SIGKILL`/OOM/отказ ноды) сразу после коммита в PostgreSQL, но до завершения `ProduceSync` в Kafka.

Полностью эта проблема решается паттерном Transactional Outbox в лабораторной работе 5.

### Сквозная трассировка (W3C TraceContext) и стриминг `WatchTripPositions`

* **Сквозная трассировка:** используется стандартный `propagation.TraceContext` (`traceparent`/`tracestate`) — в gRPC через metadata (`UnaryTracing`/`StreamTracing` и клиент Push Service), в Kafka через заголовки сообщений (`RecordHeaderCarrier`). Producer создаёт спан `publish` (`messaging.destination.name`), consumer извлекает контекст из заголовков и продолжает тот же `trace_id` (`publish → consume → БД`).
* **`WatchTripPositions`:** in-memory `internal/stream/positions.Hub` поддерживает множество подписчиков на один `trip_id`. У каждого подписчика выделен ограниченный буфер: при переполнении буфера медленный клиент отключается без блокировки остальных и без утечек памяти. При `FinishTrip`, разрыве соединения клиентом или остановке сервиса потоки закрываются без утечек горутин (`goleak`).

