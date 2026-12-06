# HTTP API XStack

Все публичные запросы идут через относительный `/api/*` на сервере фронтенда. Интерактивная спецификация доступна по `/api-docs/`, исходный файл — [`openapi.json`](openapi.json). Сервер фронтенда проксирует запросы в Gateway. Только порт фронтенда опубликован наружу. Gateway передаёт `X-Request-ID`, обрабатывает CORS для разрешённых origin и нормализует недоступность сервиса в `503 UPSTREAM_UNAVAILABLE`.

## Inventory

`GET /api/inventory/state` возвращает версию набора, склады, материалы, заявки и остатки. Импорт `POST /api/inventory/import` принимает официальный JSON; `POST /api/inventory/multi/import` — многоскладской набор. Текущая реализация дополняет состояние и отклоняет ошибочный файл атомарно. `GET /api/inventory/export` скачивает результат; для единственного склада `default` он соответствует официальному формату. `GET /api/inventory/requests/export` скачивает повторно импортируемые заявки.

Изменения заявок: `POST /requests`, `POST /requests/{id}/cancel-reservation`, `/cancel`, `/complete`. Для складов доступны создание, пополнение и установка абсолютного количества позиции. Для материалов доступны реестр, создание, переименование и удаление неиспользуемого. Маршруты направлены. Перевозки читаются через `GET /shipments`; вся партия принимается через `POST /shipments/{id}/receive`. При включённом `XSTACK_DEMO_TOOLS` доступен `POST /api/inventory/demo/reset` для очистки демонстрационной базы; он требует подтверждения и актуального `expectedVersion`.

Операции записи обычно принимают `expectedVersion`: версию из последнего `state`. Если состояние изменилось, клиент получает конфликт и должен перечитать данные. Количества целые; `free = onHand - reserved - held`. Заявка может быть отменена в резерве или в пути; выполненная заявка конечная. Приёмка одной перевозки повторно не меняет остаток.

## Logistics

`POST /api/logistics/jobs` ставит расчёт по `requestId` и `datasetId` в очередь. `GET /jobs/{jobId}` возвращает состояние и варианты `cheapest`/`fastest`; активный расчёт по той же заявке переиспользуется. `POST /plans/{planId}/dispatch` подтверждает конкретный план. Истёкший предпросмотр даёт `410 PLAN_EXPIRED`, конфликт остатков или тарифов — `409 STALE_PLAN`. Повторная отправка одного `planId` возвращает сохранённые перевозки.

## Assistant и Forecast

`GET /api/assistant/actions` — каталог операций и полей. `POST /messages` возвращает ID задания (`202`). `GET /jobs/{id}` возвращает статус, вопрос, данные или черновик. `POST /jobs/{id}/continue` дополняет форму, `/confirm` исполняет подтверждённое действие. `GET /drafts/{threadId}/history` отдаёт историю одного черновика. Сессия хранится в cookie `xstack_assistant`; подробности — в [ASSISTANT.md](ASSISTANT.md).

`GET /api/forecast/purchase-plan` принимает `warehouseId`, `from` в `ГГГГ-ММ`, `months` (1 или 3), `safetyPercent` (0–40) и необязательный `leadTimeDays`. История загружается через `/history/import` или создаётся через `/history/demo`. Контракт и расчёт — в [FORECAST.md](FORECAST.md). В чате это действие `plan_seasonal_purchase`.

## Ошибки и наблюдаемость

Основной формат ошибки: `{"error":{"code":"STALE_PLAN","message":"План устарел","requestId":"..."}}`. Коды: `400` неверный запрос, `404` неизвестный объект, `409` конфликт, `410` истёкший план, `413` размер, `422` проверка данных, `429` лимит очереди, `503` зависимость. UI показывает понятное сообщение, технические причины остаются в серверных логах с request ID. Внутренний `GET http://api-gateway:8080/metrics` отдаёт Prometheus text: `xstack_gateway_requests_total` и гистограмму `xstack_gateway_request_duration_seconds` по методу, сервису и классу HTTP-статуса. Пути с ID не включаются в метки.
