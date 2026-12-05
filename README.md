# RTK Hackathon

Проект «Резерв материалов». Структура сервисов, правила команды и контракты описаны в [AGENTS.md](AGENTS.md).

## Локальный запуск

Скопируйте `.env.example` в `.env`. Значения из примера предназначены для локальной разработки.

```powershell
Copy-Item .env.example .env
docker compose config --quiet
docker compose up --build
```

Откройте `http://localhost:3000`. Только фронтенд публикует порт, по умолчанию на loopback. Его Node-сервер проксирует `/api/*` во внутренний Gateway. Gateway сохраняет путь и выбирает сервис по префиксу.

```powershell
curl.exe -fsS http://localhost:3000/api/inventory/healthz
curl.exe -fsS http://localhost:3000/api/logistics/healthz
curl.exe -i http://localhost:3000/api/inventory/state
```

Первые два запроса проверяют маршрутизацию и доступность сервисов. До импорта третий возвращает `404 DATASET_NOT_FOUND`. После импорта складской сервис хранит состояние в PostgreSQL, а `GET /state` возвращает версию, заявки, дефициты и остатки. gRPC `GetPlanningSnapshot` доступен внутри Compose. Многоскладские изменения, перевозки и очередь расчётов подключаются участниками №3 и №4.

Запуск односкладского режима:

```powershell
docker compose up --build frontend
```

Compose поднимет фронтенд, Gateway, складской API и PostgreSQL. Для проверки используйте открытый `demo.json` из материалов кейса:

```powershell
$api = 'http://localhost:3000/api/inventory'
curl.exe -fsS -H 'Content-Type: application/json' --data-binary '@inventory-api/internal/httpapi/testdata/demo.json' "$api/import"
curl.exe -fsS -o before.json "$api/export"
$state = Invoke-RestMethod "$api/state"
$body = @{ expectedVersion = $state.version } | ConvertTo-Json -Compress
Invoke-RestMethod -Method Post -ContentType 'application/json' -Body $body "$api/requests/R101/cancel-reservation"
curl.exe -fsS -o after.json "$api/export"
```

После импорта в резерве `R101`, `R103` и `R104`. У `R102` не хватает двух `CORD` и двух `ONT`. После отмены в резерве `R102`, `R103` и `R104`, свободен один `ONT`.

Тот же сценарий доступен через интерфейс: откройте «Заявки и остатки», нажмите «Загрузить демо», проверьте дефицит `R102`, скачайте результат, отмените резерв `R101` и скачайте результат повторно. Ошибочный импорт показывает причину и сохраняет текущий набор. Разделы «Склады и маршруты», «Планы перевозок» и «Перевозки и приёмка» используют HTTP-контракты из `AGENTS.md`; пока API расширения возвращает `501`, интерфейс показывает сообщение сервера.

Порядок показа и будущего скринкаста описан в [docs/FRONTEND_DEMO.md](docs/FRONTEND_DEMO.md).

Формат выгрузки до сверки с организаторами — `{freeStock, requests}`, у заявки поля `id`, `status` и `shortages`. Отсутствующий на складе код учитывается как нулевой остаток. При равном приоритете числовые суффиксы сравниваются как числа. Точные правила формата ещё нужно подтвердить по приложению и эталонам жюри.

## Проверки

```powershell
go -C api-gateway test ./...
go -C inventory-api test ./...
go -C logistics test ./...
go -C reservation test ./...
go -C contracts test ./...
npm --prefix frontend ci
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run build
```

При заданном `TEST_DATABASE_URL` тесты складского API также проверяют миграцию PostgreSQL, конкурентную отмену и повторное открытие хранилища. Тест создаёт изолированную временную схему. Для запуска сервиса вне Compose можно переопределить `DATABASE_URL`, `HTTP_ADDR` и `GRPC_ADDR`.

Фронтенд использует React, TypeScript, Vite и Ant Design. Для разработки требуется Node.js 22.12+ и `npm --prefix frontend run dev`. Vite проксирует `/api/*` по `GATEWAY_URL`, если разработчик запускает Gateway вне Docker и задаёт этот адрес явно. Production-сборку отдаёт Node-сервер `frontend/server.mjs`, сохраняя тот же путь `/api/*`.

## Стартовые точки

- `api-gateway` — маршрутизация, идентификатор запроса и CORS.
- `inventory-api` — HTTP, gRPC, прикладные сценарии, PostgreSQL и SQL-миграции.
- `logistics` — HTTP-каркас и отдельная точка входа воркера.
- `reservation` — общий чистый Go-модуль с правилами резервирования.
- `contracts` — protobuf-контракт и JSON Schema задачи планирования.
- `frontend` — интерфейс диспетчера, сборка и сервер фронтенда.
